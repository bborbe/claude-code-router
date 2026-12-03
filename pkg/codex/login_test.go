// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package codex_test

import (
	"context"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/codex"
)

var _ = Describe("Login callback", func() {
	var (
		outcomes chan codex.CallbackOutcome
		handler  http.Handler
	)

	BeforeEach(func() {
		outcomes = make(chan codex.CallbackOutcome, 2)
		handler = codex.NewCallbackHandlerForTest(context.Background(), "good-state", outcomes)
	})

	hit := func(query string) int {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/callback?"+query, nil))
		return rec.Code
	}

	It("answers 400 on a state mismatch and keeps waiting for the real callback", func() {
		Expect(hit("state=forged&code=evil")).To(Equal(http.StatusBadRequest))
		Expect(outcomes).NotTo(Receive())
		Expect(hit("state=good-state&code=real")).To(Equal(http.StatusOK))
		Expect(outcomes).To(Receive(Equal(codex.CallbackOutcome{Code: "real"})))
	})

	It("delivers an authorization error carrying the right state", func() {
		Expect(hit("state=good-state&error=access_denied")).To(Equal(http.StatusBadRequest))
		var got codex.CallbackOutcome
		Expect(outcomes).To(Receive(&got))
		Expect(got.Err).To(MatchError(ContainSubstring("access_denied")))
	})
})
