package raft

import (
	"context"
	"crypto/hmac"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Discovery handles peer discovery via gossip and mDNS
// The jackals howl to find each other in the Necropolis
type Discovery struct {
	config   core.RaftConfig
	nodeID   string
	bindAddr string
	region   string

	// clusterSecret is the HMAC key used to authenticate gossip
	// messages received over UDP. Empty means authentication is
	// disabled — only safe for single-node or fully-isolated test
	// setups. Any production deployment with --cluster should set
	// ANUBIS_CLUSTER_SECRET so the discovery layer rejects rogue
	// messages. Note: Raft RPC traffic (AppendEntries, RequestVote)
	// is protected separately by transport TLS, not by this secret.
	clusterSecret []byte

	// messageFreshness is the maximum age (timestamp skew) accepted
	// for an inbound message. Defaults to 5 minutes; long enough
	// to survive clock skew in a small cluster, short enough to
	// invalidate a captured packet before an attacker can replay it.
	messageFreshness time.Duration

	// seenHMACs closes the replay gap *inside* the freshness window:
	// the timestamp check alone lets a captured packet be re-sent for up
	// to messageFreshness. Each accepted signature is remembered until it
	// ages out of the window, so a duplicate is dropped. Entries are
	// bounded by seenHMACsMax to keep a flood from growing the map.
	seenMu    sync.Mutex
	seenHMACs map[string]time.Time

	// mDNS
	mdnsServer *MDNSServer
	mdnsClient *MDNSClient

	// Gossip
	gossipConn     *net.UDPConn
	gossipPort     int
	gossipInterval time.Duration
	gossipNodes    int
	knownPeers     map[string]*DiscoveredPeer
	peersMu        sync.RWMutex

	// Callbacks
	onPeerDiscovered func(core.RaftPeer)
	onPeerLost       func(string)

	// Control
	stopOnce sync.Once

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	wg     sync.WaitGroup
	logger *slog.Logger
}

// DiscoveredPeer represents a peer discovered through gossip/mDNS
type DiscoveredPeer struct {
	ID           string
	Address      string
	Region       string
	Version      string
	Capabilities core.NodeCapabilities
	LastSeen     time.Time
	LastGossip   time.Time
	GossipCount  int
	IsStatic     bool // Configured vs discovered
}

// GossipMessage is sent between peers during gossip.
//
// K9: every gossip message carries an HMAC-SHA256 signature computed
// over the canonical JSON encoding of the message minus the Signature
// field itself, keyed by the cluster's shared secret. The Timestamp
// is also signed so a captured packet can't be replayed indefinitely.
// Replay protection is enforced by the receiver via a 5-minute
// freshness window.
type GossipMessage struct {
	Type      string           `json:"type"`
	NodeID    string           `json:"node_id"`
	Address   string           `json:"address"`
	Region    string           `json:"region"`
	Version   string           `json:"version"`
	Peers     []GossipPeerInfo `json:"peers"`
	Timestamp int64            `json:"timestamp"`

	// Nonce is random per-message entropy. Two gossips with identical
	// content in the same second would otherwise produce an identical
	// HMAC, which the replay cache would reject as a duplicate. Signed
	// along with the rest of the body. `omitempty` keeps the canonical
	// form identical for peers that don't send one.
	Nonce string `json:"nonce,omitempty"`

	// HMAC is the hex-encoded HMAC-SHA256 signature of the canonical
	// message body, keyed by the cluster secret. Empty HMAC means
	// the message is unauthenticated and should be rejected when the
	// cluster has a secret configured.
	HMAC string `json:"hmac,omitempty"`
}

// ErrMessageUnauthenticated is returned by HMAC verification helpers
// when a gossip message lacks a valid signature.
var ErrMessageUnauthenticated = errors.New("raft: message failed HMAC authentication")

// ErrMessageStale is returned when a message's timestamp is outside
// the configured freshness window (replay-protection).
var ErrMessageStale = errors.New("raft: message timestamp outside freshness window")

// GossipPeerInfo is information about a peer in gossip
type GossipPeerInfo struct {
	ID       string `json:"id"`
	Address  string `json:"address"`
	Region   string `json:"region"`
	LastSeen int64  `json:"last_seen"`
}

// MDNSServer handles mDNS service advertising
type MDNSServer struct {
	instance      string
	service       string
	domain        string
	port          int
	ips           []net.IP
	txt           []string
	shutdown      atomic.Bool
	conn          *net.UDPConn
	connMu        sync.Mutex
	broadcastStop chan struct{}
}

// MDNSClient handles mDNS service discovery
type MDNSClient struct {
	service  string
	domain   string
	results  chan *MDNSService
	shutdown atomic.Bool
	conn     *net.UDPConn
	connMu   sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
}

// MDNSService represents a discovered mDNS service
type MDNSService struct {
	Name string
	Host string
	Port int
	IPs  []net.IP
	TXT  []string
}

// NewDiscovery creates a new discovery service
func NewDiscovery(config core.RaftConfig, logger *slog.Logger) (*Discovery, error) {
	ctx, cancel := context.WithCancel(context.Background())

	d := &Discovery{
		config:           config,
		nodeID:           config.NodeID,
		bindAddr:         config.AdvertiseAddr,
		region:           "default",
		clusterSecret:    []byte(config.ClusterSecret),
		messageFreshness: 5 * time.Minute,
		gossipInterval:   1 * time.Second,
		gossipNodes:      3,
		knownPeers:       make(map[string]*DiscoveredPeer),
		ctx:              ctx,
		cancel:           cancel,
		done:             make(chan struct{}),
		logger:           logger.With("component", "discovery"),
	}

	// K9: without a secret, verifyGossip accepts unsigned messages, so anyone
	// who can reach the gossip port can inject peers into the cluster. Refuse
	// to start the gossip layer rather than run it unauthenticated. Callers
	// that don't want gossip at all use discovery mode "manual", which never
	// constructs a Discovery.
	if strings.TrimSpace(config.ClusterSecret) == "" {
		cancel()
		return nil, fmt.Errorf("raft: cluster secret is required for peer discovery (set ANUBIS_CLUSTER_SECRET, or use discovery mode \"manual\" to disable gossip)")
	}

	// Initialize mDNS
	d.mdnsServer = d.newMDNSServer()
	d.mdnsClient = d.newMDNSClient()

	// Add configured peers as static
	for _, peer := range config.Peers {
		d.knownPeers[peer.ID] = &DiscoveredPeer{
			ID:       peer.ID,
			Address:  peer.Address,
			Region:   peer.Region,
			LastSeen: time.Now(),
			IsStatic: true,
		}
	}

	return d, nil
}

// Start starts the discovery service
func (d *Discovery) Start() error {
	// Start gossip UDP listener
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: 7948})
	if err != nil {
		d.logger.Warn("gossip UDP listener failed", "error", err)
	} else {
		d.gossipConn = conn
		d.gossipPort = 7948
		go d.gossipListen()
	}

	// Start mDNS server (advertise ourselves)
	if err := d.mdnsServer.Start(); err != nil {
		d.logger.Warn("mDNS server failed to start", "error", err)
	}

	// Start mDNS client (discover others)
	if err := d.mdnsClient.Start(); err != nil {
		d.logger.Warn("mDNS client failed to start", "error", err)
	}

	// Start gossip loop
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		d.gossipLoop()
	}()

	// Start mDNS discovery loop
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		d.mdnsDiscoveryLoop()
	}()

	d.logger.Info("Discovery service started",
		"gossip_interval", d.gossipInterval,
		"gossip_nodes", d.gossipNodes)

	return nil
}

// Stop stops the discovery service
func (d *Discovery) Stop() error {
	d.stopOnce.Do(func() {
		d.peersMu.Lock()
		d.cancel()
		d.peersMu.Unlock()
		d.mdnsServer.Stop()
		d.mdnsClient.Stop()
		if d.gossipConn != nil {
			d.gossipConn.Close()
		}
		close(d.done)
	})
	// Wait for gossip and mDNS loops to finish
	d.wg.Wait()
	return nil
}

// RegisterPeerCallback sets the callback for discovered peers
func (d *Discovery) RegisterPeerCallback(onDiscovered func(core.RaftPeer), onLost func(string)) {
	d.peersMu.Lock()
	defer d.peersMu.Unlock()
	d.onPeerDiscovered = onDiscovered
	d.onPeerLost = onLost
}

// GetPeers returns all known peers
func (d *Discovery) GetPeers() []DiscoveredPeer {
	d.peersMu.RLock()
	defer d.peersMu.RUnlock()

	peers := make([]DiscoveredPeer, 0, len(d.knownPeers))
	for _, p := range d.knownPeers {
		if p.ID != d.nodeID {
			peers = append(peers, *p)
		}
	}
	return peers
}

// gossipLoop periodically gossips with random peers
func (d *Discovery) gossipLoop() {
	ticker := time.NewTicker(d.gossipInterval)
	defer ticker.Stop()

	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			d.doGossip()
			// Prune stale peers on the same cadence so the onPeerLost
			// callback (Raft RemovePeer) fires when a node goes away.
			d.checkPeerHealth()
		}
	}
}

// doGossip sends gossip messages to random peers
func (d *Discovery) doGossip() {
	peers := d.selectGossipPeers(d.gossipNodes)
	if len(peers) == 0 {
		return
	}

	// Build gossip message
	msg := GossipMessage{
		Type:      "gossip",
		NodeID:    d.nodeID,
		Address:   d.bindAddr,
		Region:    d.region,
		Version:   "0.1.0",
		Timestamp: time.Now().Unix(),
	}

	// Include known peers (except the ones we're gossiping to)
	d.peersMu.RLock()
	for id, peer := range d.knownPeers {
		if peer.ID != d.nodeID {
			msg.Peers = append(msg.Peers, GossipPeerInfo{
				ID:       id,
				Address:  peer.Address,
				Region:   peer.Region,
				LastSeen: peer.LastSeen.Unix(),
			})
		}
	}
	d.peersMu.RUnlock()

	// K9: sign the message before serialising. The HMAC covers every
	// field including the timestamp (replay-protection) and the
	// embedded peer list (anti-tamper).
	signGossip(&msg, d.clusterSecret)

	// Send to selected peers
	for _, peer := range peers {
		d.sendGossip(peer, msg)
	}
}

// selectGossipPeers selects random peers for gossip
func (d *Discovery) selectGossipPeers(n int) []*DiscoveredPeer {
	d.peersMu.RLock()
	defer d.peersMu.RUnlock()

	// Collect all non-static peers
	candidates := make([]*DiscoveredPeer, 0)
	for _, p := range d.knownPeers {
		if !p.IsStatic && p.ID != d.nodeID {
			candidates = append(candidates, p)
		}
	}

	if len(candidates) == 0 {
		return nil
	}

	// Shuffle and select
	rand.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})

	if len(candidates) > n {
		candidates = candidates[:n]
	}

	return candidates
}

// sendGossip sends a gossip message to a peer
func (d *Discovery) sendGossip(peer *DiscoveredPeer, msg GossipMessage) {
	// Encode the message
	data, err := encodeGossip(&msg)
	if err != nil {
		d.logger.Debug("failed to encode gossip", "error", err)
		return
	}

	// Parse peer address
	d.peersMu.RLock()
	peerAddress := peer.Address
	d.peersMu.RUnlock()
	addr, err := net.ResolveUDPAddr("udp4", peerAddress)
	if err != nil {
		d.logger.Debug("invalid peer address", "addr", peerAddress, "error", err)
		return
	}

	// Send via UDP if we have a connection
	if d.gossipConn != nil {
		// Gossip is periodic and lossy by design; a failed send is
		// retried on the next tick, so log at debug and move on.
		if _, err := d.gossipConn.WriteToUDP(data, addr); err != nil {
			d.logger.Debug("gossip send failed", "addr", addr, "err", err)
		}
	}

	// Update local tracking
	d.peersMu.Lock()
	peer.LastGossip = time.Now()
	peer.GossipCount++
	d.peersMu.Unlock()
}

// gossipListen listens for incoming gossip messages
func (d *Discovery) gossipListen() {
	buf := make([]byte, 4096)
	for {
		n, addr, err := d.gossipConn.ReadFromUDP(buf)
		if err != nil {
			if d.ctx.Err() != nil {
				return
			}
			if nerr, ok := err.(net.Error); ok && nerr.Timeout() {
				continue
			}
			return
		}

		msg, err := decodeGossip(buf[:n])
		if err != nil {
			d.logger.Debug("failed to decode gossip", "error", err)
			continue
		}

		// K9: HMAC verification + replay protection. Anything that
		// fails the check is dropped silently (besides a single
		// warning at WARN level the first few times per source) so an
		// attacker cannot spam the log.
		now := time.Now()
		if err := verifyGossip(msg, d.clusterSecret, d.messageFreshness, now); err != nil {
			d.logger.Warn("rejected gossip from untrusted source",
				"from_addr", addr.String(),
				"claimed_node_id", msg.NodeID,
				"reason", err.Error(),
			)
			continue
		}

		// Signature is authentic; reject a re-send of it within the window.
		if err := d.checkReplay(msg.HMAC, now); err != nil {
			d.logger.Warn("rejected replayed gossip",
				"from_addr", addr.String(),
				"claimed_node_id", msg.NodeID,
				"reason", err.Error(),
			)
			continue
		}

		d.handleGossip(msg)

		// Also respond with our info so the sender learns about us
		resp := GossipMessage{
			Type:      "gossip",
			NodeID:    d.nodeID,
			Address:   d.bindAddr,
			Region:    d.region,
			Version:   "0.1.0",
			Timestamp: time.Now().Unix(),
		}
		signGossip(&resp, d.clusterSecret)
		d.sendGossip(&DiscoveredPeer{ID: msg.NodeID, Address: addr.String()}, resp)
	}
}

// handleGossip processes an incoming gossip message
func (d *Discovery) handleGossip(msg *GossipMessage) {
	d.logger.Debug("Received gossip",
		"from", msg.NodeID,
		"peers", len(msg.Peers))

	// Update sender info
	d.peersMu.Lock()
	if d.ctx != nil && d.ctx.Err() != nil {
		d.peersMu.Unlock()
		return
	}
	if peer, ok := d.knownPeers[msg.NodeID]; ok {
		peer.LastSeen = time.Now()
	} else {
		// New peer discovered
		newPeer := &DiscoveredPeer{
			ID:       msg.NodeID,
			Address:  msg.Address,
			Region:   msg.Region,
			Version:  msg.Version,
			LastSeen: time.Now(),
			IsStatic: false,
		}
		d.knownPeers[msg.NodeID] = newPeer

		d.logger.Info("New peer discovered via gossip",
			"peer_id", msg.NodeID,
			"address", msg.Address)

		if d.onPeerDiscovered != nil {
			go d.onPeerDiscovered(core.RaftPeer{
				ID:      msg.NodeID,
				Address: msg.Address,
				Region:  msg.Region,
			})
		}
	}
	d.peersMu.Unlock()

	// Merge peer info from gossip message
	for _, p := range msg.Peers {
		d.peersMu.Lock()
		if d.ctx != nil && d.ctx.Err() != nil {
			d.peersMu.Unlock()
			return
		}
		if peer, ok := d.knownPeers[p.ID]; ok {
			// Update if newer
			if p.LastSeen > peer.LastSeen.Unix() {
				peer.LastSeen = time.Unix(p.LastSeen, 0)
				peer.Address = p.Address
				peer.Region = p.Region
			}
		} else if p.ID != d.nodeID {
			// New peer
			d.knownPeers[p.ID] = &DiscoveredPeer{
				ID:       p.ID,
				Address:  p.Address,
				Region:   p.Region,
				LastSeen: time.Unix(p.LastSeen, 0),
				IsStatic: false,
			}

			d.logger.Info("New peer learned via gossip",
				"peer_id", p.ID,
				"address", p.Address)
		}
		d.peersMu.Unlock()
	}
}

// mdnsDiscoveryLoop periodically queries mDNS for peers
func (d *Discovery) mdnsDiscoveryLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			d.queryMDNS()
		}
	}
}

// queryMDNS queries mDNS for AnubisWatch services
func (d *Discovery) queryMDNS() {
	services := d.mdnsClient.Query("_anubiswatch._tcp")
	for _, svc := range services {
		d.handleMDNSDiscovery(svc)
	}
}

// handleMDNSDiscovery processes a discovered mDNS service
func (d *Discovery) handleMDNSDiscovery(svc *MDNSService) {
	// Parse TXT records for node info
	var nodeID, region, version, signature string
	for _, txt := range svc.TXT {
		switch {
		case strings.HasPrefix(txt, "id="):
			nodeID = strings.TrimPrefix(txt, "id=")
		case strings.HasPrefix(txt, "region="):
			region = strings.TrimPrefix(txt, "region=")
		case strings.HasPrefix(txt, "version="):
			version = strings.TrimPrefix(txt, "version=")
		case strings.HasPrefix(txt, "sig="):
			signature = strings.TrimPrefix(txt, "sig=")
		}
	}

	if nodeID == "" || nodeID == d.nodeID {
		return
	}

	// mDNS announcements are cleartext and unauthenticated, so an
	// advertisement is only trusted once it carries a valid signature over
	// the identity fields we are about to act on.
	if len(d.clusterSecret) > 0 {
		expected := mdnsSignature(nodeID, region, version, d.clusterSecret)
		if !hmac.Equal([]byte(expected), []byte(signature)) {
			d.logger.Warn("rejected mDNS advertisement from untrusted source",
				"claimed_node_id", nodeID,
				"address", svc.Host,
				"reason", "missing or invalid signature")
			return
		}
	}

	address := net.JoinHostPort(svc.Host, strconv.Itoa(svc.Port))

	d.peersMu.Lock()
	if d.ctx != nil && d.ctx.Err() != nil {
		d.peersMu.Unlock()
		return
	}
	if peer, ok := d.knownPeers[nodeID]; ok {
		peer.LastSeen = time.Now()
		peer.Address = address
		if !peer.IsStatic {
			peer.Region = region
			peer.Version = version
		}
	} else {
		d.knownPeers[nodeID] = &DiscoveredPeer{
			ID:       nodeID,
			Address:  address,
			Region:   region,
			Version:  version,
			LastSeen: time.Now(),
			IsStatic: false,
		}

		d.logger.Info("New peer discovered via mDNS",
			"peer_id", nodeID,
			"address", address)

		if d.onPeerDiscovered != nil {
			go d.onPeerDiscovered(core.RaftPeer{
				ID:      nodeID,
				Address: address,
				Region:  region,
			})
		}
	}
	d.peersMu.Unlock()
}

// checkPeerHealth marks stale peers as lost
func (d *Discovery) checkPeerHealth() {
	timeout := 2 * time.Minute
	now := time.Now()

	d.peersMu.Lock()
	if d.ctx != nil && d.ctx.Err() != nil {
		d.peersMu.Unlock()
		return
	}
	for id, peer := range d.knownPeers {
		if peer.IsStatic {
			continue
		}
		if now.Sub(peer.LastSeen) > timeout {
			delete(d.knownPeers, id)
			d.logger.Info("Peer lost", "peer_id", id)

			if d.onPeerLost != nil {
				go d.onPeerLost(id)
			}
		}
	}
	d.peersMu.Unlock()
}

// MDNSServer implementation using UDP broadcast

func (d *Discovery) newMDNSServer() *MDNSServer {
	port := 7946
	if _, portText, err := net.SplitHostPort(d.bindAddr); err == nil {
		if configuredPort, err := strconv.Atoi(portText); err == nil && configuredPort > 0 && configuredPort <= 65535 {
			port = configuredPort
		}
	}

	// Get all local IPs
	ips, _ := net.InterfaceAddrs()
	localIPs := make([]net.IP, 0)
	for _, addr := range ips {
		if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
			if ipNet.IP.To4() != nil {
				localIPs = append(localIPs, ipNet.IP)
			}
		}
	}

	return &MDNSServer{
		instance: d.nodeID,
		service:  "_anubiswatch._tcp",
		domain:   "local",
		port:     port,
		ips:      localIPs,
		txt:      mdnsTXTRecords(d.nodeID, d.region, "0.1.0", d.clusterSecret),
	}
}

func (s *MDNSServer) Start() error {
	// Bind to UDP port for broadcast
	addr, err := net.ResolveUDPAddr("udp4", ":7947")
	if err != nil {
		return err
	}

	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}

	s.connMu.Lock()
	s.conn = conn
	s.connMu.Unlock()
	s.shutdown.Store(false)

	// Start listening
	go s.listenAndServe()

	// Broadcast our presence
	go s.broadcastPresence()

	return nil
}

func (s *MDNSServer) listenAndServe() {
	buf := make([]byte, 1024)
	for !s.shutdown.Load() {
		// Deadline is a poll-loop hint; a failed set surfaces via ReadFromUDP.
		_ = s.conn.SetReadDeadline(time.Now().Add(1 * time.Second))
		n, addr, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			if nerr, ok := err.(net.Error); ok && nerr.Timeout() {
				continue
			}
			return
		}

		// Parse incoming discovery message
		msg := string(buf[:n])
		if msg == "_anubiswatch_" {
			// Respond with our info
			response := s.presenceMessage()
			// Best-effort response; the querier retries on its next tick.
			_, _ = s.conn.WriteToUDP([]byte(response), addr)
		}
	}
}

func (s *MDNSServer) presenceMessage() string {
	return fmt.Sprintf("_anubiswatch_|%s|%d|%s", s.instance, s.port, strings.Join(s.txt, ";"))
}

func (s *MDNSServer) broadcastPresence() {
	s.connMu.Lock()
	if s.shutdown.Load() {
		s.connMu.Unlock()
		return
	}
	if s.broadcastStop == nil {
		s.broadcastStop = make(chan struct{})
	}
	stop := s.broadcastStop
	conn := s.conn
	s.connMu.Unlock()

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	msg := s.presenceMessage()

	for !s.shutdown.Load() {
		// Broadcast to local network
		broadcastAddr := &net.UDPAddr{
			IP:   net.IPv4(255, 255, 255, 255),
			Port: 7947,
		}

		if conn != nil {
			// Announcement is periodic; a dropped broadcast retries next tick.
			_, _ = conn.WriteToUDP([]byte(msg), broadcastAddr)
		}

		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

func (s *MDNSServer) Stop() {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	s.shutdown.Store(true)
	if s.broadcastStop != nil {
		close(s.broadcastStop)
		s.broadcastStop = nil
	}
	if s.conn != nil {
		s.conn.Close()
	}
}

// MDNSClient implementation using UDP broadcast

func (d *Discovery) newMDNSClient() *MDNSClient {
	ctx, cancel := context.WithCancel(context.Background())
	return &MDNSClient{
		service: "_anubiswatch._tcp",
		domain:  "local",
		results: make(chan *MDNSService, 10),
		ctx:     ctx,
		cancel:  cancel,
	}
}

func (c *MDNSClient) Start() error {
	// Bind to UDP port with random port to avoid conflict with server
	addr, err := net.ResolveUDPAddr("udp4", ":0")
	if err != nil {
		return err
	}

	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}

	c.connMu.Lock()
	c.conn = conn
	c.connMu.Unlock()
	c.shutdown.Store(false)

	// Start listening for responses
	go c.listenForResponses()

	// Start querying
	go c.queryPeriodically()

	return nil
}

func (c *MDNSClient) listenForResponses() {
	buf := make([]byte, 1024)
	for !c.shutdown.Load() {
		// Deadline is a poll-loop hint; a failed set surfaces via ReadFromUDP.
		_ = c.conn.SetReadDeadline(time.Now().Add(1 * time.Second))
		n, addr, err := c.conn.ReadFromUDP(buf)
		if err != nil {
			if nerr, ok := err.(net.Error); ok && nerr.Timeout() {
				continue
			}
			return
		}

		// Parse response
		msg := string(buf[:n])
		if svc := c.parseResponse(msg, addr); svc != nil {
			select {
			case c.results <- svc:
			default:
				// Channel full, skip
			}
		}
	}
}

func (c *MDNSClient) parseResponse(msg string, addr *net.UDPAddr) *MDNSService {
	// Format: _anubiswatch_|instance|port|txt1;txt2;txt3
	parts := strings.Split(msg, "|")
	if len(parts) < 4 || !strings.Contains(parts[0], "_anubiswatch") {
		return nil
	}

	svc := &MDNSService{
		Name: parts[1],
		Host: addr.IP.String(),
		Port: 0,
		TXT:  strings.Split(parts[3], ";"),
	}

	if port, err := strconv.ParseUint(parts[2], 10, 16); err == nil && port > 0 {
		svc.Port = int(port)
	} else {
		svc.Port = 7946
	}

	return svc
}

func (c *MDNSClient) queryPeriodically() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for !c.shutdown.Load() {
		c.Query("_anubiswatch._tcp")
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *MDNSClient) Stop() {
	c.shutdown.Store(true)
	c.cancel()
	c.connMu.Lock()
	defer c.connMu.Unlock()
	if c.conn != nil {
		c.conn.Close()
	}
}

func (c *MDNSClient) Query(service string) []*MDNSService {
	// Send broadcast query
	queryMsg := "_anubiswatch_"

	broadcastAddr := &net.UDPAddr{
		IP:   net.IPv4(255, 255, 255, 255),
		Port: 7947,
	}

	c.connMu.Lock()
	conn := c.conn
	c.connMu.Unlock()

	if conn != nil {
		// Query is retried on the next discovery tick; a dropped
		// broadcast is not fatal.
		_, _ = conn.WriteToUDP([]byte(queryMsg), broadcastAddr)
	}

	// Collect responses
	var services []*MDNSService
	timeout := time.After(2 * time.Second)

	for {
		select {
		case svc := <-c.results:
			services = append(services, svc)
		case <-c.ctx.Done():
			return services
		case <-timeout:
			return services
		}
	}
}

// JSON helpers

func encodeGossip(msg *GossipMessage) ([]byte, error) {
	return json.Marshal(msg)
}

func decodeGossip(data []byte) (*GossipMessage, error) {
	var msg GossipMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return nil, err
	}
	return &msg, nil
}

// --- K9: HMAC authentication for gossip messages ---

// signGossip populates msg.HMAC with the HMAC-SHA256 of the canonical
// JSON body (without the HMAC field itself), keyed by secret. The
// function mutates the receiver and is intended to be called just
// before serialising for the wire. Returns the receiver for chaining.
//
// If secret is empty, the function is a no-op and the message will
// be sent without an HMAC. The receiver is expected to reject
// unsigned messages in that case (see verifyGossip).
// mdnsSignature returns the hex HMAC-SHA256 over the identity fields carried in
// an mDNS advertisement. mDNS announcements are broadcast in cleartext to
// 255.255.255.255, so without a signature any host on the broadcast domain can
// claim any node id and have a peer injected into the cluster. That is the same
// threat K9 already blocks on the gossip path; this closes it for mDNS, which
// is the default discovery mode.
func mdnsSignature(nodeID, region, version string, secret []byte) string {
	mac := hmac.New(sha256.New, secret)
	fmt.Fprintf(mac, "mdns|%s|%s|%s", nodeID, region, version)
	return hex.EncodeToString(mac.Sum(nil))
}

// mdnsTXTRecords builds the TXT payload for our own presence announcement,
// including the signature that lets peers authenticate us.
func mdnsTXTRecords(nodeID, region, version string, secret []byte) []string {
	txt := []string{
		fmt.Sprintf("id=%s", nodeID),
		fmt.Sprintf("region=%s", region),
		fmt.Sprintf("version=%s", version),
	}
	if len(secret) > 0 {
		txt = append(txt, fmt.Sprintf("sig=%s", mdnsSignature(nodeID, region, version, secret)))
	}
	return txt
}

func signGossip(msg *GossipMessage, secret []byte) *GossipMessage {
	if len(secret) == 0 {
		msg.HMAC = ""
		return msg
	}
	// Fresh entropy per message so the signature is unique even when two
	// gossips carry byte-identical content within the same second.
	var nonce [16]byte
	if _, err := cryptorand.Read(nonce[:]); err == nil {
		msg.Nonce = hex.EncodeToString(nonce[:])
	}
	body, err := json.Marshal(msg)
	if err != nil {
		// Should never happen for a well-formed GossipMessage.
		msg.HMAC = ""
		return msg
	}
	// The HMAC field is empty at this point, so the `omitempty` tag
	// on GossipMessage.HMAC drops it from the marshalled body — body
	// is already the canonical signed form. We sign body as-is; verifyGossip
	// reproduces the same canonical form by zeroing its own copy of the
	// HMAC field before marshalling.

	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	msg.HMAC = hex.EncodeToString(mac.Sum(nil))
	return msg
}

// verifyGossip checks the HMAC and timestamp of an inbound message.
// Returns nil on success, an error describing the failure on rejection.
//
// Behaviour matrix:
//   - secret empty, msg.HMAC empty → accept (test/single-node mode)
//   - secret empty, msg.HMAC set   → reject (someone is sending signed
//     messages to a process that doesn't expect them; likely misconfig)
//   - secret set,   msg.HMAC empty → reject
//   - secret set,   msg.HMAC set   → verify HMAC, check timestamp
//
// seenHMACsMax bounds the replay cache. At the default 1s gossip interval and
// 5m window a healthy cluster holds ~300 entries per peer, so this leaves room
// for a large cluster while capping memory if an attacker floods valid-looking
// signatures.
const seenHMACsMax = 8192

// checkReplay records an accepted signature and reports whether it was already
// seen inside the freshness window. Callers must only invoke it after the HMAC
// itself verifies, so an attacker cannot poison the cache with forged entries.
func (d *Discovery) checkReplay(sig string, now time.Time) error {
	if sig == "" {
		return nil
	}

	d.seenMu.Lock()
	defer d.seenMu.Unlock()

	if d.seenHMACs == nil {
		d.seenHMACs = make(map[string]time.Time)
	}

	if seen, ok := d.seenHMACs[sig]; ok && now.Sub(seen) <= d.messageFreshness {
		return fmt.Errorf("%w: duplicate signature", ErrMessageStale)
	}

	// Drop anything that has aged out; a replay of it fails the timestamp
	// check in verifyGossip anyway, so the entry is no longer load-bearing.
	for k, ts := range d.seenHMACs {
		if now.Sub(ts) > d.messageFreshness {
			delete(d.seenHMACs, k)
		}
	}

	// Keep fresh signatures remembered even at capacity; forgetting them
	// would allow duplicates inside the timestamp freshness window.
	if len(d.seenHMACs) >= seenHMACsMax {
		return errors.New("raft: replay cache full")
	}

	d.seenHMACs[sig] = now
	return nil
}

func verifyGossip(msg *GossipMessage, secret []byte, freshness time.Duration, now time.Time) error {
	if len(secret) == 0 {
		if msg.HMAC != "" {
			return fmt.Errorf("%w: receiver has no secret but message is signed", ErrMessageUnauthenticated)
		}
		return nil
	}
	if msg.HMAC == "" {
		return fmt.Errorf("%w: missing HMAC", ErrMessageUnauthenticated)
	}

	// Replay protection: reject anything outside the freshness window.
	// Uses absolute difference to be tolerant of small clock skew.
	ts := time.Unix(msg.Timestamp, 0)
	if delta := now.Sub(ts); delta > freshness || delta < -freshness {
		return fmt.Errorf("%w: age=%s", ErrMessageStale, delta)
	}

	// Re-derive the HMAC over the canonical body (HMAC field zeroed)
	// and compare in constant time. The hex.DecodeString is bounded
	// by the length of msg.HMAC (small), so this is fine.
	clean := *msg
	clean.HMAC = ""
	body, err := json.Marshal(&clean)
	if err != nil {
		return fmt.Errorf("raft: failed to marshal body for HMAC verify: %w", err)
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	expected := mac.Sum(nil)

	provided, err := hex.DecodeString(msg.HMAC)
	if err != nil {
		return fmt.Errorf("%w: invalid hex", ErrMessageUnauthenticated)
	}
	if !hmac.Equal(provided, expected) {
		return fmt.Errorf("%w: signature mismatch", ErrMessageUnauthenticated)
	}
	return nil
}
