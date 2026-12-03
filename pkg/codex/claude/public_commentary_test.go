// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/public_commentary_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"context"

	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	translatorcommon "github.com/bborbe/claude-code-router/pkg/codex/internal/common"
)

var _ = Describe("visible public commentary", func() {
	It("public commentary preserves reasoning and final answer", func() {
		GinkgoT().Setenv("CPA_VISIBLE_CODEX_COMMENTARY", "1")
		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"r","model":"gpt-6.1-sol"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"reasoning","encrypted_content":"secret-signature"}}`,
			),
			[]byte(`data: {"type":"response.reasoning_summary_part.added"}`),
			[]byte(
				`data: {"type":"response.reasoning_summary_text.delta","delta":"Private reasoning summary"}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"reasoning","encrypted_content":"secret-signature"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"commentary"}}`,
			),
			[]byte(`data: {"type":"response.output_text.delta","delta":"Two agents are working."}`),
			[]byte(`data: {"type":"response.content_part.done","part":{"type":"output_text"}}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"final_answer"}}`,
			),
			[]byte(`data: {"type":"response.output_text.delta","delta":"Done."}`),
			[]byte(`data: {"type":"response.content_part.done","part":{"type":"output_text"}}`),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}
		got := collectCodexClaudeBlocks(chunks)
		Expect(got.text).To(Equal([]string{"Two agents are working.", "Done."}),
			"public commentary and final answer must be visible once")
		Expect(
			got.thinking,
		).To(HaveLen(2), "reasoning and replay marker must be preserved: %#v", got)
		Expect(got.thinking[0]).To(Equal("Private reasoning summary"),
			"reasoning and replay marker must be preserved: %#v", got)
		Expect(
			got.signatures,
		).To(HaveLen(2), "reasoning and replay marker must be preserved: %#v", got)
		Expect(got.signatures[1]).To(Equal(codexCommentarySignatureMarker),
			"reasoning and replay marker must be preserved: %#v", got)
	})

	It("done-only commentary is mirrored", func() {
		GinkgoT().Setenv("CPA_VISIBLE_CODEX_COMMENTARY", "1")
		got := collectCodexClaudeBlocks([][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"r","model":"gpt-6.1-sol"}}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Progress"}]}}`,
			),
			[]byte(`data: {"type":"response.completed","response":{"usage":{}}}`),
		})
		Expect(got.text).To(Equal([]string{"Progress"}), "unexpected blocks: %#v", got)
		Expect(got.thinking).To(HaveLen(1), "unexpected blocks: %#v", got)
	})

	It("non-stream context", func() {
		GinkgoT().Setenv("CPA_VISIBLE_CODEX_COMMENTARY", "")
		ctx := translatorcommon.WithVisibleCodexCommentary(context.Background(), true)
		raw := []byte(
			`{"type":"response.completed","response":{"id":"r","model":"gpt-6.1-sol","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"Reasoning summary"}],"encrypted_content":"sig"},{"type":"message","phase":"commentary","content":[{"type":"output_text","text":"Public progress"}]},{"type":"message","phase":"final_answer","content":[{"type":"output_text","text":"Final answer"}]}],"usage":{"input_tokens":5,"output_tokens":7}}}`,
		)
		var param any
		out := ConvertCodexResponseToClaudeNonStream(
			ctx,
			"",
			[]byte(`{"messages":[]}`),
			nil,
			raw,
			&param,
		)
		content := ojson.GetBytesNoCopy(out, "content").Array()
		Expect(
			content,
		).To(HaveLen(4), "non-stream progress/reasoning/final blocks changed: %s", out)
		Expect(content[0].Get("type").String()).To(Equal("thinking"),
			"non-stream progress/reasoning/final blocks changed: %s", out)
		Expect(content[1].Get("signature").String()).To(Equal(codexCommentarySignatureMarker),
			"non-stream progress/reasoning/final blocks changed: %s", out)
		Expect(content[2].Get("text").String()).To(Equal("Public progress"),
			"non-stream progress/reasoning/final blocks changed: %s", out)
		Expect(content[3].Get("text").String()).To(Equal("Final answer"),
			"non-stream progress/reasoning/final blocks changed: %s", out)
		Expect(ojson.GetBytesNoCopy(out, "usage.output_tokens").Int()).To(Equal(int64(7)),
			"mirroring must not inflate model token accounting: %s", out)
	})

	It("replay default preserves repeated final", func() {
		GinkgoT().Setenv("CPA_VISIBLE_CODEX_COMMENTARY", "")
		input := []byte(
			`{"model":"m","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"same","signature":"cpa:commentary:v1"},{"type":"text","text":"same"}]}]}`,
		)
		out, err := ConvertClaudeRequestToCodex("gpt-6.1-sol", input, false)
		Expect(err).NotTo(HaveOccurred())
		Expect(ojson.GetBytesNoCopy(out, "input").Array()).To(HaveLen(2),
			"default mode changed existing replay semantics: %s", out)
	})

	It("replay context preserves adjacent final text", func() {
		GinkgoT().Setenv("CPA_VISIBLE_CODEX_COMMENTARY", "")
		ctx := translatorcommon.WithVisibleCodexCommentary(context.Background(), true)
		input := []byte(
			`{"model":"m","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"Progress","signature":"cpa:commentary:v1"},{"type":"text","text":"Progress"},{"type":"text","text":"Actual final answer"}]},{"role":"user","content":"What are the agents doing?"}]}`,
		)
		result := translateRequestEnvelope(ctx, formatClaude, formatCodex,
			requestEnvelope{Format: formatClaude, Model: "gpt-6.1-sol", Body: input})
		Expect(result.Err).NotTo(HaveOccurred())
		items := ojson.GetBytesNoCopy(result.Body, "input").Array()
		Expect(
			items,
		).To(HaveLen(3), "mirror removal lost final text or user steering: %s", result.Body)
		Expect(items[0].Get("phase").String()).To(Equal("commentary"),
			"mirror removal lost final text or user steering: %s", result.Body)
		Expect(items[1].Get("content.0.text").String()).To(Equal("Actual final answer"),
			"mirror removal lost final text or user steering: %s", result.Body)
		Expect(items[2].Get("content.0.text").String()).To(Equal("What are the agents doing?"),
			"mirror removal lost final text or user steering: %s", result.Body)
	})

	It("replay across assistant message boundary", func() {
		GinkgoT().Setenv("CPA_VISIBLE_CODEX_COMMENTARY", "1")
		input := []byte(
			`{"model":"m","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"Progress","signature":"cpa:commentary:v1"}]},{"role":"assistant","content":[{"type":"text","text":"Progress"},{"type":"text","text":"Final"}]}]}`,
		)
		out, err := ConvertClaudeRequestToCodex("gpt-6.1-sol", input, false)
		Expect(err).NotTo(HaveOccurred())
		Expect(ojson.GetBytesNoCopy(out, "input").Array()).To(HaveLen(2),
			"split native history replay did not preserve exactly one progress: %s", out)
		Expect(ojson.GetBytesNoCopy(out, "input.1.content.0.text").String()).To(Equal("Final"),
			"split native history replay did not preserve exactly one progress: %s", out)
	})

	It("replay keeps phase without duplicate", func() {
		GinkgoT().Setenv("CPA_VISIBLE_CODEX_COMMENTARY", "1")
		input := []byte(
			`{"model":"gpt-6.1-sol","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"Two agents are working.","signature":"cpa:commentary:v1"},{"type":"text","text":"Two agents are working."},{"type":"tool_use","id":"call_1","name":"Bash","input":{"command":"pwd"}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"/tmp"},{"type":"text","text":"User asks: what are the agents doing?"}]}]}`,
		)
		body, err := ConvertClaudeRequestToCodexWithCompat("gpt-6.1-sol", input, false)
		Expect(err).NotTo(HaveOccurred())
		items := ojson.GetBytesNoCopy(body, "input").Array()
		Expect(items).To(HaveLen(4), "replay lost phase, tool call, or user steering: %s", body)
		Expect(items[0].Get("phase").String()).To(Equal("commentary"),
			"replay lost phase, tool call, or user steering: %s", body)
		Expect(items[1].Get("type").String()).To(Equal("function_call"),
			"replay lost phase, tool call, or user steering: %s", body)
		Expect(
			items[3].Get("content.0.text").String(),
		).To(Equal("User asks: what are the agents doing?"),
			"replay lost phase, tool call, or user steering: %s", body)
	})
})
