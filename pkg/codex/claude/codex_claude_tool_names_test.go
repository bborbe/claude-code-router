// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_tool_names_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const gatewayPrefix = "mcp__gateway__mcp_github-12345678-9abc-def0-1234-56789abcdef0-12345678_"

var _ = Describe("tool names", func() {
	It("buildShortNameMap keeps gateway tool names distinct", func() {
		names := []string{
			gatewayPrefix + "add-comment-to-pending-review",
			gatewayPrefix + "create-branch",
			gatewayPrefix + "get_file_contents",
			"mcp__gateway__mcp_playwright-browser-67892a0b_browser_click",
			"Bash",
		}
		m := buildShortNameMap(names)
		want := map[string]string{
			names[0]: "mcp__github_add-comment-to-pending-review",
			names[1]: "mcp__github_create-branch",
			names[2]: "mcp__github_get_file_contents",
			names[3]: "mcp__gateway__mcp_playwright-browser-67892a0b_browser_click",
			names[4]: "Bash",
		}
		for orig, short := range want {
			Expect(m[orig]).To(Equal(short), "short(%q)", orig)
			Expect(
				len(m[orig]),
			).To(BeNumerically("<=", 64), "short(%q) is %d chars", orig, len(m[orig]))
		}
	})

	It("buildShortNameMap disambiguates same tool on two servers", func() {
		a := gatewayPrefix + "create-branch"
		b := "mcp__gateway__mcp_github-0b9e7c1d-1111-2222-3333-444455556666-89abcdef_create-branch"
		m := buildShortNameMap([]string{a, b})
		Expect(m[a]).NotTo(Equal(m[b]), "both servers mapped to %q", m[a])
		Expect(strings.HasPrefix(m[b], "mcp__github_create-branch")).
			To(BeTrue(), "second server lost its readable name: %q", m[b])
	})

	It("reverse map restores readable gateway names", func() {
		orig := gatewayPrefix + "add-issue-comment"
		req := []byte(`{"tools":[{"name":"` + orig + `","input_schema":{"type":"object"}}]}`)
		rev := buildReverseMapFromClaudeOriginalShortToOriginal(req)
		Expect(rev["mcp__github_add-issue-comment"]).To(Equal(orig))
		Expect(shortenNameIfNeeded(orig)).To(Equal("mcp__github_add-issue-comment"))
	})

	It("shortenNameIfNeeded falls back for unknown long names", func() {
		long := "mcp__srv__" + strings.Repeat("x", 80)
		got := shortenNameIfNeeded(long)
		Expect(got).To(HaveLen(64))
		Expect(got).To(HavePrefix("mcp__xxx"))
	})
})
