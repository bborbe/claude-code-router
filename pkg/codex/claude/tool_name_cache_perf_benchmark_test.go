// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/tool_name_cache_perf_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"context"
	"strings"
	"testing"
)

func BenchmarkCodexClaudeLongRequestToolCalls(b *testing.B) {
	longA := "mcp__very_long_server_name_for_testing__" + strings.Repeat("a", 40)
	longB := "mcp__very_long_server_name_for_testing__" + strings.Repeat("a", 39) + "b"
	shortOf := buildShortNameMap([]string{longA, longB, "Read", "Write"})
	request := perfCodexClaudeRequest([]string{longA, longB, "Read", "Write"})
	names := []string{
		shortOf[longA],
		shortOf[longB],
		"Read",
		"Write",
		shortOf[longA],
		shortOf[longB],
		"Read",
		"Write",
	}
	events := perfCodexEvents(names)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var param any
		for _, event := range events {
			ConvertCodexResponseToClaude(context.Background(), "", request, nil, event, &param)
		}
	}
}
