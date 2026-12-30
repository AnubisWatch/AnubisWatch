package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/AnubisWatch/anubiswatch/internal/api"
)

// clusterRequest calls the running server and returns its answer, which the
// caller closes. Only a running server knows or can change the cluster's
// members: they live in the Raft log, and nothing in the data directory of a
// stopped server stands in for them.
func clusterRequest(method, path string, body []byte) (*http.Response, error) {
	apiURL, token := getAPIURL(), getAPIToken()
	if token == "" {
		return nil, fmt.Errorf("not signed in to the server at %s: run `anubis login` first", apiURL)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, apiURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the server at %s cannot be reached, and only a running server can do this: %w", apiURL, err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	var refusal struct {
		Error string `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&refusal) != nil || refusal.Error == "" {
		refusal.Error = "unexpected answer from " + apiURL
	}
	hint := ""
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		hint = "\nSign in again with `anubis login`."
	case refusal.Error == api.ErrClusterDisabled.Error():
		hint = "\nSet up a cluster with `anubis cluster init` (experimental)."
	}
	return nil, fmt.Errorf("%s (HTTP %d)%s", refusal.Error, resp.StatusCode, hint)
}

func exitOnError(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func summonNode()  { exitOnError(summon()) }
func banishNode()  { exitOnError(banish()) }
func showCluster() { exitOnError(printCluster()) }

func summon() error {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "Usage: anubis summon <address> [--name <node-id>] [--region <region>]\n")
		os.Exit(1)
	}

	addr := os.Args[2]
	nodeID := ""
	region := ""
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

	// Without --name the server asks the node at addr for its real node ID, so
	// the member is recorded under the ID it actually uses.
	body := map[string]string{"address": addr}
	if nodeID != "" {
		body["node_id"] = nodeID
	}
	if regionSet {
		body["region"] = region
	}
	reqBody, _ := json.Marshal(body)
	resp, err := clusterRequest(http.MethodPost, "/api/v1/cluster/nodes", reqBody)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var added struct {
		NodeID string `json:"node_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&added)
	fmt.Printf("✓ Node '%s' added to cluster successfully via API\n", firstNonEmptyString(added.NodeID, nodeID, addr))
	return nil
}

func banish() error {
	if len(os.Args) < 3 || strings.HasPrefix(os.Args[2], "-") {
		fmt.Fprintf(os.Stderr, "Usage: anubis banish <node-id>\n")
		os.Exit(1)
	}

	nodeID := os.Args[2]
	fmt.Printf("⚖️  Banishing Jackal %s...\n", nodeID)

	resp, err := clusterRequest(http.MethodDelete, "/api/v1/cluster/nodes/"+url.PathEscape(nodeID), nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	fmt.Printf("✓ Node '%s' removed from cluster via API\n", nodeID)
	return nil
}

func printCluster() error {
	fmt.Println("⚖️  AnubisWatch Necropolis — Cluster Status")
	fmt.Println("────────────────────────────────────────────")
	fmt.Println()

	var status api.ClusterStatus
	if err := clusterGet("/api/v1/cluster/status", &status); err != nil {
		return err
	}
	if !status.IsClustered && (status.NodeID == "" || status.NodeID == "standalone") {
		fmt.Println("Standalone: this server is not part of a cluster.")
		fmt.Println()
		fmt.Println("Use 'anubis cluster init' to set one up (experimental).")
		return nil
	}
	fmt.Printf("%-16s %s\n", "Raft State:", status.State)
	fmt.Printf("%-16s %s\n", "Current Node:", status.NodeID)
	fmt.Printf("%-16s %s\n", "Current Leader:", firstNonEmptyString(status.Leader, "none"))
	fmt.Printf("%-16s %d\n", "Term:", status.Term)
	fmt.Printf("%-16s %d\n", "Peer Count:", status.PeerCount)
	fmt.Printf("%-16s %v\n", "Clustered:", status.IsClustered)

	var peers []api.ClusterPeer
	if err := clusterGet("/api/v1/cluster/peers", &peers); err != nil {
		return fmt.Errorf("the members could not be listed: %w", err)
	}
	fmt.Println()
	table := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "NODE ID\tADDRESS\tREGION\tSTATE\tVERSION")
	for _, p := range peers {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", p.ID, firstNonEmptyString(p.Address, "-"),
			firstNonEmptyString(p.Region, "-"), firstNonEmptyString(p.State, "unknown"), firstNonEmptyString(p.Version, "-"))
	}
	_ = table.Flush()

	fmt.Println()
	fmt.Println("Add a node with 'anubis summon <address>', remove one with 'anubis banish <node-id>'.")
	return nil
}

func clusterGet(path string, into any) error {
	resp, err := clusterRequest(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		return fmt.Errorf("unexpected answer from %s: %w", getAPIURL(), err)
	}
	return nil
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
