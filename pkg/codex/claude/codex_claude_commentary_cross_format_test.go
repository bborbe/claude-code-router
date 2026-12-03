// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_commentary_cross_format_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// A client may replay CPA-relayed commentary history to a non-Codex upstream.
// Every Claude request translator must restore the internal marker as plain
// assistant text before its own thinking handling, and the marker literal must
// never appear in the translated request.
const crossFormatCommentaryPayload = `{"model":"test-model","messages":[{"role":"user","content":"First turn"},{"role":"assistant","content":[{"type":"thinking","thinking":"COMMENTARY_SENTINEL","signature":"cpa:commentary:v1"},{"type":"text","text":"FINAL_SENTINEL"}]},{"role":"user","content":"Next turn"}]}`

func assertCommentaryRestoredAsText(name string, out []byte, err error) {
	Expect(err).NotTo(HaveOccurred(), "%s: conversion error", name)
	Expect(string(out)).NotTo(ContainSubstring("cpa:commentary:v1"),
		"%s: internal marker leaked into translated request", name)
	Expect(string(out)).To(ContainSubstring("COMMENTARY_SENTINEL"),
		"%s: commentary text lost in translation", name)
	Expect(string(out)).To(ContainSubstring("FINAL_SENTINEL"),
		"%s: final text lost in translation", name)
}

// The upstream suite runs this payload through the OpenAI, Gemini,
// Interactions and Antigravity Claude translators. This port ships only the
// Codex translator, so the same contract is asserted against it.
var _ = Describe("commentary marker cross-format", func() {
	It("is restored by the Codex translator", func() {
		out, err := ConvertClaudeRequestToCodex(
			"test-model",
			[]byte(crossFormatCommentaryPayload),
			false,
		)
		assertCommentaryRestoredAsText("codex", out, err)
		Expect(ojson.GetBytesNoCopy(out, "input.1.type").String()).NotTo(Equal("reasoning"),
			"codex: commentary must not become a reasoning item: %s", out)
	})
})
