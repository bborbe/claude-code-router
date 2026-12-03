// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_commentary_phase_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"context"
	"fmt"
	"strings"

	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// GPT-5.x models answer with two message output items: a "commentary" preamble
// and the "final_answer". Only the final answer is a Claude text block; the
// preamble travels as thinking so a text consumer (or a TTS client) gets the
// answer once. The commentary thinking block carries the internal commentary
// marker as its signature so the request translator can restore it on replay.

type codexClaudeBlocks struct {
	text, thinking []string
	signatures     []string
}

func collectCodexClaudeBlocks(chunks [][]byte) codexClaudeBlocks {
	ctx := context.Background()
	var param any
	var outputs [][]byte
	for _, chunk := range chunks {
		outputs = append(
			outputs,
			ConvertCodexResponseToClaude(ctx, "", []byte(`{"messages":[]}`), nil, chunk, &param)...)
	}
	var blocks codexClaudeBlocks
	var cur strings.Builder
	curType := ""
	for _, out := range outputs {
		for _, line := range strings.Split(string(out), "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := ojson.Parse(strings.TrimPrefix(line, "data: "))
			switch data.Get("type").String() {
			case "content_block_start":
				curType = data.Get("content_block.type").String()
				cur.Reset()
			case "content_block_delta":
				switch data.Get("delta.type").String() {
				case "text_delta":
					cur.WriteString(data.Get("delta.text").String())
				case "thinking_delta":
					cur.WriteString(data.Get("delta.thinking").String())
				case "signature_delta":
					blocks.signatures = append(
						blocks.signatures,
						data.Get("delta.signature").String(),
					)
				}
			case "content_block_stop":
				switch curType {
				case "text":
					blocks.text = append(blocks.text, cur.String())
				case "thinking":
					blocks.thinking = append(blocks.thinking, cur.String())
				}
				curType = ""
			}
		}
	}
	return blocks
}

var _ = Describe("codex response commentary phase", func() {
	It("stream commentary phase is thinking", func() {
		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"commentary"}}`,
			),
			[]byte(`data: {"type":"response.content_part.added","part":{"type":"output_text"}}`),
			[]byte(`data: {"type":"response.output_text.delta","delta":"Checking the "}`),
			[]byte(`data: {"type":"response.output_text.delta","delta":"gate first."}`),
			[]byte(
				`data: {"type":"response.content_part.done","part":{"type":"output_text","text":"Checking the gate first."}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Checking the gate first."}]}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"final_answer"}}`,
			),
			[]byte(`data: {"type":"response.content_part.added","part":{"type":"output_text"}}`),
			[]byte(`data: {"type":"response.output_text.delta","delta":"The merge was refused."}`),
			[]byte(
				`data: {"type":"response.content_part.done","part":{"type":"output_text","text":"The merge was refused."}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"The merge was refused."}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}
		got := collectCodexClaudeBlocks(chunks)
		Expect(got.thinking).To(Equal([]string{"Checking the gate first."}))
		Expect(got.text).To(Equal([]string{"The merge was refused."}))
		Expect(got.signatures).To(Equal([]string{codexCommentarySignatureMarker}),
			"a commentary block carries only the internal marker signature")
	})

	It("stream commentary done fallback is thinking", func() {
		// No deltas at all: both items arrive whole on output_item.done.
		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"On it."}]}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"Done: two PRs merged."}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}
		got := collectCodexClaudeBlocks(chunks)
		Expect(got.thinking).To(Equal([]string{"On it."}))
		Expect(got.text).To(Equal([]string{"Done: two PRs merged."}))
	})

	// First message streams deltas; second arrives whole on output_item.done
	Context("stream second message done fallback after streamed first message", func() {
		for _, includeSecondAdded := range []bool{true, false} {
			includeSecondAdded := includeSecondAdded
			It(fmt.Sprintf("includeSecondAdded=%v", includeSecondAdded), func() {
				chunks := [][]byte{
					[]byte(
						`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`,
					),
					[]byte(
						`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"commentary"}}`,
					),
					[]byte(`data: {"type":"response.output_text.delta","delta":"Checking."}`),
					[]byte(
						`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Checking."}]}}`,
					),
				}
				if includeSecondAdded {
					chunks = append(
						chunks,
						[]byte(
							`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"final_answer"}}`,
						),
					)
				}
				chunks = append(
					chunks,
					[]byte(
						`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"All checks passed."}]}}`,
					),
					[]byte(
						`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
					),
				)
				got := collectCodexClaudeBlocks(chunks)
				Expect(got.thinking).To(Equal([]string{"Checking."}),
					"includeSecondAdded=%v: commentary should be one thinking block", includeSecondAdded)
				Expect(got.text).To(Equal([]string{"All checks passed."}),
					"includeSecondAdded=%v: final_answer done fallback should be emitted after streamed commentary", includeSecondAdded)
			})
		}
	})
	It("stream commentary does not take reasoning signature", func() {
		// reasoning item (with encrypted_content) -> commentary message -> final_answer:
		// the reasoning signature belongs to the reasoning block; the commentary block
		// carries only the internal commentary marker.
		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"reasoning","encrypted_content":"pre"}}`,
			),
			[]byte(`data: {"type":"response.reasoning_summary_part.added"}`),
			[]byte(`data: {"type":"response.reasoning_summary_text.delta","delta":"Let me think"}`),
			[]byte(`data: {"type":"response.reasoning_summary_part.done"}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"reasoning","encrypted_content":"enc_sig"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"commentary"}}`,
			),
			[]byte(`data: {"type":"response.output_text.delta","delta":"Looking."}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Looking."}]}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"final_answer"}}`,
			),
			[]byte(`data: {"type":"response.output_text.delta","delta":"All green."}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"All green."}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}
		got := collectCodexClaudeBlocks(chunks)
		Expect(got.thinking).To(Equal([]string{"Let me think", "Looking."}),
			"expected reasoning + commentary thinking blocks")
		Expect(got.signatures).To(Equal([]string{"enc_sig", codexCommentarySignatureMarker}),
			"expected the reasoning signature plus the commentary marker")
		Expect(got.text).To(Equal([]string{"All green."}))

		// Also verify when a reasoning item's output_item.added parked encrypted_content
		// before any summary delta opened a block, a commentary block does not consume it.
		parkedChunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"reasoning","encrypted_content":"parked_sig"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"commentary"}}`,
			),
			[]byte(`data: {"type":"response.output_text.delta","delta":"Checking."}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Checking."}]}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"reasoning","summary":[{"type":"summary_text","text":"Thought."}],"encrypted_content":""}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}
		parkedGot := collectCodexClaudeBlocks(parkedChunks)
		Expect(parkedGot.thinking).To(Equal([]string{"Checking.", "Thought."}),
			"expected commentary + reasoning thinking blocks")
		Expect(
			parkedGot.signatures,
		).To(Equal([]string{codexCommentarySignatureMarker, "parked_sig"}),
			"expected the commentary marker plus parked_sig for the reasoning block")
	})

	It("stream unclosed reasoning closes before commentary starts", func() {
		// If a reasoning item never emitted output_item.done before a commentary message
		// starts, its thinking block must still close (with its fallback signature)
		// before the commentary thinking block opens.
		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"reasoning","encrypted_content":"enc_fallback"}}`,
			),
			[]byte(`data: {"type":"response.reasoning_summary_part.added"}`),
			[]byte(
				`data: {"type":"response.reasoning_summary_text.delta","delta":"Reasoning step"}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"commentary"}}`,
			),
			[]byte(`data: {"type":"response.content_part.added","part":{"type":"output_text"}}`),
			[]byte(`data: {"type":"response.output_text.delta","delta":"Commentary step"}`),
			[]byte(
				`data: {"type":"response.content_part.done","part":{"type":"output_text","text":"Commentary step"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Commentary step"}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}
		got := collectCodexClaudeBlocks(chunks)
		Expect(got.thinking).To(Equal([]string{"Reasoning step", "Commentary step"}),
			"expected separate reasoning and commentary thinking blocks")
		Expect(got.signatures).To(Equal([]string{"enc_fallback", codexCommentarySignatureMarker}),
			"expected fallback signature on reasoning block plus the commentary marker")
	})

	It("stream final answer only unchanged", func() {
		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"final_answer"}}`,
			),
			[]byte(`data: {"type":"response.output_text.delta","delta":"Hi."}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"Hi."}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}
		got := collectCodexClaudeBlocks(chunks)
		Expect(got.thinking).To(BeEmpty())
		Expect(got.text).To(Equal([]string{"Hi."}))
	})

	It("non-stream commentary phase is thinking", func() {
		raw := []byte(
			`{"type":"response.completed","response":{"id":"resp_1","object":"response","status":"completed","model":"gpt-5","output":[
		{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Checking the gate first."}]},
		{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"The merge was refused."}]}
	],"usage":{"input_tokens":1,"output_tokens":1}}}`,
		)
		var param any
		out := ConvertCodexResponseToClaudeNonStream(
			context.Background(),
			"",
			[]byte(`{"messages":[]}`),
			nil,
			raw,
			&param,
		)
		content := ojson.GetBytesNoCopy(out, "content").Array()
		Expect(content).To(HaveLen(2), "expected 2 content blocks, got %s", out)
		Expect(
			content[0].Get("type").String(),
		).To(Equal("thinking"), "commentary should be a thinking block, got %s", content[0].Raw)
		Expect(
			content[0].Get("thinking").String(),
		).To(Equal("Checking the gate first."), "commentary should be a thinking block, got %s", content[0].Raw)
		Expect(content[0].Get("signature").String()).To(Equal(codexCommentarySignatureMarker),
			"commentary thinking block should carry the internal marker signature, got %s", content[0].Raw)
		Expect(
			content[1].Get("type").String(),
		).To(Equal("text"), "final_answer should be a text block, got %s", content[1].Raw)
		Expect(
			content[1].Get("text").String(),
		).To(Equal("The merge was refused."), "final_answer should be a text block, got %s", content[1].Raw)
	})

})
