// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg"
	"github.com/bborbe/claude-code-router/pkg/factory"
	"github.com/bborbe/claude-code-router/pkg/handler"
)

var _ = Describe("CreateRouterFromConfig stickySessions wiring", func() {
	var (
		aCount int32
		bCount int32
		aURL   string
		bURL   string
	)

	newCountingServer := func(count *int32) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			atomic.AddInt32(count, 1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		return srv
	}

	BeforeEach(func() {
		aCount, bCount = 0, 0
		srvA := newCountingServer(&aCount)
		srvB := newCountingServer(&bCount)
		aURL, bURL = srvA.URL, srvB.URL
		DeferCleanup(func() {
			srvA.Close()
			srvB.Close()
		})
	})

	buildRouter := func(sticky *bool) http.Handler {
		cfg := &pkg.Config{
			Router: pkg.Router{DefaultProvider: "pool"},
			Providers: map[string]pkg.Provider{
				"pool": {
					Models:         []string{"m*"},
					StickySessions: sticky,
					Upstreams: []pkg.Upstream{
						{
							Upstream:                 aURL,
							Weight:                   1,
							MaxConcurrentRequests:    8,
							MaxConcurrentWaitSeconds: 5,
						},
						{
							Upstream:                 bURL,
							Weight:                   1,
							MaxConcurrentRequests:    8,
							MaxConcurrentWaitSeconds: 5,
						},
					},
				},
			},
		}
		h, err := factory.CreateRouterFromConfig(context.Background(), cfg, isolatedRegistry())
		Expect(err).NotTo(HaveOccurred())
		return h
	}

	sessionedRequest := func(id string) *http.Request {
		req := httptest.NewRequest(
			http.MethodPost,
			"/v1/messages",
			http.NoBody,
		)
		req.Header.Set("Content-Type", "application/json")
		return req.WithContext(handler.ContextWithSessionID(req.Context(), id))
	}

	It("pins one session to one member when stickySessions is absent", func() {
		router := buildRouter(nil)
		for i := 0; i < 4; i++ {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, sessionedRequest("sticky-session"))
			Expect(rec.Code).To(Equal(http.StatusOK))
		}
		Expect(atomic.LoadInt32(&aCount) + atomic.LoadInt32(&bCount)).
			To(BeNumerically("==", 4))
		Expect(
			atomic.LoadInt32(&aCount) == 0 || atomic.LoadInt32(&bCount) == 0,
		).To(BeTrue(), "a sticky session must stay on one member")
	})

	It("spreads one session across members when stickySessions is false", func() {
		no := false
		router := buildRouter(&no)
		for i := 0; i < 4; i++ {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, sessionedRequest("sticky-session"))
			Expect(rec.Code).To(Equal(http.StatusOK))
		}
		Expect(atomic.LoadInt32(&aCount) + atomic.LoadInt32(&bCount)).
			To(BeNumerically("==", 4))
		Expect(atomic.LoadInt32(&aCount)).To(BeNumerically(">", 0))
		Expect(atomic.LoadInt32(&bCount)).To(BeNumerically(">", 0))
	})
})
