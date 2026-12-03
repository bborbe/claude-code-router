// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/tool_name_cache_perf_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func perfCodexClaudeRequest(tools []string) []byte {
	var toolJSON []string
	for _, name := range tools {
		toolJSON = append(
			toolJSON,
			fmt.Sprintf(
				`{"name":%q,"description":"d","input_schema":{"type":"object","properties":{"path":{"type":"string"}}}}`,
				name,
			),
		)
	}
	history := strings.Repeat("context ", 81920)
	return []byte(
		fmt.Sprintf(
			`{"model":"claude-sonnet-5","messages":[{"role":"user","content":%q}],"tools":[%s]}`,
			history,
			strings.Join(toolJSON, ","),
		),
	)
}

func perfCodexEvents(names []string) [][]byte {
	events := [][]byte{
		[]byte(`data: {"type":"response.created","response":{"id":"resp-1","model":"gpt-5"}}`),
	}
	for i, name := range names {
		events = append(
			events,
			[]byte(
				fmt.Sprintf(
					`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_%d","name":%q,"status":"in_progress"},"output_index":%d}`,
					i,
					name,
					i+1,
				),
			),
			[]byte(
				fmt.Sprintf(
					`data: {"type":"response.function_call_arguments.delta","item_id":"fc_%d","call_id":"call_%d","delta":"{\"path\":\"/tmp/x\"}","output_index":%d}`,
					i,
					i,
					i+1,
				),
			),
			[]byte(
				fmt.Sprintf(
					`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_%d","name":%q,"arguments":"{\"path\":\"/tmp/x\"}"},"output_index":%d}`,
					i,
					name,
					i+1,
				),
			),
		)
	}
	events = append(
		events,
		[]byte(
			`data: {"type":"response.completed","response":{"id":"resp-1","model":"gpt-5","status":"completed","usage":{"input_tokens":10,"output_tokens":5}}}`,
		),
	)
	return events
}

func runPerfCodexStream(request []byte, upstreamNames []string) []byte {
	var param any
	var out []byte
	for _, event := range perfCodexEvents(upstreamNames) {
		out = append(
			out,
			bytes.Join(
				ConvertCodexResponseToClaude(context.Background(), "", request, nil, event, &param),
				nil,
			)...)
	}
	return out
}

// The per-stream cached resolver must return exactly what the uncached
// resolveCodexClaudeToolUseName returns for every request/name combination.
var _ = Describe("Codex Claude tool name cache", func() {
	longA := "mcp__very_long_server_name_for_testing__" + strings.Repeat("a", 40)
	longB := "mcp__very_long_server_name_for_testing__" + strings.Repeat("a", 39) + "b"
	shortOf := buildShortNameMap([]string{longA, longB, "Read"})

	DescribeTable("equivalence with uncached resolver",
		func(request []byte, upstream []string) {
			// The full stream through one param must be deterministic and exercise
			// the cache across multiple tool calls.
			first := runPerfCodexStream(request, upstream)
			second := runPerfCodexStream(request, upstream)
			Expect(bytes.Equal(first, second)).To(BeTrue(), "nondeterministic output")
			params := &ConvertCodexResponseToClaudeParams{}
			for _, name := range upstream {
				got := params.resolveToolUseName(request, name)
				want := resolveCodexClaudeToolUseName(request, name)
				Expect(got).To(Equal(want), "resolve(%q)", name)
			}
			Expect(params.ToolNamesResolved).To(BeTrue(), "cache not marked resolved")
		},
		Entry("nil-request", nil, []string{"Read", "unknown"}),
		Entry("malformed", []byte("{"), []string{"Read"}),
		Entry("no-tools", []byte(`{"messages":[]}`), []string{"Read"}),
		Entry("empty-tools", perfCodexClaudeRequest(nil), []string{"Read"}),
		Entry("short-names",
			perfCodexClaudeRequest([]string{"Read", "Write"}),
			[]string{"Read", "Write", "read"}),
		Entry("long-names",
			perfCodexClaudeRequest([]string{longA, longB, "Read"}),
			[]string{shortOf[longA], shortOf[longB], shortOf["Read"], longA}),
		Entry("duplicate-declared",
			perfCodexClaudeRequest([]string{"Read", "Read"}), []string{"Read"}),
		Entry("web-search",
			perfCodexClaudeRequest([]string{"web_search"}), []string{"web_search"}),
	)
})
