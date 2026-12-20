// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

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

// SlotTargetLoad is one upstream pool member's row under its provider in
// the /api/slots JSON response. Index is the member's zero-based position
// in the provider's configured upstreams list; Label is a short,
// non-secret eligibility tag (day, night, weekend, weekday, a raw window
// or weekday list) and is omitted when the member is always eligible.
// Limit is null when the member is uncapped.
type SlotTargetLoad struct {
	Index                 int      `json:"index"`
	Label                 string   `json:"label,omitempty"`
	Dispatched            int      `json:"dispatched"`
	Limit                 *float64 `json:"limit"`
	Queued                int      `json:"queued"`
	OutputTokensPerSecond float64  `json:"output_tokens_per_second"`
}

// SlotProviderLoad is one provider's row in the /api/slots JSON response.
// Limit and Utilization are null when the provider is uncapped (+Inf).
// Targets carries one entry per upstream pool member for multi-target
// providers and is omitted for single-target providers.
type SlotProviderLoad struct {
	Provider              string           `json:"provider"`
	Dispatched            int              `json:"dispatched"`
	Limit                 *float64         `json:"limit"`
	Queued                int              `json:"queued"`
	Utilization           *float64         `json:"utilization"`
	QueueWaitP95Seconds   float64          `json:"queue_wait_p95_seconds"`
	Rejected5m            int              `json:"rejected_5m"`
	Requests5m            int              `json:"requests_5m"`
	RejectionRate         float64          `json:"rejection_rate"`
	OutputTokensPerSecond float64          `json:"output_tokens_per_second"`
	Verdict               SlotVerdict      `json:"verdict"`
	Targets               []SlotTargetLoad `json:"targets,omitempty"`
}

// SlotLoadSnapshot is the /api/slots JSON response: the live per-provider
// load and verdict over the rolling window.
type SlotLoadSnapshot struct {
	GeneratedAt   string             `json:"generated_at"`
	WindowSeconds int                `json:"window_seconds"`
	Providers     []SlotProviderLoad `json:"providers"`
}
