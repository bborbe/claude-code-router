// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"math"
	"net/http"
	"time"

	libtime "github.com/bborbe/time"
)

// HostLimiter is the one shared concurrency budget for an upstream host
// (spec 019). The factory builds exactly one per distinct host and wraps
// every member handler resolving to that host via Wrap, so all of them
// draw from the same budget: one Slot, whose count and cap outlive a config
// reload when it comes from a SlotRegistry. Every wrapped handler reuses the
// concurrency limiter's queue/wait/429 semantics unchanged: excess requests
// queue for up to maxConcurrentWait, a request still waiting is answered
// HTTP 429 with the static Anthropic-shaped rate_limit_error body
// (limiter429Body — no host name, queue depth, or provider name), and a
// client that disconnects while queued never acquires a slot. The slot is
// held for the full request, including streaming SSE responses. An unlimited
// host never queues and never answers 429; its requests are only counted, so
// InFlight is meaningful for every host.
type HostLimiter struct {
	slot   *Slot
	wait   time.Duration
	waiter libtime.WaiterDuration
}

// NewHostLimiter returns the shared budget for one upstream host.
// maxConcurrentRequests <= 0 means unlimited. maxConcurrentWait must be
// > 0 on a capped limiter; the factory resolves the 30s default before
// constructing. waiter times the host-slot queue wait exactly as it does
// for NewConcurrencyLimiter; it is required.
func NewHostLimiter(
	maxConcurrentRequests int,
	maxConcurrentWait time.Duration,
	waiter libtime.WaiterDuration,
) *HostLimiter {
	return NewSlotHostLimiter(
		newStandaloneSlot(maxConcurrentRequests),
		maxConcurrentWait,
		waiter,
	)
}

// NewSlotHostLimiter is NewHostLimiter drawing from a slot of a
// SlotRegistry, which carries the host's cap and in-flight count.
func NewSlotHostLimiter(
	slot *Slot,
	maxConcurrentWait time.Duration,
	waiter libtime.WaiterDuration,
) *HostLimiter {
	if waiter == nil {
		// Same guard as NewConcurrencyLimiter: a nil waiter panics in the
		// waiter goroutine, outside net/http's recover.
		waiter = libtime.NewWaiterDuration()
	}
	return &HostLimiter{slot: slot, wait: maxConcurrentWait, waiter: waiter}
}

// Wrap returns next guarded by this host's shared budget. Every handler
// returned by Wrap on the same HostLimiter shares one budget.
//
// The returned limiter reuses the concurrencyLimiter type but is built as a
// raw literal rather than through NewConcurrencyLimiter. Wrap is called once
// per upstream member, so each returned wrapper carries its own provider
// label while the slot it draws from is shared across every provider
// resolving to that host. queueWait is the same ccrouter_queue_wait_seconds
// histogram the member limiter observes, so a request refused after waiting
// for a host slot is attributed to the provider it routed to — the same
// label its ccrouter_rejected_total{reason="host_queue_timeout"} series
// carries. A host-slot timeout records host_queue_timeout rather than the
// member limiter's queue_timeout, so a saturated host budget is
// distinguishable from a saturated member cap. A nil queueWait disables the
// observation without changing the request path. now is set explicitly —
// the type's clock is read on the waiting path, and a literal that omitted
// it would nil-panic on the first host-slot timeout.
func (h *HostLimiter) Wrap(
	next http.Handler,
	provider string,
	queueWait QueueWaitObserver,
) http.Handler {
	return &concurrencyLimiter{
		next:         next,
		provider:     provider,
		slot:         h.slot,
		wait:         h.wait,
		waiter:       h.waiter,
		now:          realNow,
		queueWait:    queueWait,
		rejectReason: rejectionReasonHostQueueTimeout,
	}
}

// Limit returns the host's shared budget (maxConcurrentRequests), or +Inf
// for an unlimited host. It backs ccrouter_upstream_limit{host}.
func (h *HostLimiter) Limit() float64 {
	limit := h.slot.Limit()
	if limit <= 0 {
		return math.Inf(1)
	}
	return float64(limit)
}

// InFlight returns the host's current in-flight request count, requests
// still running on a handler tree a reload replaced included. After a
// reload lowers the cap it can exceed Limit until enough of them finish.
func (h *HostLimiter) InFlight() int {
	return h.slot.InFlight()
}
