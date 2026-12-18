// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/handler"
)

var _ = Describe("UpstreamPoolHandler utilization ranking and spillover", func() {
	pinnedRequest := func(sessionID string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		return req.WithContext(handler.ContextWithSessionID(req.Context(), sessionID))
	}
	keylessRequest := func() *http.Request {
		return httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	}
	servePinned := func(members []handler.UpstreamMember, sessionID string) string {
		pool := handler.NewUpstreamPoolHandler(context.Background(), members)
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest(sessionID))
		return rec.Body.String()
	}

	DescribeTable(
		"least-loaded keyless selection ranks by utilization (inFlight/cap), not raw count",
		func(aCap, aLoad, bCap, bLoad int, expectB bool) {
			a, b := &countingHandler{}, &countingHandler{}
			pool := handler.NewUpstreamPoolHandler(context.Background(), []handler.UpstreamMember{
				{
					Upstream: "https://a",
					Handler:  a,
					Weight:   1,
					Cap:      aCap,
					InFlight: func() int { return aLoad },
				},
				{
					Upstream: "https://b",
					Handler:  b,
					Weight:   1,
					Cap:      bCap,
					InFlight: func() int { return bLoad },
				},
			})
			rec := httptest.NewRecorder()
			pool.ServeHTTP(rec, keylessRequest())
			if expectB {
				Expect(a.invocations()).To(Equal(0))
				Expect(b.invocations()).To(Equal(1))
			} else {
				Expect(a.invocations()).To(Equal(1))
				Expect(b.invocations()).To(Equal(0))
			}
		},
		Entry("a full 4-cap member (4/4) loses to an 8-cap member at 5/8", 4, 4, 8, 5, true),
		Entry(
			"an idle 4-cap member (0/4) beats a lightly loaded 8-cap member (1/8)",
			4,
			0,
			8,
			1,
			false,
		),
		Entry(
			"equal utilization (1/4 vs 2/8) ties — first keyless tie-break is member a",
			4,
			1,
			8,
			2,
			false,
		),
		Entry("an uncapped member (cap 0) falls back to its raw count", 0, 1, 8, 5, true),
		Entry(
			"an uncapped member with a high raw count loses to a low-utilization capped one",
			0,
			5,
			8,
			2,
			true,
		),
	)

	It("spills a pinned request to a free sibling when the pinned member is saturated", func() {
		labels := []string{"a", "b", "c"}
		free := map[string]bool{"a": true, "b": true, "c": true}
		build := func() []handler.UpstreamMember {
			members := make([]handler.UpstreamMember, 0, len(labels))
			for _, l := range labels {
				label := l
				members = append(members, handler.UpstreamMember{
					Upstream: "https://" + label,
					Handler:  labelHandler(label),
					Weight:   1,
					Free:     func() bool { return free[label] },
				})
			}
			return members
		}
		pinned := servePinned(build(), "sess-0")
		Expect(labels).To(ContainElement(pinned))

		// The pinned member is free: the session stays pinned to it.
		Expect(servePinned(build(), "sess-0")).To(Equal(pinned))

		// The pinned member is saturated: the request spills to a sibling.
		free[pinned] = false
		Expect(servePinned(build(), "sess-0")).NotTo(Equal(pinned))
	})

	It("spills to the least-utilized free sibling", func() {
		labels := []string{"a", "b", "c"}
		free := map[string]bool{"a": true, "b": true, "c": true}
		caps := map[string]int{"a": 8, "b": 8, "c": 8}
		loads := map[string]int{"a": 0, "b": 0, "c": 0}
		build := func() []handler.UpstreamMember {
			members := make([]handler.UpstreamMember, 0, len(labels))
			for _, l := range labels {
				label := l
				members = append(members, handler.UpstreamMember{
					Upstream: "https://" + label,
					Handler:  labelHandler(label),
					Weight:   1,
					Cap:      caps[label],
					InFlight: func() int { return loads[label] },
					Free:     func() bool { return free[label] },
				})
			}
			return members
		}
		pinned := servePinned(build(), "sess-0")
		var siblings []string
		for _, l := range labels {
			if l != pinned {
				siblings = append(siblings, l)
			}
		}
		Expect(siblings).To(HaveLen(2))

		// Pinned member saturated; siblings both free but with different
		// utilization: siblings[0] cap 4 at 4/4 (full utilization), siblings[1]
		// cap 8 at 2/8. The spill target must be siblings[1].
		free[pinned] = false
		caps[siblings[0]] = 4
		loads[siblings[0]] = 4
		caps[siblings[1]] = 8
		loads[siblings[1]] = 2
		Expect(servePinned(build(), "sess-0")).To(Equal(siblings[1]))

		// A full sibling (Free false) is skipped even when its utilization is lower.
		free[siblings[1]] = false
		loads[siblings[1]] = 0
		Expect(servePinned(build(), "sess-0")).To(Equal(siblings[0]))
	})

	It("keeps the pinned member when no sibling has a free slot (queues as today)", func() {
		labels := []string{"a", "b", "c"}
		free := map[string]bool{"a": true, "b": true, "c": true}
		build := func() []handler.UpstreamMember {
			members := make([]handler.UpstreamMember, 0, len(labels))
			for _, l := range labels {
				label := l
				members = append(members, handler.UpstreamMember{
					Upstream: "https://" + label,
					Handler:  labelHandler(label),
					Weight:   1,
					Free:     func() bool { return free[label] },
				})
			}
			return members
		}
		pinned := servePinned(build(), "sess-0")
		for _, l := range labels {
			free[l] = false
		}
		Expect(servePinned(build(), "sess-0")).To(Equal(pinned))
	})

	It("keeps the pinned member when no Free func is wired (uncapped members never spill)", func() {
		labels := []string{"a", "b", "c"}
		build := func() []handler.UpstreamMember {
			members := make([]handler.UpstreamMember, 0, len(labels))
			for _, l := range labels {
				label := l
				members = append(members, handler.UpstreamMember{
					Upstream: "https://" + label,
					Handler:  labelHandler(label),
					Weight:   1,
				})
			}
			return members
		}
		first := servePinned(build(), "sess-0")
		for i := 0; i < 3; i++ {
			Expect(servePinned(build(), "sess-0")).To(Equal(first))
		}
	})
})
