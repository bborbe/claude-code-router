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

var _ = Describe("UpstreamPoolHandler co-located pool selection", func() {
	pinnedRequest := func(sessionID string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		return req.WithContext(handler.ContextWithSessionID(req.Context(), sessionID))
	}
	servePool := func(pool http.Handler, sessionID string) string {
		rec := httptest.NewRecorder()
		pool.ServeHTTP(rec, pinnedRequest(sessionID))
		return rec.Body.String()
	}

	It("spreads a pinned session across co-located members by current utilization", func() {
		labels := []string{"a", "b", "c"}
		loads := map[string]int{"a": 0, "b": 0, "c": 0}
		members := make([]handler.UpstreamMember, 0, len(labels))
		for _, l := range labels {
			label := l
			members = append(members, handler.UpstreamMember{
				Upstream: "https://api.example",
				Handler:  labelHandler(label),
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return loads[label] },
			})
		}

		// With equal loads the round-robin tie-break spreads successive
		// requests of the same session id across different members.
		pool := handler.NewUpstreamPoolHandler(context.Background(), members)
		seen := map[string]bool{}
		for i := 0; i < len(labels); i++ {
			seen[servePool(pool, "sess-0")] = true
		}
		Expect(seen).To(HaveLen(len(labels)))

		// The least-utilized member wins even for a session that previously
		// hit another member.
		loads["a"], loads["b"], loads["c"] = 3, 1, 2
		Expect(servePool(pool, "sess-0")).To(Equal("b"))
		loads["a"], loads["b"], loads["c"] = 3, 5, 2
		Expect(servePool(pool, "sess-0")).To(Equal("c"))
	})

	It("keeps session pinning for pools with distinct upstream URLs", func() {
		labels := []string{"a", "b", "c"}
		members := make([]handler.UpstreamMember, 0, len(labels))
		for _, l := range labels {
			label := l
			members = append(members, handler.UpstreamMember{
				Upstream: "https://" + label,
				Handler:  labelHandler(label),
				Weight:   1,
				Cap:      8,
				InFlight: func() int { return 0 },
			})
		}
		pool := handler.NewUpstreamPoolHandler(context.Background(), members)
		first := servePool(pool, "sess-0")
		for i := 0; i < 5; i++ {
			Expect(servePool(pool, "sess-0")).To(Equal(first))
		}
	})
})
