package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Sampler produces samples; *Collector implements it.
type Sampler interface {
	Sample() (core.AgentSample, error)
}

// PushURL builds the endpoint for a server and soul token. The server is the
// operator's own, so private addresses are fine; credentials in the URL are
// not, and the token must look like a heartbeat token.
func PushURL(server, token string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("server must be an http:// or https:// URL")
	}
	if u.User != nil {
		return "", errors.New("server URL must not carry credentials; pass the token separately")
	}
	if !core.ValidHeartbeatToken(token) {
		return "", errors.New("token is not a valid ping token (copy it from the soul's heartbeat details)")
	}
	u.RawQuery, u.Fragment = "", ""
	u.ForceQuery = false
	return strings.TrimRight(u.String(), "/") + "/api/v1/agent/" + token, nil
}

// PushError is a failed push. Retry is the server's Retry-After, if any.
type PushError struct {
	Status int
	Retry  time.Duration
	Msg    string
}

func (e *PushError) Error() string { return fmt.Sprintf("server answered %d: %s", e.Status, e.Msg) }

// Permanent reports a rejection that retrying will not fix.
func (e *PushError) Permanent() bool {
	return e.Status == http.StatusNotFound || e.Status == http.StatusBadRequest || e.Status == http.StatusRequestEntityTooLarge
}

// Push sends one sample. The endpoint carries the secret, so errors never
// include it.
func Push(ctx context.Context, client *http.Client, endpoint string, sample core.AgentSample) error {
	body, err := json.Marshal(sample)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("bad request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "anubis-agent/"+sample.Version)
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the URL: it contains the token
		}
		return fmt.Errorf("push failed: %w", err)
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	pe := &PushError{Status: resp.StatusCode, Msg: strings.TrimSpace(string(msg))}
	retryAfter := resp.Header.Get("Retry-After")
	if secs, err := strconv.ParseInt(retryAfter, 10, 64); err == nil && secs > 0 {
		if secs > math.MaxInt64/int64(time.Second) {
			pe.Retry = time.Duration(math.MaxInt64)
		} else {
			pe.Retry = time.Duration(secs) * time.Second
		}
	} else if date, err := http.ParseTime(retryAfter); err == nil {
		pe.Retry = max(time.Until(date), 0)
	}
	return pe
}

// Options configure Run.
type Options struct {
	Endpoint string
	Interval time.Duration
	Client   *http.Client
	Sampler  Sampler
	// Logf receives progress and errors (never the token). Nil is silent.
	Logf func(format string, args ...any)
	// Sleep waits d or until ctx ends; tests replace it.
	Sleep func(ctx context.Context, d time.Duration)
}

const (
	maxBackoff = 5 * time.Minute
	// MinInterval and MaxInterval bound --interval (the soul's weight should
	// match it).
	MinInterval = 5 * time.Second
	MaxInterval = 5 * time.Minute
)

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Run samples and pushes every interval until ctx ends. Failures never stop
// it: a sample that cannot be read is skipped, a push that fails is retried
// after an exponential backoff (honouring Retry-After), and the next sample
// is always fresh. A token the server does not know is logged loudly but
// retried too, since the soul may simply not be created yet.
func Run(ctx context.Context, o Options) {
	logf := o.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	sleep := o.Sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	failures := 0
	for ctx.Err() == nil {
		wait := o.Interval
		sample, err := o.Sampler.Sample()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logf("sample failed, skipping: %v", err)
		} else if err := Push(ctx, o.Client, o.Endpoint, sample); ctx.Err() != nil {
			return
		} else if err != nil {
			failures++
			wait = max(o.Interval, backoff(o.Interval, failures))
			hint := ""
			var pe *PushError
			if errors.As(err, &pe) {
				if pe.Retry > wait {
					wait = pe.Retry
				}
				if pe.Permanent() {
					hint = "; check the token and that the soul has an agent block"
				}
			}
			logf("push failed (attempt %d, retry in %s): %v%s", failures, wait.Round(time.Second), err, hint)
		} else {
			if failures > 0 {
				logf("push recovered after %d failed attempts", failures)
			}
			failures = 0
		}
		sleep(ctx, wait)
	}
}

func backoff(base time.Duration, failures int) time.Duration {
	d := base
	for i := 1; i < failures && d < maxBackoff; i++ {
		d *= 2
	}
	return min(d, maxBackoff)
}
