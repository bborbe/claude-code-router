// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI (new; replaces sdk/translator envelope registry);
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import "context"

// Test-only stand-in for upstream's sdk/translator request-envelope
// registry: this port has exactly one direction (Claude -> Codex), so the
// envelope translation is a direct call.

const (
	formatClaude = "claude"
	formatCodex  = "codex"
)

type requestEnvelope struct {
	Format string
	Model  string
	Body   []byte
	Stream bool
	Err    error
}

func translateRequestEnvelope(
	ctx context.Context,
	from, to string,
	req requestEnvelope,
) requestEnvelope {
	if from != formatClaude || to != formatCodex {
		return req
	}
	req.Body, req.Err = ConvertClaudeRequestToCodexContext(ctx, req.Model, req.Body, req.Stream)
	return req
}
