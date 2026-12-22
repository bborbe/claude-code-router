// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"sync"
	stdtime "time"

	"github.com/prometheus/client_golang/prometheus"
)

// ColdGateRegistry owns the admission state of the cold-start gates, one per
// provider. It outlives a single handler tree: the factory passes the same
// registry to every rebuild, so a SIGHUP reload neither forgets which
// sessions are established nor hands out a second cold-prefill budget while
// prefill admitted by the replaced tree is still running. States are never
// removed: there is one per provider name ever configured, and its session
// map is pruned by the gate.
type ColdGateRegistry struct {
	mu     sync.Mutex
	states map[string]*coldGateState
}

// NewColdGateRegistry returns an empty registry.
func NewColdGateRegistry() *ColdGateRegistry {
	return &ColdGateRegistry{states: make(map[string]*coldGateState)}
}

// state returns the provider's state, creating it on first use.
func (r *ColdGateRegistry) state(provider string) *coldGateState {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.states[provider]
	if !ok {
		s = newColdGateState(provider)
		r.states[provider] = s
	}
	return s
}

// PublishTo makes gauge the one the in-flight cold tokens are reported on.
// Every handler tree registers its own collectors, so the factory calls this
// once a rebuilt tree is complete; until then the running tree's gauge stays
// current even if the rebuild fails.
func (r *ColdGateRegistry) PublishTo(gauge *prometheus.GaugeVec) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.states {
		s.publishTo(gauge)
	}
}

// coldGateState is what a cold-start gate has to remember between requests:
// the sessions seen, the cold prefill in flight, and the new-session token
// bucket. The gates of a replaced and a rebuilt handler tree share one.
type coldGateState struct {
	provider string

	// mu guards every field below. They are mutated from concurrent request
	// goroutines, possibly of two handler trees at once.
	mu             sync.Mutex
	seen           map[string]stdtime.Time
	lastPrune      stdtime.Time
	inFlightTokens int
	gauge          *prometheus.GaugeVec // reports inFlightTokens; may be nil
	rateTokens     int
	rateLastRefill stdtime.Time
	// notify is the broadcast channel waiters select on; broadcastLocked
	// closes and replaces it on every state transition that can free budget,
	// so every waiter re-reads state after waking.
	notify chan struct{}
}

// newColdGateState returns the state of a provider no request was admitted
// for yet. The rate bucket starts full, and refillLocked sets rateLastRefill
// while it is full, so no clock is needed here.
func newColdGateState(provider string) *coldGateState {
	return &coldGateState{
		provider:   provider,
		seen:       make(map[string]stdtime.Time),
		rateTokens: coldGateRateTokenCap,
		notify:     make(chan struct{}),
	}
}

func (s *coldGateState) publishTo(gauge *prometheus.GaugeVec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gauge = gauge
	if s.inFlightTokens > 0 {
		s.addTokensLocked(0)
	}
}

// addTokensLocked changes the in-flight cold tokens by delta and reports the
// result. Must be called with mu held.
func (s *coldGateState) addTokensLocked(delta int) {
	s.inFlightTokens += delta
	if s.gauge != nil {
		s.gauge.WithLabelValues(s.provider).Set(float64(s.inFlightTokens))
	}
}

// broadcastLocked wakes every waiter so it re-reads the gate state. Call it
// only where state is freed — a reservation release — never on an admission,
// which frees nothing and would wake the whole queue to no purpose. Must be
// called with mu held.
func (s *coldGateState) broadcastLocked() {
	close(s.notify)
	s.notify = make(chan struct{})
}
