// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"context"
	"errors"
	"net"
	"net/http"
	"syscall"
)

// localNetworkFailureContextKey is an unexported type to avoid collisions
// with other context values.
type localNetworkFailureContextKey struct{}

// localNetworkFailureSlot is a per-request value shared between the gates
// that judge an upstream's health (creators) and the proxy handler (writer)
// through the request context. The proxy answers every transport error with
// the same 502, so the status alone cannot tell a dead upstream from a
// router that has no network; the slot carries that difference back
// (spec 023). It has the same shape as rejectionSlot: a pointer, written
// synchronously in the request's own goroutine, so it needs no lock.
type localNetworkFailureSlot struct {
	failed bool
}

// withLocalNetworkFailureSlot returns the request carrying a shared slot,
// and the slot. A slot an outer gate already injected is reused, so nested
// gates all see the failure.
func withLocalNetworkFailureSlot(r *http.Request) (*http.Request, *localNetworkFailureSlot) {
	if slot := localNetworkFailureSlotFromContext(r.Context()); slot != nil {
		return r, slot
	}
	slot := &localNetworkFailureSlot{}
	ctx := context.WithValue(r.Context(), localNetworkFailureContextKey{}, slot)
	return r.WithContext(ctx), slot
}

// localNetworkFailureSlotFromContext returns the shared slot carried by ctx,
// or nil when no gate injected one.
func localNetworkFailureSlotFromContext(ctx context.Context) *localNetworkFailureSlot {
	slot, _ := ctx.Value(localNetworkFailureContextKey{}).(*localNetworkFailureSlot)
	return slot
}

// recordLocalNetworkFailure marks the request's shared slot. It is a no-op
// when no gate injected one.
func recordLocalNetworkFailure(r *http.Request) {
	if slot := localNetworkFailureSlotFromContext(r.Context()); slot != nil {
		slot.failed = true
	}
}

// isLocalNetworkError reports whether a transport error means the router's
// own network is missing rather than that the upstream failed: a DNS lookup
// error (including a lookup timeout), or no route to the network or host.
//
// A connect timeout or a refused connection to a resolved address is not
// one: that is also what a dead upstream looks like, so it must keep
// counting toward the circuit breaker.
func isLocalNetworkError(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) ||
		errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH) ||
		errors.Is(err, syscall.ENETDOWN)
}
