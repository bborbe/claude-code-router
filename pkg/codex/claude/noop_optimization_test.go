// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/noop_optimization_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("normalizes non-string tool name", func() {
		input := []byte(`{"messages":[],"tools":[{"name":123,"input_schema":{"type":"object"}}]}`)

		output, _ := ConvertClaudeRequestToCodex("gpt-test", input, false)

		name := ojson.GetBytesNoCopy(output, "tools.0.name")
		Expect(name.Type).To(Equal(ojson.String), "tools.0.name = %s, want string 123", name.Raw)
		Expect(name.String()).To(Equal("123"), "tools.0.name = %s, want string 123", name.Raw)
	})
})
