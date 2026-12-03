// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package codex

import (
	"context"
	"net/http"
)

// CallbackOutcome is the test view of one delivered callbackResult.
type CallbackOutcome struct {
	Code string
	Err  error
}

// NewCallbackHandlerForTest exposes newCallbackHandler; outcomes receives
// every result the handler delivers.
func NewCallbackHandlerForTest(
	ctx context.Context,
	state string,
	outcomes chan<- CallbackOutcome,
) http.Handler {
	results := make(chan callbackResult, 1)
	h := newCallbackHandler(ctx, state, results)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		select {
		case res := <-results:
			outcomes <- CallbackOutcome{Code: res.code, Err: res.err}
		default:
		}
	})
}
