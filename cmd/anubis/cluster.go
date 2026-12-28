package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/AnubisWatch/anubiswatch/internal/api"
)

// Members live in the Raft log, which only a running node can change; the
// offline record is only shown by an offline `anubis necropolis`.
const offlineClusterNote = "\nNote: no server was changed, and a restart will not apply this. To change the cluster,\nrun this command again on a running node, signed in with `anubis login`."

// exitIfRefused ends the command with the server's own reason when it answered
// with one. The local storage is not an alternative then: the running server
// has it locked, and the lock error would hide the reason.
func exitIfRefused(resp *http.Response) {
	var refusal struct {
		Error string `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&refusal) != nil || refusal.Error == "" {
		return // not an answer of this server
	}
	fmt.Fprintf(os.Stderr, "Error: %s (HTTP %d)\n", refusal.Error, resp.StatusCode)
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		fmt.Fprintln(os.Stderr, "Sign in again with `anubis login`.")
	case refusal.Error == api.ErrClusterDisabled.Error():
		fmt.Fprintln(os.Stderr, "Set up a cluster with `anubis cluster init` (experimental).")
	}
	os.Exit(1)
}

func summonNode() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "Usage: anubis summon <address> [--name <node-id>] [--region <region>]\n")
		os.Exit(1)
	}

	addr := os.Args[2]
	nodeID := ""
	region := "default"
	regionSet := false

	// Parse flags
	for i := 3; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--name":
			if i+1 < len(os.Args) {
				nodeID = os.Args[i+1]
				i++
			}
		case "--region", "-r":
			if i+1 < len(os.Args) {
				region = os.Args[i+1]
				regionSet = true
				i++
			}
		}
	}

	fmt.Printf("⚖️  Summoning Jackal at %s...\n", addr)

	// Try API first. Without --name the server asks the node at addr for its
	// real node ID, so the member is recorded under the ID it actually uses.
	apiURL := getAPIURL()
	token := getAPIToken()

	if token != "" {
		body := map[string]string{"address": addr}
		if nodeID != "" {
			body["node_id"] = nodeID
		}
		if regionSet {
			body["region"] = region
		}
		reqBody, _ := json.Marshal(body)
		resp, err := httpPost(apiURL+"/api/v1/cluster/nodes", "application/json", reqBody, token)
		if err == nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated) {
			var added struct {
				NodeID string `json:"node_id"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&added)
			resp.Body.Close()
			fmt.Printf("✓ Node '%s' added to cluster successfully via API\n", firstNonEmptyString(added.NodeID, nodeID, addr))
			return
		}
		if resp != nil {
			exitIfRefused(resp)
			resp.Body.Close()
		}
	}

	// The offline fallback cannot ask the node, so it derives an ID.
	if nodeID == "" {
		nodeID = strings.ReplaceAll(addr, ":", "-")
		nodeID = strings.ReplaceAll(nodeID, ".", "-")
	}

	// Fall back to direct storage
	store, err := openLocalStorage()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening storage: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	ctx := context.Background()
	if err := store.SaveJackal(ctx, nodeID, addr, region); err != nil {
		fmt.Fprintf(os.Stderr, "Error saving node: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("✓ Node '%s' added to cluster configuration\n", nodeID)
	fmt.Println(offlineClusterNote)
}

func banishNode() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "Usage: anubis banish <node-id>\n")
		os.Exit(1)
	}

	nodeID := os.Args[2]
	fmt.Printf("⚖️  Banishing Jackal %s...\n", nodeID)

	// Try API first
	apiURL := getAPIURL()
	token := getAPIToken()

	if token != "" {
		req, err := http.NewRequestWithContext(context.Background(), "DELETE", apiURL+"/api/v1/cluster/nodes/"+url.PathEscape(nodeID), nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := http.DefaultClient.Do(req)
			if err == nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent) {
				resp.Body.Close()
				fmt.Printf("✓ Node '%s' removed from cluster via API\n", nodeID)
				return
			}
			if resp != nil {
				exitIfRefused(resp)
				resp.Body.Close()
			}
		}
	}

	// Fall back to direct storage
	store, err := openLocalStorage()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening storage: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	// Delete the node from storage
	key := fmt.Sprintf("system/jackals/%s", nodeID)
	if err := store.Delete(key); err != nil {
		fmt.Fprintf(os.Stderr, "Error removing node: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("✓ Node '%s' removed from cluster configuration\n", nodeID)
	fmt.Println(offlineClusterNote)
}

func showCluster() {
	fmt.Println("⚖️  AnubisWatch Necropolis — Cluster Status")
	fmt.Println("────────────────────────────────────────────")
	fmt.Println()

	// Try API first
	apiURL := getAPIURL()
	token := getAPIToken()

	var clusterData api.ClusterStatus
	useAPI := false

	if token != "" {
		resp, err := httpGet(apiURL+"/api/v1/cluster/status", token)
		if err == nil && resp.StatusCode == http.StatusOK {
			if err := json.NewDecoder(resp.Body).Decode(&clusterData); err == nil {
				useAPI = true
			}
		}
		if resp != nil {
			resp.Body.Close()
		}
	}

	if useAPI && !clusterData.IsClustered && clusterData.NodeID == "" {
		fmt.Println("Standalone: this server is not part of a cluster.")
		fmt.Println()
		fmt.Println("Use 'anubis cluster init' to set one up (experimental).")
		return
	}

	if useAPI {
		// Display API data
		fmt.Printf("%-16s %s\n", "Raft State:", clusterData.State)
		fmt.Printf("%-16s %s\n", "Current Node:", clusterData.NodeID)
		fmt.Printf("%-16s %s\n", "Current Leader:", clusterData.Leader)
		fmt.Printf("%-16s %d\n", "Term:", clusterData.Term)
		fmt.Printf("%-16s %d\n", "Peer Count:", clusterData.PeerCount)
		fmt.Printf("%-16s %v\n", "Clustered:", clusterData.IsClustered)
	} else {
		// Fall back to storage
		store, err := openLocalStorage()
		if err != nil {
			// Used to print invented "Standalone / Term 1 / Pharaoh" output.
			fmt.Fprintf(os.Stderr, "Error: cannot reach the server at %s and cannot open local storage: %v\n", getAPIURL(), err)
			fmt.Fprintln(os.Stderr, "Start the server, or run `anubis login` if it requires authentication.")
			os.Exit(1)
		}
		defer store.Close()

		ctx := context.Background()
		jackals, err := store.ListJackals(ctx)
		if err != nil {
			jackals = make(map[string]map[string]string)
		}

		// Get Raft state if available
		currentTerm, votedFor, _ := store.GetRaftState(ctx)
		if currentTerm == 0 {
			currentTerm = 1
		}

		nodeCount := len(jackals) + 1 // +1 for this node

		fmt.Printf("%-16s %s\n", "Raft State:", "Standalone")
		fmt.Printf("%-16s %d\n", "Term:", currentTerm)
		fmt.Printf("%-16s %d\n", "Nodes:", nodeCount)
		if votedFor != "" {
			fmt.Printf("%-16s %s\n", "Voted For:", votedFor)
		}
		fmt.Println()
		fmt.Println("Jackals:")
		fmt.Println("  ID              Region    Address           Role")
		fmt.Println("  ──────────────  ────────  ────────────────  ────────")

		// Show this node
		fmt.Printf("  %-14s  %-8s  %-16s  %-8s\n", "(this node)", "default", "localhost:7946", "Pharaoh")

		// Show other nodes
		for id, node := range jackals {
			region := node["region"]
			if region == "" {
				region = "default"
			}
			address := node["address"]
			if address == "" {
				address = "unknown"
			}
			fmt.Printf("  %-14s  %-8s  %-16s  %-8s\n", truncate(id, 14), region, address, "Jackal")
		}
	}

	fmt.Println()
	fmt.Println("Use 'anubis summon <address>' to add nodes to the cluster.")
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
