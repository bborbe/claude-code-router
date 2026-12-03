// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_response_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/codex/internal/util"
)

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream thinking includes signature", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"messages":[]}`)
		var param any

		chunks := [][]byte{
			[]byte(
				"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_123\",\"model\":\"gpt-5\"}}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Let me think\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_123\"}}",
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		startFound := false
		signatureDeltaFound := false
		stopFound := false

		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				switch data.Get("type").String() {
				case "content_block_start":
					if data.Get("content_block.type").String() == "thinking" {
						startFound = true
						Expect(data.Get("content_block.signature").Exists()).To(
							BeFalse(),
							"thinking start block should NOT have signature field when signature is unknown: %s",
							line,
						)
					}
				case "content_block_delta":
					if data.Get("delta.type").String() == "signature_delta" {
						signatureDeltaFound = true
						got := data.Get("delta.signature").String()
						Expect(got).To(Equal("enc_sig_123"), "unexpected signature delta: %q", got)
					}
				case "content_block_stop":
					stopFound = true
				}
			}
		}

		Expect(startFound).To(BeTrue(), "expected thinking content_block_start event")
		Expect(
			signatureDeltaFound,
		).To(BeTrue(), "expected signature_delta event for thinking block")
		Expect(stopFound).To(BeTrue(), "expected content_block_stop event for thinking block")
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream cyber policy error", func() {
		ctx := context.Background()
		var param any

		outputs := ConvertCodexResponseToClaude(
			ctx,
			"",
			[]byte(`{"messages":[]}`),
			nil,
			[]byte(
				`data: {"type":"error","error":{"type":"invalid_request","code":"cyber_policy","message":"This content was flagged for possible cybersecurity risk.","param":null},"sequence_number":3}`,
			),
			&param,
		)
		Expect(len(outputs)).To(
			BeEquivalentTo(1),
			"expected one error chunk, got %d: %q",
			len(outputs),
			outputs,
		)
		out := string(outputs[0])
		Expect(strings.Contains(out, "event: error\n")).To(
			BeTrue(),
			"expected Claude SSE error event, got: %q",
			out,
		)

		payload, ok := firstClaudeStreamPayloadForEvent(out, "error")
		Expect(ok).To(BeTrue(), "missing error event payload: %q", out)
		got := payload.Get("type").String()
		Expect(got).To(Equal("error"), "type = %q, want error. Payload: %s", got, payload.Raw)
		got = payload.Get("error.type").String()
		Expect(got).To(
			Equal("invalid_request_error"),
			"error.type = %q, want invalid_request_error. Payload: %s",
			got,
			payload.Raw,
		)
		got = payload.Get("error.message").String()
		Expect(got).To(
			Equal("This content was flagged for possible cybersecurity risk."),
			"error.message = %q. Payload: %s",
			got,
			payload.Raw,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream bio policy error", func() {
		ctx := context.Background()
		var param any

		outputs := ConvertCodexResponseToClaude(
			ctx,
			"",
			[]byte(`{"messages":[]}`),
			nil,
			[]byte(
				`data: {"type":"error","error":{"code":"bio_policy","message":"This content was flagged for possible biological risk.","param":null,"type":"invalid_request"},"sequence_number":7}`,
			),
			&param,
		)
		Expect(len(outputs)).To(
			BeEquivalentTo(1),
			"expected one error chunk, got %d: %q",
			len(outputs),
			outputs,
		)
		out := string(outputs[0])
		Expect(strings.Contains(out, "event: error\n")).To(
			BeTrue(),
			"expected Claude SSE error event, got: %q",
			out,
		)

		payload, ok := firstClaudeStreamPayloadForEvent(out, "error")
		Expect(ok).To(BeTrue(), "missing error event payload: %q", out)
		got := payload.Get("type").String()
		Expect(got).To(Equal("error"), "type = %q, want error. Payload: %s", got, payload.Raw)
		got = payload.Get("error.type").String()
		Expect(got).To(
			Equal("invalid_request_error"),
			"error.type = %q, want invalid_request_error. Payload: %s",
			got,
			payload.Raw,
		)
		got = payload.Get("error.message").String()
		Expect(got).To(
			Equal("This content was flagged for possible biological risk."),
			"error.message = %q. Payload: %s",
			got,
			payload.Raw,
		)

		for _, code := range []string{"content_policy_violation", "image_content_policy_violation"} {
			var subParam any
			subOut := ConvertCodexResponseToClaude(
				ctx,
				"",
				[]byte(`{"messages":[]}`),
				nil,
				[]byte(`data: {"type":"error","error":{"code":"`+code+`","message":""}}`),
				&subParam,
			)
			Expect(
				len(subOut),
			).To(BeEquivalentTo(1), "code %s: expected 1 chunk, got %d", code, len(subOut))
			subPayload, subOK := firstClaudeStreamPayloadForEvent(string(subOut[0]), "error")
			Expect(subOK).To(BeTrue(), "code %s: unexpected payload %s", code, subPayload.Raw)
			Expect(subPayload.Get("error.type").String()).To(
				Equal("invalid_request_error"),
				"code %s: unexpected payload %s",
				code,
				subPayload.Raw,
			)
			Expect(subPayload.Get("error.message").String()).To(
				Equal(code),
				"code %s: unexpected payload %s",
				code,
				subPayload.Raw,
			)
		}
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream error type fallback message", func() {
		ctx := context.Background()
		var param any

		outputs := ConvertCodexResponseToClaude(
			ctx,
			"",
			[]byte(`{"messages":[]}`),
			nil,
			[]byte(`data: {"type":"error","error":{},"error_type":"overloaded_error"}`),
			&param,
		)
		Expect(len(outputs)).To(
			BeEquivalentTo(1),
			"expected one error chunk, got %d: %q",
			len(outputs),
			outputs,
		)

		payload, ok := firstClaudeStreamPayloadForEvent(string(outputs[0]), "error")
		Expect(ok).To(BeTrue(), "missing error event payload: %q", outputs[0])
		got := payload.Get("error.type").String()
		Expect(got).To(
			Equal("overloaded_error"),
			"error.type = %q, want overloaded_error. Payload: %s",
			got,
			payload.Raw,
		)
		got = payload.Get("error.message").String()
		Expect(got).To(
			Equal("overloaded_error"),
			"error.message = %q, want overloaded_error. Payload: %s",
			got,
			payload.Raw,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream thinking without reasoning item still includes signature field", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"messages":[]}`)
		var param any

		chunks := [][]byte{
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Let me think\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte(
				"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}",
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		thinkingStartFound := false
		thinkingStopFound := false
		signatureDeltaFound := false

		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				if data.Get("type").String() == "content_block_start" &&
					data.Get("content_block.type").String() == "thinking" {
					thinkingStartFound = true
					Expect(data.Get("content_block.signature").Exists()).To(
						BeFalse(),
						"thinking start block should NOT have signature field without encrypted_content: %s",
						line,
					)
				}
				if data.Get("type").String() == "content_block_stop" &&
					data.Get("index").Int() == 0 {
					thinkingStopFound = true
				}
				if data.Get("type").String() == "content_block_delta" &&
					data.Get("delta.type").String() == "signature_delta" {
					signatureDeltaFound = true
				}
			}
		}

		Expect(thinkingStartFound).To(BeTrue(), "expected thinking content_block_start event")
		Expect(thinkingStopFound).To(BeTrue(), "expected thinking content_block_stop event")
		Expect(signatureDeltaFound).To(
			BeFalse(),
			"did not expect signature_delta without encrypted_content",
		)
	})
})

// codexThinkingStreamDigest collects the thinking-related events produced by a Codex
// stream so tests can assert block/signature counts and the reassembled thinking text.
type codexThinkingStreamDigest struct {
	Starts     int
	Stops      int
	Signatures []string
	Thinking   string
	Raw        string
}

func digestCodexThinkingStream(chunks [][]byte) codexThinkingStreamDigest {
	ctx := context.Background()
	originalRequest := []byte(`{"messages":[]}`)
	var param any

	var outputs [][]byte
	for _, chunk := range chunks {
		outputs = append(
			outputs,
			ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
	}

	var digest codexThinkingStreamDigest
	var thinking strings.Builder
	var raw strings.Builder
	for _, out := range outputs {
		raw.Write(out)
		for _, line := range strings.Split(string(out), "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := ojson.Parse(strings.TrimPrefix(line, "data: "))
			switch data.Get("type").String() {
			case "content_block_start":
				if data.Get("content_block.type").String() == "thinking" {
					digest.Starts++
				}
			case "content_block_delta":
				switch data.Get("delta.type").String() {
				case "thinking_delta":
					thinking.WriteString(data.Get("delta.thinking").String())
				case "signature_delta":
					digest.Signatures = append(
						digest.Signatures,
						data.Get("delta.signature").String(),
					)
				}
			case "content_block_stop":
				digest.Stops++
			}
		}
	}
	digest.Thinking = thinking.String()
	digest.Raw = raw.String()

	return digest
}

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream thinking keeps single block across summary parts", func() {
		digest := digestCodexThinkingStream([][]byte{
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"First part\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Second part\"}",
			),
		})

		Expect(digest.Starts).To(
			BeEquivalentTo(1),
			"expected a single thinking block start for one reasoning item, got %d",
			digest.Starts,
		)
		Expect(digest.Stops).To(
			BeEquivalentTo(0),
			"expected the thinking block to stay open until output_item.done, got %d stops",
			digest.Stops,
		)
		want := "First part\n\nSecond part"
		Expect(
			digest.Thinking,
		).To(Equal(want), "thinking text = %q, want %q", digest.Thinking, want)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream thinking emits single signature across multipart reasoning", func() {
		digest := digestCodexThinkingStream([][]byte{
			[]byte(
				"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_multipart\"}}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"First part\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Second part\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\"}}",
			),
		})

		Expect(digest.Starts).To(
			BeEquivalentTo(1),
			"expected exactly one thinking block, got %d starts and %d stops",
			digest.Starts,
			digest.Stops,
		)
		Expect(digest.Stops).To(
			BeEquivalentTo(1),
			"expected exactly one thinking block, got %d starts and %d stops",
			digest.Starts,
			digest.Stops,
		)
		Expect(len(digest.Signatures)).To(
			BeEquivalentTo(1),
			"expected one signature_delta for one reasoning item, got %d: %v",
			len(digest.Signatures),
			digest.Signatures,
		)
		// output_item.done omitted encrypted_content here, so the pre-content fallback is expected.
		Expect(digest.Signatures[0]).To(
			Equal("enc_sig_multipart"),
			"unexpected signature delta: %q",
			digest.Signatures[0],
		)
		want := "First part\n\nSecond part"
		Expect(
			digest.Thinking,
		).To(Equal(want), "thinking text = %q, want %q", digest.Thinking, want)
	})
})

// TestConvertCodexResponseToClaude_StreamThinkingNeverEmitsPreContentEncryptedContent guards the
// real-world shape earlier tests missed: output_item.added carries a fixed-size pre-content
// snapshot of encrypted_content that always differs from the final value on output_item.done.
// Emitting that snapshot makes the client replay bogus reasoning items for the rest of the session.
var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream thinking never emits pre content encrypted content", func() {
		digest := digestCodexThinkingStream([][]byte{
			[]byte(
				"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_pre_content_snapshot\"}}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Part A\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Part B\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Part C\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_final\"}}",
			),
		})

		Expect(digest.Starts).To(
			BeEquivalentTo(1),
			"expected one thinking block for one reasoning item with three summary parts, got %d starts and %d stops",
			digest.Starts,
			digest.Stops,
		)
		Expect(digest.Stops).To(
			BeEquivalentTo(1),
			"expected one thinking block for one reasoning item with three summary parts, got %d starts and %d stops",
			digest.Starts,
			digest.Stops,
		)
		Expect(len(digest.Signatures)).To(
			BeEquivalentTo(1),
			"expected exactly one signature_delta carrying the final encrypted_content, got %v",
			digest.Signatures,
		)
		Expect(digest.Signatures[0]).To(
			Equal("enc_sig_final"),
			"expected exactly one signature_delta carrying the final encrypted_content, got %v",
			digest.Signatures,
		)
		Expect(strings.Contains(digest.Raw, "enc_sig_pre_content_snapshot")).To(
			BeFalse(),
			"pre-content encrypted_content snapshot leaked into the Claude stream",
		)
		want := "Part A\n\nPart B\n\nPart C"
		Expect(
			digest.Thinking,
		).To(Equal(want), "thinking text = %q, want %q", digest.Thinking, want)
	})
})

// TestConvertCodexResponseToClaude_StreamThinkingEmitsOneBlockPerReasoningItem checks that two
// consecutive reasoning items stay separate blocks, each signed with its own final value.
var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream thinking emits one block per reasoning item", func() {
		digest := digestCodexThinkingStream([][]byte{
			[]byte(
				"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_pre_1\"}}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"First item\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_final_1\"}}",
			),
			[]byte(
				"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_pre_2\"}}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Second item\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_final_2\"}}",
			),
		})

		Expect(digest.Starts).To(
			BeEquivalentTo(2),
			"expected two thinking blocks for two reasoning items, got %d starts and %d stops",
			digest.Starts,
			digest.Stops,
		)
		Expect(digest.Stops).To(
			BeEquivalentTo(2),
			"expected two thinking blocks for two reasoning items, got %d starts and %d stops",
			digest.Starts,
			digest.Stops,
		)
		Expect(len(digest.Signatures)).To(
			BeEquivalentTo(2),
			"expected each block signed with its own final encrypted_content, got %v",
			digest.Signatures,
		)
		Expect(digest.Signatures[0]).To(
			Equal("enc_final_1"),
			"expected each block signed with its own final encrypted_content, got %v",
			digest.Signatures,
		)
		Expect(digest.Signatures[1]).To(
			Equal("enc_final_2"),
			"expected each block signed with its own final encrypted_content, got %v",
			digest.Signatures,
		)
		Expect(strings.Contains(digest.Raw, "enc_pre_1")).To(
			BeFalse(),
			"pre-content encrypted_content snapshot leaked into the Claude stream",
		)
		Expect(strings.Contains(digest.Raw, "enc_pre_2")).To(
			BeFalse(),
			"pre-content encrypted_content snapshot leaked into the Claude stream",
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream thinking uses early captured signature when done omits it", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"messages":[]}`)
		var param any

		chunks := [][]byte{
			[]byte(
				"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_early\"}}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Let me think\"}",
			),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\"}}",
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		signatureDeltaCount := 0
		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				if data.Get("type").String() == "content_block_delta" &&
					data.Get("delta.type").String() == "signature_delta" {
					signatureDeltaCount++
					got := data.Get("delta.signature").String()
					Expect(got).To(Equal("enc_sig_early"), "unexpected signature delta: %q", got)
				}
			}
		}

		Expect(signatureDeltaCount).To(
			BeEquivalentTo(1),
			"expected signature_delta from early-captured signature, got %d",
			signatureDeltaCount,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream thinking uses final done signature", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"messages":[]}`)
		var param any

		chunks := [][]byte{
			[]byte(
				"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_initial\"}}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.added\"}"),
			[]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Let me think\"}",
			),
			[]byte("data: {\"type\":\"response.reasoning_summary_part.done\"}"),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_final\"}}",
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		signatureDeltaCount := 0
		events := []string{}
		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				if data.Get("type").String() == "content_block_start" &&
					data.Get("content_block.type").String() == "thinking" {
					events = append(events, "thinking_start")
				}
				if data.Get("type").String() == "content_block_delta" &&
					data.Get("delta.type").String() == "thinking_delta" {
					events = append(events, "thinking_delta")
				}
				if data.Get("type").String() == "content_block_stop" &&
					data.Get("index").Int() == 0 {
					events = append(events, "thinking_stop")
				}
				if data.Get("type").String() != "content_block_delta" ||
					data.Get("delta.type").String() != "signature_delta" {
					continue
				}
				events = append(events, "signature_delta")
				signatureDeltaCount++
				got := data.Get("delta.signature").String()
				Expect(
					got,
				).To(Equal("enc_sig_final"), "signature delta = %q, want final done signature", got)
			}
		}

		Expect(signatureDeltaCount).To(
			BeEquivalentTo(1),
			"expected one signature_delta, got %d",
			signatureDeltaCount,
		)
		got, want := strings.Join(
			events,
			",",
		), "thinking_start,thinking_delta,signature_delta,thinking_stop"
		Expect(got).To(Equal(want), "thinking event order = %s, want %s", got, want)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream signature only reasoning emits thinking signature", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"messages":[]}`)
		var param any

		chunks := [][]byte{
			[]byte(
				"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_123\",\"model\":\"gpt-5\"}}",
			),
			[]byte(
				"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_initial\"}}",
			),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\",\"encrypted_content\":\"enc_sig_only\"}}",
			),
			[]byte("data: {\"type\":\"response.content_part.added\"}"),
			[]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}"),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		thinkingStartFound := false
		thinkingDeltaFound := false
		signatureDeltaFound := false
		thinkingStopFound := false
		textStartIndex := int64(-1)
		events := []string{}

		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				switch data.Get("type").String() {
				case "content_block_start":
					if data.Get("content_block.type").String() == "thinking" {
						events = append(events, "thinking_start")
						thinkingStartFound = true
						got := data.Get("index").Int()
						Expect(got).To(BeEquivalentTo(0), "thinking block index = %d, want 0", got)
					}
					if data.Get("content_block.type").String() == "text" {
						events = append(events, "text_start")
						textStartIndex = data.Get("index").Int()
					}
				case "content_block_delta":
					switch data.Get("delta.type").String() {
					case "thinking_delta":
						thinkingDeltaFound = true
					case "signature_delta":
						events = append(events, "signature_delta")
						signatureDeltaFound = true
						got := data.Get("index").Int()
						Expect(got).To(BeEquivalentTo(0), "signature delta index = %d, want 0", got)
						signature := data.Get("delta.signature").String()
						Expect(
							signature,
						).To(Equal("enc_sig_only"), "unexpected signature delta: %q", signature)
					}
				case "content_block_stop":
					if data.Get("index").Int() == 0 {
						events = append(events, "thinking_stop")
						thinkingStopFound = true
					}
				}
			}
		}

		Expect(thinkingStartFound).To(
			BeTrue(),
			"expected signature-only reasoning to start a thinking block",
		)
		Expect(thinkingDeltaFound).To(
			BeFalse(),
			"did not expect thinking_delta when upstream omitted summary text",
		)
		Expect(signatureDeltaFound).To(
			BeTrue(),
			"expected signature_delta from encrypted_content-only reasoning",
		)
		Expect(thinkingStopFound).To(BeTrue(), "expected signature-only thinking block to stop")
		Expect(textStartIndex).To(
			BeEquivalentTo(1),
			"text block index = %d, want 1 after signature-only thinking block",
			textStartIndex,
		)
		got, want := strings.Join(
			events,
			",",
		), "thinking_start,signature_delta,thinking_stop,text_start"
		Expect(got).To(Equal(want), "signature-only event order = %s, want %s", got, want)
	})
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream", func() {
	It("thinking includes signature", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"messages":[]}`)
		response := []byte(`{
		"type":"response.completed",
		"response":{
			"id":"resp_123",
			"model":"gpt-5",
			"usage":{"input_tokens":10,"output_tokens":20},
			"output":[
				{
					"type":"reasoning",
					"encrypted_content":"enc_sig_nonstream",
					"summary":[{"type":"summary_text","text":"internal reasoning"}]
				},
				{
					"type":"message",
					"content":[{"type":"output_text","text":"final answer"}]
				}
			]
		}
	}`)

		out := ConvertCodexResponseToClaudeNonStream(ctx, "", originalRequest, nil, response, nil)
		parsed := util.ParseGJSONBytesNoCopy(out)

		thinking := parsed.Get("content.0")
		Expect(thinking.Get("type").String()).To(
			Equal("thinking"),
			"expected first content block to be thinking, got %s",
			thinking.Raw,
		)
		got := thinking.Get("signature").String()
		Expect(
			got,
		).To(Equal("enc_sig_nonstream"), "expected signature to be preserved, got %q", got)
		got = thinking.Get("thinking").String()
		Expect(got).To(Equal("internal reasoning"), "unexpected thinking text: %q", got)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream text before tool calls does not emit ghost stop", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"tools":[{"name":"Read","description":"read"}]}`)
		var param any

		chunks := [][]byte{
			[]byte(
				`data: {"type":"response.created","response":{"id":"resp_1","model":"grok-composer-2.5-fast"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","status":"in_progress"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.content_part.added","part":{"type":"output_text"},"content_index":0,"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.output_text.delta","delta":"查看项目的 README 和核心入口，以便准确说明项目用途。\n","output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_a","name":"Read","status":"in_progress"},"output_index":2}`,
			),
			[]byte(
				`data: {"type":"response.function_call_arguments.delta","delta":"{\"path\":\"/tmp/README.md\"}","output_index":2}`,
			),
			[]byte(
				`data: {"type":"response.function_call_arguments.done","arguments":"{\"path\":\"/tmp/README.md\"}","output_index":2}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_a","name":"Read","arguments":"{\"path\":\"/tmp/README.md\"}"},"output_index":2}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_b","name":"Read","status":"in_progress"},"output_index":3}`,
			),
			[]byte(
				`data: {"type":"response.function_call_arguments.delta","delta":"{\"path\":\"/tmp/main.go\"}","output_index":3}`,
			),
			[]byte(
				`data: {"type":"response.content_part.done","part":{"type":"output_text"},"content_index":0,"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","status":"completed"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.function_call_arguments.done","arguments":"{\"path\":\"/tmp/main.go\"}","output_index":3}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_b","name":"Read","arguments":"{\"path\":\"/tmp/main.go\"}"},"output_index":3}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		var startIndices []int64
		var stopIndices []int64
		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				switch data.Get("type").String() {
				case "content_block_start":
					startIndices = append(startIndices, data.Get("index").Int())
				case "content_block_stop":
					stopIndices = append(stopIndices, data.Get("index").Int())
				}
			}
		}

		Expect(len(startIndices)).To(
			BeEquivalentTo(3),
			"expected 3 content_block_start events (text + 2 tools), got %v",
			startIndices,
		)
		Expect(len(stopIndices)).To(
			BeEquivalentTo(3),
			"expected 3 content_block_stop events, got %v",
			stopIndices,
		)
		Expect(startIndices[0]).To(BeEquivalentTo(0), "unexpected start indices: %v", startIndices)
		Expect(startIndices[1]).To(BeEquivalentTo(1), "unexpected start indices: %v", startIndices)
		Expect(startIndices[2]).To(BeEquivalentTo(2), "unexpected start indices: %v", startIndices)
		Expect(stopIndices[0]).To(BeEquivalentTo(0), "unexpected stop indices: %v", stopIndices)
		Expect(stopIndices[1]).To(BeEquivalentTo(1), "unexpected stop indices: %v", stopIndices)
		Expect(stopIndices[2]).To(BeEquivalentTo(2), "unexpected stop indices: %v", stopIndices)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream function call defers start until done name", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"tools":[{"name":"web_search","description":"search"}]}`)
		var param any

		_ = ConvertCodexResponseToClaude(
			ctx,
			"",
			originalRequest,
			nil,
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			&param,
		)
		addedOutputs := ConvertCodexResponseToClaude(
			ctx,
			"",
			originalRequest,
			nil,
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_1"},"output_index":1}`,
			),
			&param,
		)
		argumentsOutputs := ConvertCodexResponseToClaude(
			ctx,
			"",
			originalRequest,
			nil,
			[]byte(
				`data: {"type":"response.function_call_arguments.done","arguments":"{\"query\":\"example\"}","output_index":1}`,
			),
			&param,
		)
		doneOutputs := ConvertCodexResponseToClaude(
			ctx,
			"",
			originalRequest,
			nil,
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_1","name":"web_search","arguments":"{\"query\":\"example\"}"},"output_index":1}`,
			),
			&param,
		)

		Expect(bytes.Contains(bytes.Join(addedOutputs, nil), []byte(`"content_block_start"`))).To(
			BeFalse(),
			"function_call without name must not emit content_block_start: %q",
			addedOutputs,
		)
		Expect(bytes.Contains(bytes.Join(argumentsOutputs, nil), []byte(`"input_json_delta"`))).To(
			BeFalse(),
			"arguments must be buffered until the tool name is available: %q",
			argumentsOutputs,
		)

		var toolStartCount int
		var toolStopCount int
		var argumentDeltas []string
		for _, out := range doneOutputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				switch data.Get("type").String() {
				case "content_block_start":
					if data.Get("content_block.type").String() != "tool_use" {
						continue
					}
					toolStartCount++
					got := data.Get("content_block.name").String()
					Expect(
						got,
					).To(Equal("web_search"), "unexpected tool_use name %q in %s", got, data.Raw)
				case "content_block_delta":
					if data.Get("delta.type").String() == "input_json_delta" {
						argumentDeltas = append(
							argumentDeltas,
							data.Get("delta.partial_json").String(),
						)
					}
				case "content_block_stop":
					toolStopCount++
				}
			}
		}

		Expect(toolStartCount).To(
			BeEquivalentTo(1),
			"expected one deferred tool_use start, got %d in %q",
			toolStartCount,
			doneOutputs,
		)
		Expect(len(argumentDeltas)).To(
			BeEquivalentTo(1),
			"unexpected buffered argument deltas: %v",
			argumentDeltas,
		)
		Expect(argumentDeltas[0]).To(
			Equal(`{"query":"example"}`),
			"unexpected buffered argument deltas: %v",
			argumentDeltas,
		)
		Expect(toolStopCount).To(
			BeEquivalentTo(1),
			"expected one deferred tool_use stop, got %d in %q",
			toolStopCount,
			doneOutputs,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream unnamed function call done by call id keeps pending slots", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"tools":[{"name":"lookup","description":"lookup"}]}`)
		var param any

		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_first"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_second"},"output_index":2}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_first","name":"lookup","arguments":"{\"id\":1}"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_second","name":"lookup","arguments":"{\"id\":2}"}}`,
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		var toolIDs []string
		var startIndices []int64
		var stopIndices []int64
		var argumentDeltas []string
		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				switch data.Get("type").String() {
				case "content_block_start":
					if data.Get("content_block.type").String() == "tool_use" {
						toolIDs = append(toolIDs, data.Get("content_block.id").String())
						startIndices = append(startIndices, data.Get("index").Int())
					}
				case "content_block_delta":
					if data.Get("delta.type").String() == "input_json_delta" {
						argumentDeltas = append(
							argumentDeltas,
							data.Get("delta.partial_json").String(),
						)
					}
				case "content_block_stop":
					stopIndices = append(stopIndices, data.Get("index").Int())
				}
			}
		}

		Expect(
			len(toolIDs),
		).To(BeEquivalentTo(2), "unexpected tool IDs: %v; outputs=%q", toolIDs, outputs)
		Expect(
			toolIDs[0],
		).To(Equal("call_first"), "unexpected tool IDs: %v; outputs=%q", toolIDs, outputs)
		Expect(toolIDs[1]).To(
			Equal("call_second"),
			"unexpected tool IDs: %v; outputs=%q",
			toolIDs,
			outputs,
		)
		Expect(len(startIndices)).To(
			BeEquivalentTo(2),
			"unexpected start indices: %v; outputs=%q",
			startIndices,
			outputs,
		)
		Expect(startIndices[0]).To(
			BeEquivalentTo(0),
			"unexpected start indices: %v; outputs=%q",
			startIndices,
			outputs,
		)
		Expect(startIndices[1]).To(
			BeEquivalentTo(1),
			"unexpected start indices: %v; outputs=%q",
			startIndices,
			outputs,
		)
		Expect(len(stopIndices)).To(
			BeEquivalentTo(2),
			"unexpected stop indices: %v; outputs=%q",
			stopIndices,
			outputs,
		)
		Expect(stopIndices[0]).To(
			BeEquivalentTo(0),
			"unexpected stop indices: %v; outputs=%q",
			stopIndices,
			outputs,
		)
		Expect(stopIndices[1]).To(
			BeEquivalentTo(1),
			"unexpected stop indices: %v; outputs=%q",
			stopIndices,
			outputs,
		)
		Expect(len(argumentDeltas)).To(
			BeEquivalentTo(2),
			"unexpected argument deltas: %v; outputs=%q",
			argumentDeltas,
			outputs,
		)
		Expect(argumentDeltas[0]).To(
			Equal(`{"id":1}`),
			"unexpected argument deltas: %v; outputs=%q",
			argumentDeltas,
			outputs,
		)
		Expect(argumentDeltas[1]).To(
			Equal(`{"id":2}`),
			"unexpected argument deltas: %v; outputs=%q",
			argumentDeltas,
			outputs,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream deferred unnamed function call does not reserve block index", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"tools":[{"name":"lookup","description":"lookup"}]}`)
		var param any

		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_hidden"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]},"output_index":2}`,
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				if data.Get("type").String() == "content_block_start" &&
					data.Get("content_block.type").String() == "text" {
					got := data.Get("index").Int()
					Expect(
						got,
					).To(BeEquivalentTo(0), "text block index = %d, want 0; outputs=%q", got, outputs)
					return
				}
			}
		}

		Fail(fmt.Sprintf("missing text content_block_start; outputs=%q", outputs))
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream terminal output hydrates open function call arguments", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"tools":[{"name":"lookup","description":"lookup"}]}`)
		var param any

		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_1","name":"lookup"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"stop_reason":"stop","usage":{"input_tokens":1,"output_tokens":1},"output":[{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{\"query\":\"example\"}"}]}}`,
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		var finalArgumentPosition = -1
		var stopPosition = -1
		var messageDeltaPosition = -1
		position := 0
		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				position++
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				switch data.Get("type").String() {
				case "content_block_delta":
					if data.Get("delta.type").String() == "input_json_delta" &&
						data.Get("delta.partial_json").String() == `{"query":"example"}` {
						finalArgumentPosition = position
					}
				case "content_block_stop":
					if data.Get("index").Int() == 0 {
						stopPosition = position
					}
				case "message_delta":
					messageDeltaPosition = position
				}
			}
		}

		Expect(finalArgumentPosition).NotTo(
			BeEquivalentTo(-1),
			"missing terminal argument delta; outputs=%q",
			outputs,
		)
		Expect(stopPosition).NotTo(
			BeEquivalentTo(-1),
			"missing content_block_stop for open function call; outputs=%q",
			outputs,
		)
		Expect(messageDeltaPosition).NotTo(
			BeEquivalentTo(-1),
			"missing message_delta; outputs=%q",
			outputs,
		)
		Expect(finalArgumentPosition < stopPosition && stopPosition < messageDeltaPosition).To(
			BeTrue(),
			"unexpected event order: args=%d stop=%d message_delta=%d; outputs=%q",
			finalArgumentPosition,
			stopPosition,
			messageDeltaPosition,
			outputs,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream terminal output emits pending unnamed function call", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"tools":[{"name":"lookup","description":"lookup"}]}`)
		var param any

		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_1"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.function_call_arguments.done","arguments":"{\"query\":\"example\"}","output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"stop_reason":"stop","usage":{"input_tokens":1,"output_tokens":1},"output":[{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{\"query\":\"example\"}"}]}}`,
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}
		outputText := string(bytes.Join(outputs, nil))

		Expect(strings.Count(outputText, `"type":"tool_use"`)).To(
			BeEquivalentTo(1),
			"expected one terminal tool_use block, got output:\n%s",
			outputText,
		)
		Expect(strings.Contains(outputText, `"name":"lookup"`)).To(
			BeTrue(),
			"expected terminal tool name and arguments, got output:\n%s",
			outputText,
		)
		Expect(strings.Contains(outputText, `"partial_json":"{\"query\":\"example\"}"`)).To(
			BeTrue(),
			"expected terminal tool name and arguments, got output:\n%s",
			outputText,
		)
		gotReason, ok := findClaudeStreamStopReason(outputs)
		Expect(ok).To(BeTrue(), "missing message_delta; outputs=%q", outputs)
		Expect(gotReason).To(
			Equal("tool_use"),
			"stop_reason = %q, want tool_use. Outputs=%q",
			gotReason,
			outputs,
		)
		toolUsePosition := strings.Index(outputText, `"type":"tool_use"`)
		messageDeltaPosition := strings.Index(outputText, `"type":"message_delta"`)
		Expect(toolUsePosition).To(
			BeNumerically(">=", 0),
			"terminal tool_use must be emitted before message_delta:\n%s",
			outputText,
		)
		Expect(messageDeltaPosition).To(
			BeNumerically(">=", 0),
			"terminal tool_use must be emitted before message_delta:\n%s",
			outputText,
		)
		Expect(toolUsePosition).To(
			BeNumerically("<=", messageDeltaPosition),
			"terminal tool_use must be emitted before message_delta:\n%s",
			outputText,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream unresolved pending function call does not force tool use stop reason", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"tools":[{"name":"lookup","description":"lookup"}]}`)
		var param any

		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call_hidden"},"output_index":1}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"stop_reason":"stop","usage":{"input_tokens":1,"output_tokens":1},"output":[]}}`,
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}
		outputText := string(bytes.Join(outputs, nil))

		Expect(strings.Contains(outputText, `"type":"tool_use"`)).To(
			BeFalse(),
			"unresolved pending function_call must not emit tool_use:\n%s",
			outputText,
		)
		gotReason, ok := findClaudeStreamStopReason(outputs)
		Expect(ok).To(BeTrue(), "missing message_delta; outputs=%q", outputs)
		Expect(gotReason).To(
			Equal("end_turn"),
			"stop_reason = %q, want end_turn. Outputs=%q",
			gotReason,
			outputs,
		)
		params, ok := param.(*ConvertCodexResponseToClaudeParams)
		Expect(ok).To(BeTrue(), "pending function calls were not cleared: %#v", param)
		Expect(len(params.FunctionCalls)).To(
			BeEquivalentTo(0),
			"pending function calls were not cleared: %#v",
			param,
		)
		Expect(len(params.FunctionCallQueue)).To(
			BeEquivalentTo(0),
			"pending function calls were not cleared: %#v",
			param,
		)
		Expect(
			params.LastFunctionCall,
		).To(BeNil(), "pending function calls were not cleared: %#v", param)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream empty output uses output item done message fallback", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"tools":[]}`)
		var param any

		chunks := [][]byte{
			[]byte(
				"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\",\"model\":\"gpt-5\"}}",
			),
			[]byte(
				"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]},\"output_index\":0}",
			),
			[]byte(
				"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}",
			),
		}

		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		foundText := false
		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				if data.Get("type").String() == "content_block_delta" &&
					data.Get("delta.type").String() == "text_delta" &&
					data.Get("delta.text").String() == "ok" {
					foundText = true
					break
				}
			}
			if foundText {
				break
			}
		}
		Expect(foundText).To(
			BeTrue(),
			"expected fallback content from response.output_item.done message; outputs=%q",
			outputs,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream web search call emits claude server tool blocks", func() {
		ctx := context.Background()
		originalRequest := []byte(`{
		"tools":[{"type":"web_search_20250305","name":"web_search"}],
		"messages":[{"role":"user","content":"search weather"}]
	}`)
		var param any

		chunks := [][]byte{
			[]byte(
				`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5.4"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"id":"ws_123","type":"web_search_call","status":"in_progress"}}`,
			),
			[]byte(`data: {"type":"response.web_search_call.searching","item_id":"ws_123"}`),
			[]byte(`data: {"type":"response.web_search_call.completed","item_id":"ws_123"}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"id":"ws_123","type":"web_search_call","status":"completed","action":{"type":"search","query":"search weather"}}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"stop_reason":"stop","usage":{"input_tokens":3,"output_tokens":2}}}`,
			),
		}
		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}
		outputText := string(bytes.Join(outputs, nil))

		for _, needle := range []string{
			`"type":"server_tool_use"`,
			`"id":"ws_123"`,
			`"type":"web_search_tool_result"`,
			`event: message_stop`,
		} {
			Expect(strings.Contains(outputText, needle)).To(
				BeTrue(),
				"stream output missing %s:\n%s",
				needle,
				outputText,
			)
		}
		serverToolIndex := strings.Index(outputText, `"type":"server_tool_use"`)
		resultIndex := strings.Index(outputText, `"type":"web_search_tool_result"`)
		Expect(serverToolIndex).To(
			BeNumerically(">=", 0),
			"web_search_tool_result must follow server_tool_use:\n%s",
			outputText,
		)
		Expect(resultIndex).To(
			BeNumerically(">=", 0),
			"web_search_tool_result must follow server_tool_use:\n%s",
			outputText,
		)
		Expect(resultIndex).To(
			BeNumerically(">=", serverToolIndex),
			"web_search_tool_result must follow server_tool_use:\n%s",
			outputText,
		)
		Expect(strings.Contains(outputText, `partial_json`)).To(
			BeTrue(),
			"expected web search query delta after populated output_item.done:\n%s",
			outputText,
		)
		Expect(strings.Contains(outputText, "search weather")).To(
			BeTrue(),
			"expected web search query delta after populated output_item.done:\n%s",
			outputText,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream web search call reuses fallback tool use id", func() {
		ctx := context.Background()
		originalRequest := []byte(
			`{"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"search weather"}]}`,
		)
		var param any

		chunks := [][]byte{
			[]byte(
				`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5.4"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"web_search_call","status":"in_progress"}}`,
			),
			[]byte(
				`data: {"type":"response.web_search_call.completed","item_id":"ws_from_upstream"}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"id":"ws_from_upstream","type":"web_search_call","status":"completed","action":{"type":"search","query":"search weather"}}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"stop_reason":"stop","usage":{"input_tokens":3,"output_tokens":2}}}`,
			),
		}
		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}
		outputText := string(bytes.Join(outputs, nil))

		Expect(strings.Count(outputText, `"type":"server_tool_use"`)).To(
			BeEquivalentTo(1),
			"expected exactly one server_tool_use block, got output:\n%s",
			outputText,
		)
		Expect(strings.Contains(outputText, `"tool_use_id":"ws_from_upstream"`)).To(
			BeTrue(),
			"expected web_search_tool_result to reuse fallback tool_use_id:\n%s",
			outputText,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream web search call action sources", func() {
		ctx := context.Background()
		originalRequest := []byte(`{
		"tools":[{"type":"web_search_20250305","name":"web_search"}],
		"messages":[{"role":"user","content":"search xai docs"}]
	}`)
		var param any

		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"grok-4"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"id":"ws_123","type":"web_search_call","status":"in_progress"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"id":"ws_123","type":"web_search_call","status":"completed","action":{"type":"search","query":"xAI web search docs","sources":[{"type":"url","url":"https://docs.x.ai/developers/tools/web-search","title":"xAI Docs"},{"type":"url","url":"https://example.com/notitle"},{"type":"url","url":""},{"type":"url","url":"   "}]}}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"stop_reason":"stop","usage":{"input_tokens":5,"output_tokens":10}}}`,
			),
		}
		var outputs [][]byte
		for _, chunk := range chunks {
			outputs = append(
				outputs,
				ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
		}

		var webSearchResultBlock ojson.Result
		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				if data.Get("type").String() == "content_block_start" &&
					data.Get("content_block.type").String() == "web_search_tool_result" {
					webSearchResultBlock = data.Get("content_block")
				}
			}
		}

		Expect(webSearchResultBlock.Exists()).To(
			BeTrue(),
			"expected web_search_tool_result block in stream output",
		)
		content := webSearchResultBlock.Get("content").Array()
		Expect(len(content)).To(
			BeEquivalentTo(2),
			"web_search_tool_result.content length = %d, want 2; raw: %s",
			len(content),
			webSearchResultBlock.Get("content").Raw,
		)
		got := content[0].Get("url").String()
		Expect(got).To(
			Equal("https://docs.x.ai/developers/tools/web-search"),
			"content[0].url = %q, want https://docs.x.ai/developers/tools/web-search",
			got,
		)
		got = content[0].Get("title").String()
		Expect(got).To(Equal("xAI Docs"), "content[0].title = %q, want xAI Docs", got)
		got = content[1].Get("url").String()
		Expect(got).To(
			Equal("https://example.com/notitle"),
			"content[1].url = %q, want https://example.com/notitle",
			got,
		)
		got = content[1].Get("title").String()
		Expect(got).To(
			Equal("https://example.com/notitle"),
			"content[1].title = %q, want https://example.com/notitle (fallback to url)",
			got,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude_ShortensLongToolUseIDs", func() {
	longCallID := "call_" + strings.Repeat("a", 62)
	BeforeEach(func() {
		Expect(len(longCallID)).To(
			BeNumerically(">", 64),
			"test setup error: longCallID length = %d, want > 64",
			len(longCallID),
		)
	})

	It("stream", func() {
		ctx := context.Background()
		originalRequest := []byte(
			`{"tools":[{"name":"lookup","input_schema":{"type":"object","properties":{}}}]}`,
		)
		var param any

		outputs := ConvertCodexResponseToClaude(
			ctx,
			"",
			originalRequest,
			nil,
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"`+longCallID+`","name":"lookup"}}`,
			),
			&param,
		)

		toolID := ""
		for _, out := range outputs {
			for _, line := range strings.Split(string(out), "\n") {
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := ojson.Parse(strings.TrimPrefix(line, "data: "))
				if data.Get("type").String() == "content_block_start" &&
					data.Get("content_block.type").String() == "tool_use" {
					toolID = data.Get("content_block.id").String()
				}
			}
		}

		Expect(toolID).NotTo(Equal(""), "missing stream tool_use block. Outputs=%q", outputs)
		Expect(len(toolID)).To(
			BeNumerically("<=", 64),
			"stream tool_use id length = %d, want <= 64: %q",
			len(toolID),
			toolID,
		)
		Expect(toolID).NotTo(Equal(longCallID), "stream tool_use id was not shortened: %q", toolID)
	})

	It("nonstream", func() {
		ctx := context.Background()
		originalRequest := []byte(
			`{"tools":[{"name":"lookup","input_schema":{"type":"object","properties":{}}}]}`,
		)
		response := []byte(`{
			"type":"response.completed",
			"response":{
				"id":"resp_1",
				"model":"gpt-5",
				"usage":{"input_tokens":1,"output_tokens":1},
				"output":[{"type":"function_call","call_id":"` + longCallID + `","name":"lookup","arguments":"{}"}]
			}
		}`)

		out := ConvertCodexResponseToClaudeNonStream(ctx, "", originalRequest, nil, response, nil)
		toolID := ojson.GetBytesNoCopy(out, "content.0.id").String()
		Expect(toolID).NotTo(Equal(""), "missing nonstream tool_use id. Output: %s", string(out))
		Expect(len(toolID)).To(
			BeNumerically("<=", 64),
			"nonstream tool_use id length = %d, want <= 64: %q",
			len(toolID),
			toolID,
		)
		Expect(
			toolID,
		).NotTo(Equal(longCallID), "nonstream tool_use id was not shortened: %q", toolID)
	})
})

var _ = Describe("ConvertCodexResponseToClaude_StreamStopReasonMapping", func() {
	tests := []struct {
		name       string
		chunks     [][]byte
		wantReason string
	}{
		{
			name: "Stop maps to end_turn",
			chunks: [][]byte{
				[]byte(
					"data: {\"type\":\"response.completed\",\"response\":{\"stop_reason\":\"stop\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}",
				),
			},
			wantReason: "end_turn",
		},
		{
			name: "Incomplete max output maps to max_tokens",
			chunks: [][]byte{
				[]byte(
					"data: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":\"max_output_tokens\"},\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}",
				),
			},
			wantReason: "max_tokens",
		},
		{
			name: "Tool call wins over stop",
			chunks: [][]byte{
				[]byte(
					"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"function_call\",\"call_id\":\"call_1\",\"name\":\"lookup\"}}",
				),
				[]byte(
					"data: {\"type\":\"response.completed\",\"response\":{\"stop_reason\":\"stop\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}",
				),
			},
			wantReason: "tool_use",
		},
		{
			name: "Content filter maps to Claude refusal",
			chunks: [][]byte{
				[]byte(
					"data: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":\"content_filter\"},\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}",
				),
			},
			wantReason: "refusal",
		},
	}

	for _, tt := range tests {
		It(tt.name, func() {
			ctx := context.Background()
			originalRequest := []byte(
				`{"tools":[{"name":"lookup","input_schema":{"type":"object","properties":{}}}]}`,
			)
			var param any
			var outputs [][]byte

			for _, chunk := range tt.chunks {
				outputs = append(
					outputs,
					ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
			}

			got, ok := findClaudeStreamStopReason(outputs)
			Expect(ok).To(BeTrue(), "did not find message_delta stop_reason; outputs=%q", outputs)
			Expect(got).To(
				Equal(tt.wantReason),
				"stop_reason = %q, want %q. Outputs=%q",
				got,
				tt.wantReason,
				outputs,
			)
		})
	}
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("stream stop sequence mapping", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"messages":[]}`)
		var param any

		outputs := ConvertCodexResponseToClaude(
			ctx,
			"",
			originalRequest,
			nil,
			[]byte(
				"data: {\"type\":\"response.completed\",\"response\":{\"stop_reason\":\"stop\",\"stop_sequence\":\"\\nEND\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}",
			),
			&param,
		)
		messageDelta, ok := findClaudeStreamMessageDelta(outputs)
		Expect(ok).To(BeTrue(), "did not find message_delta; outputs=%q", outputs)
		got := messageDelta.Get("delta.stop_reason").String()
		Expect(got).To(
			Equal("stop_sequence"),
			"stop_reason = %q, want stop_sequence. Outputs=%q",
			got,
			outputs,
		)
		got = messageDelta.Get("delta.stop_sequence").String()
		Expect(
			got,
		).To(Equal("\nEND"), "stop_sequence = %q, want newline END. Outputs=%q", got, outputs)
	})
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream", func() {
	It("web search call emits server tool blocks", func() {
		ctx := context.Background()
		originalRequest := []byte(
			`{"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"search weather"}]}`,
		)
		response := []byte(
			`{"type":"response.completed","response":{"id":"resp_1","model":"gpt-5.3-codex-spark","stop_reason":"stop","usage":{"input_tokens":3,"output_tokens":2},"output":[{"type":"web_search_call","id":"ws_123","status":"completed","action":{"type":"search","query":"search weather"}},{"type":"message","content":[{"type":"output_text","text":"done"}]}]}}`,
		)
		out := ConvertCodexResponseToClaudeNonStream(ctx, "", originalRequest, nil, response, nil)
		parsed := util.ParseGJSONBytesNoCopy(out)
		types := []string{}
		parsed.Get("content").ForEach(func(_, value ojson.Result) bool {
			types = append(types, value.Get("type").String())
			return true
		})
		for _, want := range []string{"server_tool_use", "web_search_tool_result", "text"} {
			found := false
			for _, got := range types {
				if got == want {
					found = true
					break
				}
			}
			if !found {
				found = strings.Contains(string(out), `"type":"`+want+`"`)
			}
			Expect(found).To(BeTrue(), "missing content type %s in %s", want, string(out))
		}
		if parsed.Get("content.0.input.query").String() != "search weather" {
			Expect(strings.Contains(string(out), "search weather")).To(
				BeTrue(),
				"expected web search query in non-stream output: %s",
				string(out),
			)
		}
	})
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream", func() {
	It("web search stop reason end turn", func() {
		ctx := context.Background()
		originalRequest := []byte(
			`{"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"search weather"}]}`,
		)
		response := []byte(
			`{"type":"response.completed","response":{"id":"resp_1","model":"gpt-5.3-codex-spark","stop_reason":"stop","usage":{"input_tokens":3,"output_tokens":2},"output":[{"type":"web_search_call","id":"ws_123","status":"completed","action":{"type":"search","query":"search weather"}},{"type":"message","content":[{"type":"output_text","text":"done"}]}]}}`,
		)
		out := ConvertCodexResponseToClaudeNonStream(ctx, "", originalRequest, nil, response, nil)
		parsed := util.ParseGJSONBytesNoCopy(out)
		got := parsed.Get("stop_reason").String()
		Expect(got).To(
			Equal("end_turn"),
			"stop_reason = %q, want end_turn when only server web_search and text are present",
			got,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream", func() {
	It("web search dedupes empty open page items", func() {
		ctx := context.Background()
		originalRequest := []byte(
			`{"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"q"}]}`,
		)
		response := []byte(
			`{"type":"response.completed","response":{"id":"resp_1","model":"gpt-5.3-codex-spark","stop_reason":"stop","usage":{"input_tokens":1,"output_tokens":1},"output":[{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"open_page"}},{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"weather"}},{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}`,
		)
		out := ConvertCodexResponseToClaudeNonStream(ctx, "", originalRequest, nil, response, nil)
		Expect(strings.Count(string(out), `"type":"server_tool_use"`)).To(
			BeEquivalentTo(1),
			"expected one server_tool_use after dedupe, got %s",
			string(out),
		)
		Expect(strings.Contains(string(out), "weather")).To(
			BeTrue(),
			"expected populated query item to be kept: %s",
			string(out),
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream", func() {
	It("web search call action sources", func() {
		ctx := context.Background()
		originalRequest := []byte(
			`{"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"search xai docs"}]}`,
		)
		response := []byte(`{
		"type":"response.completed",
		"response":{
			"id":"resp_1",
			"model":"grok-4",
			"stop_reason":"stop",
			"usage":{"input_tokens":5,"output_tokens":10},
			"output":[
				{
					"type":"web_search_call",
					"id":"ws_123",
					"status":"completed",
					"action":{
						"type":"search",
						"query":"xAI web search docs",
						"sources":[
							{"type":"url","url":"https://docs.x.ai/developers/tools/web-search","title":"xAI Docs"},
							{"type":"url","url":"https://example.com/notitle"},
							{"type":"url","url":""},
							{"type":"url","url":"   "}
						]
					}
				},
				{
					"type":"message",
					"content":[{"type":"output_text","text":"here are the docs"}]
				}
			]
		}
	}`)
		out := ConvertCodexResponseToClaudeNonStream(ctx, "", originalRequest, nil, response, nil)
		parsed := util.ParseGJSONBytesNoCopy(out)
		var resultContent ojson.Result
		parsed.Get("content").ForEach(func(_, block ojson.Result) bool {
			if block.Get("type").String() == "web_search_tool_result" {
				resultContent = block.Get("content")
				return false
			}
			return true
		})
		Expect(resultContent.Exists()).To(
			BeTrue(),
			"missing web_search_tool_result in non-stream content: %s",
			string(out),
		)
		contentArray := resultContent.Array()
		Expect(len(contentArray)).To(
			BeEquivalentTo(2),
			"web_search_tool_result content length = %d, want 2; raw: %s",
			len(contentArray),
			resultContent.Raw,
		)
		got := contentArray[0].Get("url").String()
		Expect(got).To(
			Equal("https://docs.x.ai/developers/tools/web-search"),
			"content[0].url = %q, want https://docs.x.ai/developers/tools/web-search",
			got,
		)
		got = contentArray[0].Get("title").String()
		Expect(got).To(Equal("xAI Docs"), "content[0].title = %q, want xAI Docs", got)
		got = contentArray[1].Get("url").String()
		Expect(got).To(
			Equal("https://example.com/notitle"),
			"content[1].url = %q, want https://example.com/notitle",
			got,
		)
		got = contentArray[1].Get("title").String()
		Expect(got).To(
			Equal("https://example.com/notitle"),
			"content[1].title = %q, want https://example.com/notitle (fallback to url)",
			got,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream_StopReasonMapping", func() {
	tests := []struct {
		name       string
		response   []byte
		wantReason string
	}{
		{
			name: "Stop maps to end_turn",
			response: []byte(`{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":{"input_tokens":1,"output_tokens":1},
					"output":[]
				}
			}`),
			wantReason: "end_turn",
		},
		{
			name: "Incomplete max output maps to max_tokens",
			response: []byte(`{
				"type":"response.incomplete",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"incomplete_details":{"reason":"max_output_tokens"},
					"usage":{"input_tokens":1,"output_tokens":1},
					"output":[]
				}
			}`),
			wantReason: "max_tokens",
		},
		{
			name: "Tool call wins over stop",
			response: []byte(`{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":{"input_tokens":1,"output_tokens":1},
					"output":[{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{}"}]
				}
			}`),
			wantReason: "tool_use",
		},
		{
			name: "Content filter maps to Claude refusal",
			response: []byte(`{
				"type":"response.incomplete",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"incomplete_details":{"reason":"content_filter"},
					"usage":{"input_tokens":1,"output_tokens":1},
					"output":[]
				}
			}`),
			wantReason: "refusal",
		},
	}

	for _, tt := range tests {
		It(tt.name, func() {
			ctx := context.Background()
			originalRequest := []byte(
				`{"tools":[{"name":"lookup","input_schema":{"type":"object","properties":{}}}]}`,
			)
			out := ConvertCodexResponseToClaudeNonStream(
				ctx,
				"",
				originalRequest,
				nil,
				tt.response,
				nil,
			)
			parsed := util.ParseGJSONBytesNoCopy(out)

			got := parsed.Get("stop_reason").String()
			Expect(got).To(
				Equal(tt.wantReason),
				"stop_reason = %q, want %q. Output: %s",
				got,
				tt.wantReason,
				string(out),
			)
		})
	}
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream", func() {
	It("stop sequence mapping", func() {
		ctx := context.Background()
		originalRequest := []byte(`{"messages":[]}`)
		response := []byte(`{
		"type":"response.completed",
		"response":{
			"id":"resp_1",
			"model":"gpt-5",
			"stop_reason":"stop",
			"stop_sequence":"\nEND",
			"usage":{"input_tokens":1,"output_tokens":1},
			"output":[]
		}
	}`)

		out := ConvertCodexResponseToClaudeNonStream(ctx, "", originalRequest, nil, response, nil)
		parsed := util.ParseGJSONBytesNoCopy(out)

		got := parsed.Get("stop_reason").String()
		Expect(got).To(
			Equal("stop_sequence"),
			"stop_reason = %q, want stop_sequence. Output: %s",
			got,
			string(out),
		)
		got = parsed.Get("stop_sequence").String()
		Expect(got).To(
			Equal("\nEND"),
			"stop_sequence = %q, want newline END. Output: %s",
			got,
			string(out),
		)
	})
})

func findClaudeStreamStopReason(outputs [][]byte) (string, bool) {
	messageDelta, ok := findClaudeStreamMessageDelta(outputs)
	if !ok {
		return "", false
	}
	return messageDelta.Get("delta.stop_reason").String(), true
}

func findClaudeStreamMessageDelta(outputs [][]byte) (ojson.Result, bool) {
	for _, out := range outputs {
		for _, line := range strings.Split(string(out), "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := ojson.Parse(strings.TrimPrefix(line, "data: "))
			if data.Get("type").String() == "message_delta" {
				return data, true
			}
		}
	}
	return ojson.Result{}, false
}

func firstClaudeStreamPayloadForEvent(output, event string) (ojson.Result, bool) {
	var currentEvent string
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "event: ") {
			currentEvent = strings.TrimPrefix(line, "event: ")
			continue
		}
		if currentEvent != event || !strings.HasPrefix(line, "data: ") {
			continue
		}
		return ojson.Parse(strings.TrimPrefix(line, "data: ")), true
	}
	return ojson.Result{}, false
}

var _ = Describe("ConvertCodexResponseToClaude_StreamPreservesCacheWriteUsage", func() {
	tests := []struct {
		name                 string
		terminalUsageJSON    string
		wantInputTokens      int64
		wantOutputTokens     int64
		wantCacheReadTokens  int64
		wantCacheWriteTokens int64
	}{
		{
			name:                 "cache_write_tokens field",
			terminalUsageJSON:    `{"input_tokens":1000,"output_tokens":200,"input_tokens_details":{"cached_tokens":800,"cache_write_tokens":150}}`,
			wantInputTokens:      50,
			wantOutputTokens:     200,
			wantCacheReadTokens:  800,
			wantCacheWriteTokens: 150,
		},
		{
			name:                 "cache_creation_tokens field alias",
			terminalUsageJSON:    `{"input_tokens":1000,"output_tokens":200,"input_tokens_details":{"cached_tokens":800,"cache_creation_tokens":150}}`,
			wantInputTokens:      50,
			wantOutputTokens:     200,
			wantCacheReadTokens:  800,
			wantCacheWriteTokens: 150,
		},
		{
			name:                 "cached_tokens greater than input_tokens clamps input_tokens to zero",
			terminalUsageJSON:    `{"input_tokens":500,"output_tokens":100,"input_tokens_details":{"cached_tokens":800,"cache_write_tokens":50}}`,
			wantInputTokens:      0,
			wantOutputTokens:     100,
			wantCacheReadTokens:  800,
			wantCacheWriteTokens: 50,
		},
		{
			name:                 "zero cache_write_tokens does not emit cache_creation_input_tokens",
			terminalUsageJSON:    `{"input_tokens":1000,"output_tokens":200,"input_tokens_details":{"cached_tokens":800,"cache_write_tokens":0}}`,
			wantInputTokens:      200,
			wantOutputTokens:     200,
			wantCacheReadTokens:  800,
			wantCacheWriteTokens: 0,
		},
		{
			name:                 "cache_write_tokens only deducts from input_tokens",
			terminalUsageJSON:    `{"input_tokens":4022,"output_tokens":462,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":4019}}`,
			wantInputTokens:      3,
			wantOutputTokens:     462,
			wantCacheReadTokens:  0,
			wantCacheWriteTokens: 4019,
		},
		{
			name:                 "combined cached and cache_write greater than input_tokens clamps to zero",
			terminalUsageJSON:    `{"input_tokens":500,"output_tokens":100,"input_tokens_details":{"cached_tokens":300,"cache_write_tokens":300}}`,
			wantInputTokens:      0,
			wantOutputTokens:     100,
			wantCacheReadTokens:  300,
			wantCacheWriteTokens: 300,
		},
	}

	for _, tt := range tests {
		It(tt.name, func() {
			ctx := context.Background()
			originalRequest := []byte(`{"messages":[]}`)
			var param any

			chunks := [][]byte{
				[]byte(
					`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`,
				),
				[]byte(
					`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}`,
				),
				[]byte(
					fmt.Sprintf(
						`data: {"type":"response.completed","response":{"stop_reason":"stop","usage":%s}}`,
						tt.terminalUsageJSON,
					),
				),
			}

			var outputs [][]byte
			for _, chunk := range chunks {
				outputs = append(
					outputs,
					ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
			}

			delta, ok := findClaudeStreamMessageDelta(outputs)
			Expect(ok).To(BeTrue(), "missing message_delta event; outputs=%q", outputs)

			usage := delta.Get("usage")
			got := usage.Get("input_tokens").Int()
			Expect(
				got,
			).To(Equal(tt.wantInputTokens), "input_tokens = %d, want %d", got, tt.wantInputTokens)
			got = usage.Get("output_tokens").Int()
			Expect(got).To(
				Equal(tt.wantOutputTokens),
				"output_tokens = %d, want %d",
				got,
				tt.wantOutputTokens,
			)
			got = usage.Get("cache_read_input_tokens").Int()
			Expect(got).To(
				Equal(tt.wantCacheReadTokens),
				"cache_read_input_tokens = %d, want %d",
				got,
				tt.wantCacheReadTokens,
			)
			if tt.wantCacheWriteTokens == 0 {
				Expect(usage.Get("cache_creation_input_tokens").Exists()).To(
					BeFalse(),
					"cache_creation_input_tokens should not be emitted when zero; got %v",
					usage.Get("cache_creation_input_tokens").Raw,
				)
			} else {
				got := usage.Get("cache_creation_input_tokens").Int()
				Expect(got).To(
					Equal(tt.wantCacheWriteTokens),
					"cache_creation_input_tokens = %d, want %d",
					got,
					tt.wantCacheWriteTokens,
				)
			}
		})
	}
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream_PreservesCacheWriteUsage", func() {
	tests := []struct {
		name                 string
		responseJSON         string
		wantInputTokens      int64
		wantOutputTokens     int64
		wantCacheReadTokens  int64
		wantCacheWriteTokens int64
	}{
		{
			name: "cache_write_tokens field",
			responseJSON: `{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":{"input_tokens":1000,"output_tokens":200,"input_tokens_details":{"cached_tokens":800,"cache_write_tokens":150}},
					"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]
				}
			}`,
			wantInputTokens:      50,
			wantOutputTokens:     200,
			wantCacheReadTokens:  800,
			wantCacheWriteTokens: 150,
		},
		{
			name: "cache_creation_tokens alias",
			responseJSON: `{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":{"input_tokens":1000,"output_tokens":200,"input_tokens_details":{"cached_tokens":800,"cache_creation_tokens":150}},
					"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]
				}
			}`,
			wantInputTokens:      50,
			wantOutputTokens:     200,
			wantCacheReadTokens:  800,
			wantCacheWriteTokens: 150,
		},
		{
			name: "cached_tokens greater than input_tokens clamps input_tokens to zero",
			responseJSON: `{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":{"input_tokens":500,"output_tokens":100,"input_tokens_details":{"cached_tokens":800,"cache_write_tokens":50}},
					"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]
				}
			}`,
			wantInputTokens:      0,
			wantOutputTokens:     100,
			wantCacheReadTokens:  800,
			wantCacheWriteTokens: 50,
		},
		{
			name: "zero cache_write_tokens does not emit cache_creation_input_tokens",
			responseJSON: `{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":{"input_tokens":1000,"output_tokens":200,"input_tokens_details":{"cached_tokens":800,"cache_write_tokens":0}},
					"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]
				}
			}`,
			wantInputTokens:      200,
			wantOutputTokens:     200,
			wantCacheReadTokens:  800,
			wantCacheWriteTokens: 0,
		},
		{
			name: "cache_write_tokens only deducts from input_tokens",
			responseJSON: `{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":{"input_tokens":4022,"output_tokens":462,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":4019}},
					"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]
				}
			}`,
			wantInputTokens:      3,
			wantOutputTokens:     462,
			wantCacheReadTokens:  0,
			wantCacheWriteTokens: 4019,
		},
		{
			name: "combined cached and cache_write greater than input_tokens clamps to zero",
			responseJSON: `{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":{"input_tokens":500,"output_tokens":100,"input_tokens_details":{"cached_tokens":300,"cache_write_tokens":300}},
					"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]
				}
			}`,
			wantInputTokens:      0,
			wantOutputTokens:     100,
			wantCacheReadTokens:  300,
			wantCacheWriteTokens: 300,
		},
	}

	for _, tt := range tests {
		It(tt.name, func() {
			ctx := context.Background()
			originalRequest := []byte(`{"messages":[]}`)
			out := ConvertCodexResponseToClaudeNonStream(
				ctx,
				"",
				originalRequest,
				nil,
				[]byte(tt.responseJSON),
				nil,
			)
			parsed := util.ParseGJSONBytesNoCopy(out)

			usage := parsed.Get("usage")
			got := usage.Get("input_tokens").Int()
			Expect(
				got,
			).To(Equal(tt.wantInputTokens), "input_tokens = %d, want %d", got, tt.wantInputTokens)
			got = usage.Get("output_tokens").Int()
			Expect(got).To(
				Equal(tt.wantOutputTokens),
				"output_tokens = %d, want %d",
				got,
				tt.wantOutputTokens,
			)
			got = usage.Get("cache_read_input_tokens").Int()
			Expect(got).To(
				Equal(tt.wantCacheReadTokens),
				"cache_read_input_tokens = %d, want %d",
				got,
				tt.wantCacheReadTokens,
			)
			if tt.wantCacheWriteTokens == 0 {
				Expect(usage.Get("cache_creation_input_tokens").Exists()).To(
					BeFalse(),
					"cache_creation_input_tokens should not be emitted when zero; got %v",
					usage.Get("cache_creation_input_tokens").Raw,
				)
			} else {
				got := usage.Get("cache_creation_input_tokens").Int()
				Expect(got).To(
					Equal(tt.wantCacheWriteTokens),
					"cache_creation_input_tokens = %d, want %d",
					got,
					tt.wantCacheWriteTokens,
				)
			}
		})
	}
})

var _ = Describe("ConvertCodexResponseToClaude_PreservesReasoningUsage", func() {
	tests := []struct {
		name                string
		terminalUsageJSON   string
		wantOutputTokens    int64
		wantReasoningExist  bool
		wantReasoningTokens int64
	}{
		{
			name:                "preserves positive reasoning tokens",
			terminalUsageJSON:   `{"input_tokens":420,"output_tokens":518,"output_tokens_details":{"reasoning_tokens":163},"total_tokens":938}`,
			wantOutputTokens:    518,
			wantReasoningExist:  true,
			wantReasoningTokens: 163,
		},
		{
			name:                "preserves explicit zero reasoning tokens",
			terminalUsageJSON:   `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":0}}`,
			wantOutputTokens:    50,
			wantReasoningExist:  true,
			wantReasoningTokens: 0,
		},
		{
			name:               "omits reasoning detail when absent",
			terminalUsageJSON:  `{"input_tokens":100,"output_tokens":50}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:                "clamps oversized reasoning tokens to output tokens",
			terminalUsageJSON:   `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":999}}`,
			wantOutputTokens:    50,
			wantReasoningExist:  true,
			wantReasoningTokens: 50,
		},
		{
			name:               "rejects negative reasoning tokens",
			terminalUsageJSON:  `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":-5}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:               "rejects negative float reasoning tokens",
			terminalUsageJSON:  `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":-0.5}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:                "clamps oversized int64 overflow reasoning tokens to output tokens",
			terminalUsageJSON:   `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":9223372036854775808}}`,
			wantOutputTokens:    50,
			wantReasoningExist:  true,
			wantReasoningTokens: 50,
		},
		{
			name:               "omits string reasoning detail",
			terminalUsageJSON:  `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":"163"}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:               "omits boolean reasoning detail",
			terminalUsageJSON:  `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":true}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:               "omits null reasoning detail",
			terminalUsageJSON:  `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":null}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
	}

	for _, tt := range tests {
		It(tt.name, func() {
			ctx := context.Background()
			originalRequest := []byte(`{"messages":[]}`)
			var param any

			chunks := [][]byte{
				[]byte(
					`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`,
				),
				[]byte(
					`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}`,
				),
				[]byte(
					fmt.Sprintf(
						`data: {"type":"response.completed","response":{"stop_reason":"stop","usage":%s}}`,
						tt.terminalUsageJSON,
					),
				),
			}

			var outputs [][]byte
			for _, chunk := range chunks {
				outputs = append(
					outputs,
					ConvertCodexResponseToClaude(ctx, "", originalRequest, nil, chunk, &param)...)
			}

			delta, ok := findClaudeStreamMessageDelta(outputs)
			Expect(ok).To(BeTrue(), "missing message_delta event; outputs=%q", outputs)

			usage := delta.Get("usage")
			got := usage.Get("output_tokens").Int()
			Expect(got).To(
				Equal(tt.wantOutputTokens),
				"output_tokens = %d, want %d",
				got,
				tt.wantOutputTokens,
			)
			thinkingNode := usage.Get("output_tokens_details.thinking_tokens")
			if tt.wantReasoningExist {
				Expect(thinkingNode.Exists()).To(
					BeTrue(),
					"expected output_tokens_details.thinking_tokens to exist, got none in %s",
					usage.Raw,
				)
				got := thinkingNode.Int()
				Expect(got).To(
					Equal(tt.wantReasoningTokens),
					"thinking_tokens = %d, want %d",
					got,
					tt.wantReasoningTokens,
				)
			} else {
				Expect(thinkingNode.Exists()).To(
					BeFalse(),
					"expected output_tokens_details.thinking_tokens to be absent, got %v",
					thinkingNode.Raw,
				)
			}
		})
	}
})

var _ = Describe("ConvertCodexResponseToClaudeNonStream_PreservesReasoningUsage", func() {
	tests := []struct {
		name                string
		usageJSON           string
		wantOutputTokens    int64
		wantReasoningExist  bool
		wantReasoningTokens int64
	}{
		{
			name:                "preserves positive reasoning tokens",
			usageJSON:           `{"input_tokens":420,"output_tokens":518,"output_tokens_details":{"reasoning_tokens":163},"total_tokens":938}`,
			wantOutputTokens:    518,
			wantReasoningExist:  true,
			wantReasoningTokens: 163,
		},
		{
			name:                "preserves explicit zero reasoning tokens",
			usageJSON:           `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":0}}`,
			wantOutputTokens:    50,
			wantReasoningExist:  true,
			wantReasoningTokens: 0,
		},
		{
			name:               "omits reasoning detail when absent",
			usageJSON:          `{"input_tokens":100,"output_tokens":50}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:                "clamps oversized reasoning tokens to output tokens",
			usageJSON:           `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":999}}`,
			wantOutputTokens:    50,
			wantReasoningExist:  true,
			wantReasoningTokens: 50,
		},
		{
			name:               "rejects negative reasoning tokens",
			usageJSON:          `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":-5}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:               "rejects negative float reasoning tokens",
			usageJSON:          `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":-0.5}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:                "clamps oversized int64 overflow reasoning tokens to output tokens",
			usageJSON:           `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":9223372036854775808}}`,
			wantOutputTokens:    50,
			wantReasoningExist:  true,
			wantReasoningTokens: 50,
		},
		{
			name:               "omits string reasoning detail",
			usageJSON:          `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":"163"}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:               "omits boolean reasoning detail",
			usageJSON:          `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":true}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
		{
			name:               "omits null reasoning detail",
			usageJSON:          `{"input_tokens":100,"output_tokens":50,"output_tokens_details":{"reasoning_tokens":null}}`,
			wantOutputTokens:   50,
			wantReasoningExist: false,
		},
	}

	for _, tt := range tests {
		It(tt.name, func() {
			ctx := context.Background()
			originalRequest := []byte(`{"messages":[]}`)
			responseJSON := fmt.Sprintf(`{
				"type":"response.completed",
				"response":{
					"id":"resp_1",
					"model":"gpt-5",
					"stop_reason":"stop",
					"usage":%s,
					"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]
				}
			}`, tt.usageJSON)
			out := ConvertCodexResponseToClaudeNonStream(
				ctx,
				"",
				originalRequest,
				nil,
				[]byte(responseJSON),
				nil,
			)
			parsed := util.ParseGJSONBytesNoCopy(out)

			usage := parsed.Get("usage")
			got := usage.Get("output_tokens").Int()
			Expect(got).To(
				Equal(tt.wantOutputTokens),
				"output_tokens = %d, want %d",
				got,
				tt.wantOutputTokens,
			)
			thinkingNode := usage.Get("output_tokens_details.thinking_tokens")
			if tt.wantReasoningExist {
				Expect(thinkingNode.Exists()).To(
					BeTrue(),
					"expected output_tokens_details.thinking_tokens to exist, got none in %s",
					usage.Raw,
				)
				got := thinkingNode.Int()
				Expect(got).To(
					Equal(tt.wantReasoningTokens),
					"thinking_tokens = %d, want %d",
					got,
					tt.wantReasoningTokens,
				)
			} else {
				Expect(thinkingNode.Exists()).To(
					BeFalse(),
					"expected output_tokens_details.thinking_tokens to be absent, got %v",
					thinkingNode.Raw,
				)
			}
		})
	}
})

var _ = Describe("ExtractResponsesUsage", func() {
	tests := []struct {
		name                 string
		rawUsage             string
		wantInputTokens      int64
		wantOutputTokens     int64
		wantCachedTokens     int64
		wantCacheWriteTokens int64
	}{
		{
			name:                 "nil / absent usage",
			rawUsage:             "",
			wantInputTokens:      0,
			wantOutputTokens:     0,
			wantCachedTokens:     0,
			wantCacheWriteTokens: 0,
		},
		{
			name:                 "null usage",
			rawUsage:             "null",
			wantInputTokens:      0,
			wantOutputTokens:     0,
			wantCachedTokens:     0,
			wantCacheWriteTokens: 0,
		},
		{
			name:                 "only input and output tokens without cache details",
			rawUsage:             `{"input_tokens":100,"output_tokens":50}`,
			wantInputTokens:      100,
			wantOutputTokens:     50,
			wantCachedTokens:     0,
			wantCacheWriteTokens: 0,
		},
		{
			name:                 "deducts cache_read_tokens only",
			rawUsage:             `{"input_tokens":100,"output_tokens":50,"input_tokens_details":{"cached_tokens":30}}`,
			wantInputTokens:      70,
			wantOutputTokens:     50,
			wantCachedTokens:     30,
			wantCacheWriteTokens: 0,
		},
		{
			name:                 "deducts cache_write_tokens only (issue 5956)",
			rawUsage:             `{"input_tokens":4022,"output_tokens":462,"input_tokens_details":{"cache_write_tokens":4019}}`,
			wantInputTokens:      3,
			wantOutputTokens:     462,
			wantCachedTokens:     0,
			wantCacheWriteTokens: 4019,
		},
		{
			name:                 "deducts cache_creation_tokens alias only",
			rawUsage:             `{"input_tokens":4022,"output_tokens":462,"input_tokens_details":{"cache_creation_tokens":4019}}`,
			wantInputTokens:      3,
			wantOutputTokens:     462,
			wantCachedTokens:     0,
			wantCacheWriteTokens: 4019,
		},
		{
			name:                 "deducts both cached_tokens and cache_write_tokens",
			rawUsage:             `{"input_tokens":1000,"output_tokens":200,"input_tokens_details":{"cached_tokens":800,"cache_write_tokens":150}}`,
			wantInputTokens:      50,
			wantOutputTokens:     200,
			wantCachedTokens:     800,
			wantCacheWriteTokens: 150,
		},
		{
			name:                 "clamps input_tokens to zero when cache exceeds input",
			rawUsage:             `{"input_tokens":500,"output_tokens":100,"input_tokens_details":{"cached_tokens":300,"cache_write_tokens":300}}`,
			wantInputTokens:      0,
			wantOutputTokens:     100,
			wantCachedTokens:     300,
			wantCacheWriteTokens: 300,
		},
		{
			name:                 "handles negative cache numbers safely without corrupting input",
			rawUsage:             `{"input_tokens":100,"output_tokens":50,"input_tokens_details":{"cached_tokens":-10,"cache_write_tokens":-5}}`,
			wantInputTokens:      100,
			wantOutputTokens:     50,
			wantCachedTokens:     -10,
			wantCacheWriteTokens: 0,
		},
		{
			name:                 "clamps raw negative input_tokens to zero",
			rawUsage:             `{"input_tokens":-10,"output_tokens":50}`,
			wantInputTokens:      0,
			wantOutputTokens:     50,
			wantCachedTokens:     0,
			wantCacheWriteTokens: 0,
		},
		{
			name:                 "negative cache_write_tokens falls back to cache_creation_tokens alias",
			rawUsage:             `{"input_tokens":100,"output_tokens":50,"input_tokens_details":{"cache_write_tokens":-1,"cache_creation_tokens":40}}`,
			wantInputTokens:      60,
			wantOutputTokens:     50,
			wantCachedTokens:     0,
			wantCacheWriteTokens: 40,
		},
		{
			name:                 "prevents int64 overflow when cached_tokens and cache_write_tokens are huge",
			rawUsage:             `{"input_tokens":100,"output_tokens":50,"input_tokens_details":{"cached_tokens":9223372036854775800,"cache_write_tokens":100}}`,
			wantInputTokens:      0,
			wantOutputTokens:     50,
			wantCachedTokens:     9223372036854775800,
			wantCacheWriteTokens: 100,
		},
	}

	for _, tt := range tests {
		It(tt.name, func() {
			usage := ojson.Parse(tt.rawUsage)
			input, output, cached, cacheWrite := extractResponsesUsage(usage)
			Expect(input).To(
				Equal(tt.wantInputTokens),
				"input_tokens = %d, want %d",
				input,
				tt.wantInputTokens,
			)
			Expect(output).To(
				Equal(tt.wantOutputTokens),
				"output_tokens = %d, want %d",
				output,
				tt.wantOutputTokens,
			)
			Expect(cached).To(
				Equal(tt.wantCachedTokens),
				"cached_tokens = %d, want %d",
				cached,
				tt.wantCachedTokens,
			)
			Expect(cacheWrite).To(
				Equal(tt.wantCacheWriteTokens),
				"cache_write_tokens = %d, want %d",
				cacheWrite,
				tt.wantCacheWriteTokens,
			)
		})
	}
})

var _ = Describe("ConvertCodexResponseToClaude", func() {
	It("restores long mid conversation tool addition name", func() {
		// Two >64-char MCP tools that share the same post-"__" suffix so the mid-conversation
		// tool_addition collides with the top-level tool and receives a "_1" suffix.
		topLongMCPTool := "mcp__alpha_very_long_server_name_for_testing__deliver_final_subagent_handback_report"
		midLongMCPTool := "mcp__bravo_very_long_server_name_for_testing__deliver_final_subagent_handback_report"
		// Use JSON Unicode escape \u005f in "tool\u005faddition" to cover escaped JSON tokens too.
		originalRequest := []byte(`{
		"model": "gpt-6.1-sol",
		"tools": [{"name": "` + topLongMCPTool + `", "input_schema": {"type": "object"}}],
		"messages": [
			{"role": "user", "content": "hi"},
			{
				"role": "system",
				"content": [
					{
						"type": "tool\u005faddition",
						"tool": {
							"type": "tool_definition",
							"definition": {
								"name": "` + midLongMCPTool + `",
								"description": "Long MCP tool added mid-conversation",
								"input_schema": {"type": "object"}
							}
						}
					}
				]
			}
		]
	}`)

		translatedReq, err := ConvertClaudeRequestToCodex("gpt-6.1-sol", originalRequest, false)
		Expect(err).NotTo(HaveOccurred(), "ConvertClaudeRequestToCodex returned error: %v", err)
		topShortName := ojson.GetBytesNoCopy(translatedReq, "tools.0.name").String()
		midShortName := ojson.GetBytesNoCopy(translatedReq, "input.1.tools.0.name").String()
		Expect(topShortName).NotTo(
			Equal(""),
			"expected distinct shortened names for colliding MCP tools, got top=%q mid=%q",
			topShortName,
			midShortName,
		)
		Expect(midShortName).NotTo(
			Equal(""),
			"expected distinct shortened names for colliding MCP tools, got top=%q mid=%q",
			topShortName,
			midShortName,
		)
		Expect(topShortName).NotTo(
			Equal(midShortName),
			"expected distinct shortened names for colliding MCP tools, got top=%q mid=%q",
			topShortName,
			midShortName,
		)

		// 1. Streaming response restoration
		var param any
		addedEvent := []byte(
			fmt.Sprintf(
				`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":%q,"arguments":""}}`,
				midShortName,
			),
		)
		chunks := ConvertCodexResponseToClaude(
			context.Background(),
			"gpt-6.1-sol",
			originalRequest,
			nil,
			addedEvent,
			&param,
		)
		joined := string(bytes.Join(chunks, nil))
		Expect(strings.Contains(joined, `"name":"`+midLongMCPTool+`"`)).To(
			BeTrue(),
			"streaming response did not restore long mid-conversation tool name %q, got: %s",
			midLongMCPTool,
			joined,
		)

		// 2. Non-streaming response restoration
		completedEvent := []byte(
			fmt.Sprintf(
				`{"type":"response.completed","response":{"id":"resp_1","model":"gpt-6.1-sol","status":"completed","output":[{"type":"function_call","id":"fc_1","call_id":"call_1","name":%q,"arguments":"{}"},{"type":"function_call","id":"fc_2","call_id":"call_2","name":%q,"arguments":"{}"}],"usage":{"input_tokens":10,"output_tokens":5}}}`,
				topShortName,
				midShortName,
			),
		)
		nonStreamOut := ConvertCodexResponseToClaudeNonStream(
			context.Background(),
			"gpt-6.1-sol",
			originalRequest,
			nil,
			completedEvent,
			nil,
		)
		got := ojson.GetBytesNoCopy(nonStreamOut, "content.0.name").String()
		Expect(got).To(
			Equal(topLongMCPTool),
			"non-streaming response content.0.name = %q, want %q; body=%s",
			got,
			topLongMCPTool,
			nonStreamOut,
		)
		got = ojson.GetBytesNoCopy(nonStreamOut, "content.1.name").String()
		Expect(got).To(
			Equal(midLongMCPTool),
			"non-streaming response content.1.name = %q, want %q; body=%s",
			got,
			midLongMCPTool,
			nonStreamOut,
		)
	})
})

var _ = Describe("ConvertCodexResponseToClaude_RefusalStreamAndNonStream", func() {
	const refusalText = "I'm sorry, but I can't help with that request."
	ctx := context.Background()

	It("streamed_refusal_no_duplicate", func() {
		var param any
		events := [][]byte{
			[]byte(
				`data: {"type":"response.created","response":{"id":"resp_1","model":"muse-ember-1.0"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[]}}`,
			),
			[]byte(
				`data: {"type":"response.content_part.added","output_index":0,"item_id":"msg_1","part":{"type":"refusal","refusal":""}}`,
			),
			[]byte(
				`data: {"type":"response.refusal.delta","output_index":0,"item_id":"msg_1","delta":"I'm sorry, but I can't help with that request."}`,
			),
			[]byte(
				`data: {"type":"response.refusal.done","output_index":0,"item_id":"msg_1","refusal":"I'm sorry, but I can't help with that request."}`,
			),
			[]byte(
				`data: {"type":"response.content_part.done","output_index":0,"item_id":"msg_1","part":{"type":"refusal","refusal":"I'm sorry, but I can't help with that request."}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"refusal","refusal":"I'm sorry, but I can't help with that request."}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed"}}`,
			),
		}
		var combined strings.Builder
		for _, ev := range events {
			for _, out := range ConvertCodexResponseToClaude(ctx, "muse-ember-1.0", nil, nil, ev, &param) {
				combined.Write(out)
			}
		}
		got := combined.String()
		count := strings.Count(got, refusalText)
		Expect(count).To(BeEquivalentTo(1), "stream refusal count = %d, want 1:\n%s", count, got)
	})

	It("done_only_refusal_fallback", func() {
		var param any
		events := [][]byte{
			[]byte(
				`data: {"type":"response.created","response":{"id":"resp_1","model":"muse-ember-1.0"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"refusal","refusal":"I'm sorry, but I can't help with that request."}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed"}}`,
			),
		}
		var combined strings.Builder
		for _, ev := range events {
			for _, out := range ConvertCodexResponseToClaude(ctx, "muse-ember-1.0", nil, nil, ev, &param) {
				combined.Write(out)
			}
		}
		got := combined.String()
		count := strings.Count(got, refusalText)
		Expect(count).To(
			BeEquivalentTo(1),
			"done-only stream refusal count = %d, want 1:\n%s",
			count,
			got,
		)
	})

	It("empty_refusal_delta_does_not_suppress_done_fallback", func() {
		var param any
		events := [][]byte{
			[]byte(
				`data: {"type":"response.created","response":{"id":"resp_1","model":"muse-ember-1.0"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[]}}`,
			),
			[]byte(
				`data: {"type":"response.refusal.delta","output_index":0,"item_id":"msg_1","delta":""}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"refusal","refusal":"I'm sorry, but I can't help with that request."}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed"}}`,
			),
		}
		var combined strings.Builder
		for _, ev := range events {
			for _, out := range ConvertCodexResponseToClaude(ctx, "muse-ember-1.0", nil, nil, ev, &param) {
				combined.Write(out)
			}
		}
		got := combined.String()
		count := strings.Count(got, refusalText)
		Expect(count).To(
			BeEquivalentTo(1),
			"empty-delta fallback refusal count = %d, want 1:\n%s",
			count,
			got,
		)
	})

	It("nonstream_refusal", func() {
		raw := []byte(
			`{"type":"response.completed","response":{"id":"resp_1","model":"muse-ember-1.0","status":"completed","output":[{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"refusal","refusal":"I'm sorry, but I can't help with that request."}]}]}}`,
		)
		out := ConvertCodexResponseToClaudeNonStream(ctx, "muse-ember-1.0", nil, nil, raw, nil)
		got := ojson.GetBytesNoCopy(out, "content.0.text").String()
		Expect(
			got,
		).To(Equal(refusalText), "nonstream text = %q, want %q; body=%s", got, refusalText, out)
	})
})
