// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package api holds the JSON wire contract the slot-load page consumes.
// The types live here, apart from the handler package that builds them, so
// tygo can generate frontend/src/types.ts from a package that carries only
// the contract and no handler internals.
package api

// SlotVerdict is the per-provider load classification the live page shows.
type SlotVerdict string

const (
	// SlotVerdictTooLow means slot utilization is below the good threshold
	// and no overload signal fired.
	SlotVerdictTooLow SlotVerdict = "too_low"
	// SlotVerdictGood means the provider is well loaded.
	SlotVerdictGood SlotVerdict = "good"
	// SlotVerdictTooHigh means at least one queue/overload signal fired.
	SlotVerdictTooHigh SlotVerdict = "too_high"
)

// SlotProviderLoad is one provider's row in the /api/slots JSON response.
// Limit and Utilization are null when the provider is uncapped (+Inf).
type SlotProviderLoad struct {
	Provider              string      `json:"provider"`
	Dispatched            int         `json:"dispatched"`
	Limit                 *float64    `json:"limit"`
	Queued                int         `json:"queued"`
	Utilization           *float64    `json:"utilization"`
	QueueWaitP95Seconds   float64     `json:"queue_wait_p95_seconds"`
	Rejected5m            int         `json:"rejected_5m"`
	Requests5m            int         `json:"requests_5m"`
	RejectionRate         float64     `json:"rejection_rate"`
	OutputTokensPerSecond float64     `json:"output_tokens_per_second"`
	Verdict               SlotVerdict `json:"verdict"`
}

// SlotLoadSnapshot is the /api/slots JSON response: the live per-provider
// load and verdict over the rolling window.
type SlotLoadSnapshot struct {
	GeneratedAt   string             `json:"generated_at"`
	WindowSeconds int                `json:"window_seconds"`
	Providers     []SlotProviderLoad `json:"providers"`
}
