// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/noop_optimization_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestConvertClaudeRequestToCodexNormalizesNonStringToolName(t *testing.T) {
	input := []byte(`{"messages":[],"tools":[{"name":123,"input_schema":{"type":"object"}}]}`)

	output, _ := ConvertClaudeRequestToCodex("gpt-test", input, false)

	name := ojson.GetBytesNoCopy(output, "tools.0.name")
	if name.Type != ojson.String || name.String() != "123" {
		t.Fatalf("tools.0.name = %s, want string 123", name.Raw)
	}
}
