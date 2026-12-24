package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
	"gopkg.in/yaml.v3"
)

func exitError(err error) {
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	os.Exit(1)
}

// apiError describes a refused API request with the server's own words.
func apiError(resp *http.Response) error {
	if resp.StatusCode == http.StatusUnauthorized {
		return errors.New("the saved session is not valid (any more); run `anubis login`")
	}
	var body struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	if body.Error == "" {
		return fmt.Errorf("API returned status %d", resp.StatusCode)
	}
	return fmt.Errorf("%s (status %d)", body.Error, resp.StatusCode)
}

// watchTarget completes what a user types after `anubis watch`: a target with
// a scheme says its type, host:port is a TCP check, anything else a website.
func watchTarget(checkType, target string) (string, string) {
	scheme, rest, hasScheme := strings.Cut(target, "://")
	if checkType == "" {
		checkType = "http"
		switch strings.ToLower(scheme) {
		case "tcp", "tcp+tls", "icmp", "ws", "wss":
			if hasScheme {
				checkType = map[string]string{"tcp": "tcp", "tcp+tls": "tcp", "icmp": "icmp", "ws": "websocket", "wss": "websocket"}[strings.ToLower(scheme)]
			}
		}
		if !hasScheme {
			if host, port, err := net.SplitHostPort(target); err == nil && host != "" {
				if _, err := strconv.ParseUint(port, 10, 16); err == nil {
					checkType = "tcp"
				}
			}
		}
	}
	switch checkType {
	case "http":
		if !hasScheme {
			target = "https://" + target
		}
	case "websocket": // needs its ws:// or wss://
	default:
		if hasScheme {
			target = rest
		}
	}
	return checkType, target
}

// allSouls returns every workspace's souls, from the running server if there
// is one.
func allSouls(ctx context.Context) ([]*core.Soul, error) {
	store, err := openLocalStorage()
	if errors.Is(err, storage.ErrDataDirLocked) {
		return requestLiveSouls(getDataDir())
	}
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return systemSouls(ctx, store)
}

// liveSoulsCommand runs a `souls` subcommand while the server holds the data.
func liveSoulsCommand(subcmd string, args []string) error {
	if subcmd == "export" {
		souls, err := requestLiveSouls(getDataDir())
		if err != nil {
			return err
		}
		kept := make([]*core.Soul, 0, len(souls))
		for _, soul := range souls {
			if soul.WorkspaceID == "" || soul.WorkspaceID == "default" {
				kept = append(kept, soul)
			}
		}
		writeSoulsExport(kept)
		return nil
	}

	replace, arg := false, ""
	for _, a := range args {
		switch {
		case a == "--replace" && subcmd == "import":
			replace = true
		case !strings.HasPrefix(a, "-") && arg == "":
			arg = a
		default:
			return fmt.Errorf("unexpected argument %q; see anubis souls", a)
		}
	}
	if arg == "" {
		return fmt.Errorf("anubis souls %s needs an argument; see anubis souls", subcmd)
	}
	token := getAPIToken()
	if token == "" {
		return errors.New("the server is running; sign in first with `anubis login`")
	}
	api := soulAPI{url: getAPIURL(), token: token}
	if subcmd == "remove" {
		return api.remove(arg)
	}
	souls, err := readSoulsFile(arg)
	if err != nil {
		return err
	}
	return api.load(souls, replace)
}

func readSoulsFile(path string) ([]*core.Soul, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the file the user named
	if err != nil {
		return nil, err
	}
	var souls []*core.Soul
	if strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml") {
		err = yaml.Unmarshal(data, &souls)
	} else {
		err = json.Unmarshal(data, &souls)
	}
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for i, soul := range souls {
		if soul == nil {
			return nil, fmt.Errorf("soul at index %d is null", i)
		}
	}
	if len(souls) == 0 {
		return nil, fmt.Errorf("no souls in %s", path)
	}
	return souls, nil
}

type soulAPI struct{ url, token string }

func (a soulAPI) send(method, id string, soul *core.Soul) error {
	var body []byte
	if soul != nil {
		var err error
		if body, err = json.Marshal(soul); err != nil {
			return err
		}
	}
	target := a.url + "/api/v1/souls"
	if id != "" {
		target += "/" + url.PathEscape(id)
	}
	for {
		req, err := http.NewRequestWithContext(context.Background(), method, target, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+a.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		// A large file runs into the API's rate limit; wait as told.
		wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		if resp.StatusCode == http.StatusTooManyRequests && wait > 0 && wait <= 120 {
			resp.Body.Close()
			fmt.Fprintf(os.Stderr, "Rate limit reached, continuing in %d s...\n", wait)
			time.Sleep(time.Duration(wait) * time.Second)
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return apiError(resp)
		}
		return nil
	}
}

func (a soulAPI) remove(nameOrID string) error {
	souls, err := fetchJudgeSouls(a.url, a.token)
	if err != nil {
		return err
	}
	var found []judgeSoul
	for _, soul := range souls {
		if soul.ID == nameOrID {
			found = []judgeSoul{soul}
			break
		}
		if soul.Name == nameOrID {
			found = append(found, soul)
		}
	}
	switch len(found) {
	case 0:
		return fmt.Errorf("soul '%s' not found", nameOrID)
	case 1:
	default:
		ids := make([]string, len(found))
		for i, soul := range found {
			ids[i] = soul.ID + " (" + soul.Target + ")"
		}
		return fmt.Errorf("%d souls are named '%s'; remove one by its ID: %s", len(found), nameOrID, strings.Join(ids, ", "))
	}
	if err := a.send(http.MethodDelete, found[0].ID, nil); err != nil {
		return err
	}
	fmt.Printf("✓ Soul removed: %s (%s)\n", found[0].Name, found[0].ID)
	return nil
}

// load adds souls that the server does not have, matched by ID, else by name.
// With replace it also updates those it has, which keeps their history, and
// then removes the ones missing from souls, unless something failed before.
func (a soulAPI) load(souls []*core.Soul, replace bool) error {
	existing, err := fetchJudgeSouls(a.url, a.token)
	if err != nil {
		return err
	}
	matches := make([]string, len(souls))
	used := make(map[string]bool)
	match := func(same func(*core.Soul, judgeSoul) bool) {
		for i, soul := range souls {
			for _, have := range existing {
				if matches[i] == "" && !used[have.ID] && same(soul, have) {
					matches[i], used[have.ID] = have.ID, true
				}
			}
		}
	}
	match(func(s *core.Soul, have judgeSoul) bool { return s.ID != "" && s.ID == have.ID })
	match(func(s *core.Soul, have judgeSoul) bool { return s.Name == have.Name })

	added, updated, skipped, removed, failed := 0, 0, 0, 0, 0
	report := func(name string, err error, count *int) {
		if err != nil {
			failed++
			fmt.Fprintf(os.Stderr, "Error: %s: %v\n", name, err)
			return
		}
		*count++
	}
	for i, soul := range souls {
		switch {
		case matches[i] == "":
			report(soul.Name, a.send(http.MethodPost, "", soul), &added)
		case replace:
			report(soul.Name, a.send(http.MethodPut, matches[i], soul), &updated)
		default:
			skipped++
		}
	}
	if replace && failed == 0 {
		for _, have := range existing {
			if !used[have.ID] {
				report(have.Name, a.send(http.MethodDelete, have.ID, nil), &removed)
			}
		}
	}
	fmt.Printf("✓ Added %d souls", added)
	for _, part := range []struct {
		n    int
		text string
	}{{updated, "updated %d"}, {skipped, "skipped %d (already exist)"}, {removed, "removed %d"}} {
		if part.n > 0 {
			fmt.Printf(", "+part.text, part.n)
		}
	}
	fmt.Println()
	if failed > 0 {
		return fmt.Errorf("%d souls failed", failed)
	}
	return nil
}
