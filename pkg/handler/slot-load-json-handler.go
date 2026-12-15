// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"encoding/json"
	"net/http"

	"github.com/bborbe/claude-code-router/pkg/api"
)

// NewSlotLoadJSONHandler serves the live per-provider slot load as JSON at
// GET /api/slots. It reads the tracker's in-process state at request time,
// so the page's poll every 1-2 s sees values within that lag instead of the
// 15-60 s Prometheus scrape/push lag.
func NewSlotLoadJSONHandler(tracker *SlotLoadTracker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var snapshot api.SlotLoadSnapshot
		if tracker != nil {
			snapshot = tracker.Snapshot()
		} else {
			snapshot = api.SlotLoadSnapshot{Providers: []api.SlotProviderLoad{}}
		}
		body, err := json.Marshal(snapshot)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(
				`{"error":{"code":"INTERNAL","message":"marshal slot load failed","details":{}}}`,
			))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(body)
	})
}
