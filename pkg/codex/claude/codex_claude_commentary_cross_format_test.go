// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_commentary_cross_format_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
)

// A client may replay CPA-relayed commentary history to a non-Codex upstream.
// Every Claude request translator must restore the internal marker as plain
// assistant text before its own thinking handling, and the marker literal must
// never appear in the translated request.
const crossFormatCommentaryPayload = `{"model":"test-model","messages":[{"role":"user","content":"First turn"},{"role":"assistant","content":[{"type":"thinking","thinking":"COMMENTARY_SENTINEL","signature":"cpa:commentary:v1"},{"type":"text","text":"FINAL_SENTINEL"}]},{"role":"user","content":"Next turn"}]}`

func assertCommentaryRestoredAsText(t *testing.T, name string, out []byte, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: conversion error: %v", name, err)
	}
	if strings.Contains(string(out), "cpa:commentary:v1") {
		t.Fatalf("%s: internal marker leaked into translated request: %s", name, out)
	}
	if !strings.Contains(string(out), "COMMENTARY_SENTINEL") {
		t.Fatalf("%s: commentary text lost in translation: %s", name, out)
	}
	if !strings.Contains(string(out), "FINAL_SENTINEL") {
		t.Fatalf("%s: final text lost in translation: %s", name, out)
	}
}

// The upstream suite runs this payload through the OpenAI, Gemini,
// Interactions and Antigravity Claude translators. This port ships only the
// Codex translator, so the same contract is asserted against it.
func TestCommentaryMarkerRestoredByCodexTranslator(t *testing.T) {
	out, err := ConvertClaudeRequestToCodex(
		"test-model",
		[]byte(crossFormatCommentaryPayload),
		false,
	)
	assertCommentaryRestoredAsText(t, "codex", out, err)
	if ojson.GetBytesNoCopy(out, "input.1.type").String() == "reasoning" {
		t.Fatalf("codex: commentary must not become a reasoning item: %s", out)
	}
}
