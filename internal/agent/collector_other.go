//go:build !linux

package agent

import (
	"errors"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Supported reports whether this platform can collect samples.
const Supported = false

// Collector is a stub: the host agent reads /proc and so runs on Linux only.
type Collector struct {
	ProcRoot string
	Version  string
}

// NewCollector returns a collector that always fails.
func NewCollector(version string) *Collector { return &Collector{Version: version} }

// Sample always fails on this platform.
func (c *Collector) Sample() (core.AgentSample, error) {
	return core.AgentSample{}, errors.New("the host agent is supported on Linux only")
}
