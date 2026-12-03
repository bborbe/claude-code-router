// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_commentary_replay_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"context"

	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The internal commentary marker is an implementation contract between the
// Codex-to-Claude response translator and the Claude-to-Codex request
// translator. It must never be forwarded to an upstream as a signature.
const testCommentaryMarkerSignature = codexCommentarySignatureMarker

var _ = Describe("codex commentary replay", func() {
	It("non-stream commentary carries the internal marker", func() {
		raw := []byte(
			`{"type":"response.completed","response":{"id":"resp_1","object":"response","status":"completed","model":"gpt-5","output":[
			{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"COMMENTARY_SENTINEL"}]},
			{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"FINAL_SENTINEL"}]}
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
		Expect(content[0].Get("type").String()).To(Equal("thinking"),
			"commentary should be a thinking block, got %s", content[0].Raw)
		Expect(content[0].Get("thinking").String()).To(Equal("COMMENTARY_SENTINEL"),
			"commentary should be a thinking block, got %s", content[0].Raw)
		Expect(content[0].Get("signature").String()).To(Equal(testCommentaryMarkerSignature),
			"commentary thinking block signature should be the internal marker")
		Expect(content[1].Get("type").String()).To(Equal("text"),
			"final_answer should be a text block, got %s", content[1].Raw)
		Expect(content[1].Get("text").String()).To(Equal("FINAL_SENTINEL"),
			"final_answer should be a text block, got %s", content[1].Raw)
	})

	It("stream commentary carries the internal marker", func() {
		chunks := [][]byte{
			[]byte(`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5"}}`),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"commentary"}}`,
			),
			[]byte(`data: {"type":"response.content_part.added","part":{"type":"output_text"}}`),
			[]byte(`data: {"type":"response.output_text.delta","delta":"COMMENTARY_SENTINEL"}`),
			[]byte(
				`data: {"type":"response.content_part.done","part":{"type":"output_text","text":"COMMENTARY_SENTINEL"}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"COMMENTARY_SENTINEL"}]}}`,
			),
			[]byte(
				`data: {"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"final_answer"}}`,
			),
			[]byte(`data: {"type":"response.output_text.delta","delta":"FINAL_SENTINEL"}`),
			[]byte(
				`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"FINAL_SENTINEL"}]}}`,
			),
			[]byte(
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`,
			),
		}
		got := collectCodexClaudeBlocks(chunks)
		Expect(got.thinking).To(Equal([]string{"COMMENTARY_SENTINEL"}),
			"commentary should be one thinking block")
		Expect(got.signatures).To(Equal([]string{testCommentaryMarkerSignature}),
			"commentary should carry exactly the internal marker signature")
		Expect(got.text).To(Equal([]string{"FINAL_SENTINEL"}),
			"final_answer should be the only text block")
	})

	Context("ConvertClaudeRequestToCodex commentary marker", func() {
		It("restores a commentary message", func() {
			payload := []byte(`{"model":"gpt-6.1-sol","max_tokens":128,"messages":[
				{"role":"user","content":"First turn"},
				{"role":"assistant","content":[
					{"type":"thinking","thinking":"COMMENTARY_SENTINEL","signature":"` + testCommentaryMarkerSignature + `"},
					{"type":"text","text":"FINAL_SENTINEL"}
				]},
				{"role":"user","content":"Next turn"}
			]}`)

			for _, stream := range []bool{false, true} {
				result, errConvert := ConvertClaudeRequestToCodex("gpt-6.1-sol", payload, stream)
				Expect(errConvert).NotTo(HaveOccurred(), "stream=%v: conversion error", stream)
				Expect(string(result)).NotTo(ContainSubstring(testCommentaryMarkerSignature),
					"stream=%v: internal marker leaked into upstream request", stream)
				inputs := ojson.GetBytesNoCopy(result, "input").Array()
				Expect(inputs).To(HaveLen(4), "stream=%v: want 4 input items: %s", stream, result)
				commentary := inputs[1]
				Expect(commentary.Get("type").String()).To(Equal("message"),
					"stream=%v: second input should be an assistant commentary message, got %s", stream, commentary.Raw)
				Expect(commentary.Get("role").String()).To(Equal("assistant"),
					"stream=%v: second input should be an assistant commentary message, got %s", stream, commentary.Raw)
				Expect(commentary.Get("phase").String()).To(Equal("commentary"),
					"stream=%v: second input should be an assistant commentary message, got %s", stream, commentary.Raw)
				Expect(commentary.Get("content.0.type").String()).To(Equal("output_text"),
					"stream=%v: commentary content type", stream)
				Expect(commentary.Get("content.0.text").String()).To(Equal("COMMENTARY_SENTINEL"),
					"stream=%v: commentary text", stream)
				Expect(inputs[0].Get("phase").Exists()).To(BeFalse(),
					"stream=%v: user messages must not carry phase: %s", stream, result)
				Expect(inputs[3].Get("phase").Exists()).To(BeFalse(),
					"stream=%v: user messages must not carry phase: %s", stream, result)
				final := inputs[2]
				Expect(final.Get("type").String()).To(Equal("message"),
					"stream=%v: third input should be a final_answer assistant message, got %s", stream, final.Raw)
				Expect(final.Get("role").String()).To(Equal("assistant"),
					"stream=%v: third input should be a final_answer assistant message, got %s", stream, final.Raw)
				Expect(final.Get("phase").String()).To(Equal("final_answer"),
					"stream=%v: third input should be a final_answer assistant message, got %s", stream, final.Raw)
				Expect(final.Get("content.0.text").String()).To(Equal("FINAL_SENTINEL"),
					"stream=%v: final text", stream)
				for _, item := range inputs {
					Expect(item.Get("type").String()).NotTo(Equal("reasoning"),
						"stream=%v: commentary must not become a reasoning item: %s", stream, result)
				}
			}
		})

		It("before tool_use survives the tool round trip", func() {
			payload := []byte(`{"model":"gpt-6.1-sol","messages":[
				{"role":"user","content":"First turn"},
				{"role":"assistant","content":[
					{"type":"thinking","thinking":"COMMENTARY_SENTINEL","signature":"` + testCommentaryMarkerSignature + `"},
					{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}
				]},
				{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]}
			]}`)

			result, errConvert := ConvertClaudeRequestToCodex("gpt-6.1-sol", payload, false)
			Expect(errConvert).NotTo(HaveOccurred())
			Expect(string(result)).NotTo(ContainSubstring(testCommentaryMarkerSignature),
				"internal marker leaked into upstream request: %s", result)
			inputs := ojson.GetBytesNoCopy(result, "input").Array()
			Expect(inputs).To(HaveLen(4), "want 4 input items: %s", result)
			Expect(inputs[1].Get("phase").String()).To(Equal("commentary"),
				"commentary message missing before tool call: %s", result)
			Expect(inputs[1].Get("content.0.text").String()).To(Equal("COMMENTARY_SENTINEL"),
				"commentary message missing before tool call: %s", result)
			Expect(inputs[2].Get("type").String()).To(Equal("function_call"),
				"third input should be function_call, got %s", inputs[2].Raw)
			Expect(inputs[3].Get("type").String()).To(Equal("function_call_output"),
				"fourth input should be function_call_output, got %s", inputs[3].Raw)
		})

		It("round-trips from a response", func() {
			raw := []byte(
				`{"type":"response.completed","response":{"id":"resp_1","object":"response","status":"completed","model":"gpt-5","output":[
			{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"COMMENTARY_SENTINEL"}]},
			{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"FINAL_SENTINEL"}]}
		],"usage":{"input_tokens":1,"output_tokens":1}}}`,
			)
			var param any
			claudeResponse := ConvertCodexResponseToClaudeNonStream(
				context.Background(),
				"",
				[]byte(`{"messages":[]}`),
				nil,
				raw,
				&param,
			)
			content := ojson.GetBytesNoCopy(claudeResponse, "content").Raw

			replay := []byte(
				`{"model":"gpt-6.1-sol","messages":[{"role":"user","content":"First turn"},{"role":"assistant","content":` + content + `},{"role":"user","content":"Next turn"}]}`,
			)
			result, errConvert := ConvertClaudeRequestToCodex("gpt-6.1-sol", replay, false)
			Expect(errConvert).NotTo(HaveOccurred())
			Expect(string(result)).To(ContainSubstring("COMMENTARY_SENTINEL"),
				"round trip lost assistant history: %s", result)
			Expect(string(result)).To(ContainSubstring("FINAL_SENTINEL"),
				"round trip lost assistant history: %s", result)
			Expect(string(result)).NotTo(ContainSubstring(testCommentaryMarkerSignature),
				"internal marker leaked into upstream request: %s", result)
			inputs := ojson.GetBytesNoCopy(result, "input").Array()
			Expect(inputs).To(HaveLen(4), "want 4 input items: %s", result)
			Expect(inputs[1].Get("phase").String()).To(Equal("commentary"),
				"round trip lost commentary phase: %s", inputs[1].Raw)
			Expect(inputs[2].Get("phase").String()).To(Equal("final_answer"),
				"round trip lost final_answer phase: %s", inputs[2].Raw)
		})
	})

	Describe("ConvertClaudeRequestToCodex assistant text phase inference", func() {
		It("plain assistant string and array text close with final_answer", func() {
			payload := []byte(`{"model":"gpt-6.2-sol","max_tokens":128,"messages":[
				{"role":"user","content":"Turn 1"},
				{"role":"assistant","content":"String reply"},
				{"role":"user","content":"Turn 2"},
				{"role":"assistant","content":[{"type":"text","text":"Array reply"}]},
				{"role":"user","content":"Turn 3"}
			]}`)
			result, errConvert := ConvertClaudeRequestToCodex("gpt-6.2-sol", payload, false)
			Expect(errConvert).NotTo(HaveOccurred())
			inputs := ojson.GetBytesNoCopy(result, "input").Array()
			Expect(inputs).To(HaveLen(5), "want 5 input items: %s", result)
			for _, idx := range []int{0, 2, 4} {
				Expect(inputs[idx].Get("phase").Exists()).To(BeFalse(),
					"user input[%d] must not carry phase: %s", idx, inputs[idx].Raw)
			}
			for _, idx := range []int{1, 3} {
				Expect(inputs[idx].Get("phase").String()).To(Equal("final_answer"),
					"assistant input[%d].phase want final_answer: %s", idx, inputs[idx].Raw)
			}
		})

		It("preamble text before tool_use reasoning or commentary uses commentary phase", func() {
			sig := validCodexReasoningSignature()
			payload := []byte(`{"model":"gpt-6.2-astra","messages":[
			{"role":"user","content":"Check repo"},
			{"role":"assistant","content":[
				{"type":"text","text":"Before reasoning"},
				{"type":"thinking","thinking":"r","signature":"` + sig + `"},
				{"type":"text","text":"Before commentary"},
				{"type":"thinking","thinking":"Relayed commentary","signature":"` + testCommentaryMarkerSignature + `"},
				{"type":"text","text":"Before tool"},
				{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"pwd"}},
				{"type":"text","text":"Closing text"}
			]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]}
		]}`)
			result, errConvert := ConvertClaudeRequestToCodex("gpt-6.2-astra", payload, false)
			Expect(errConvert).NotTo(HaveOccurred())
			inputs := ojson.GetBytesNoCopy(result, "input").Array()
			// user, msg(Before reasoning), reasoning, msg(Before commentary), msg(Relayed commentary), msg(Before tool), function_call, msg(Closing text), function_call_output
			Expect(inputs).To(HaveLen(9), "want 9 input items: %s", result)
			wantPhases := map[int]string{
				1: "commentary",
				3: "commentary",
				4: "commentary",
				5: "commentary",
				7: "final_answer",
			}
			for idx, want := range wantPhases {
				Expect(inputs[idx].Get("phase").String()).To(Equal(want),
					"input[%d].phase: %s", idx, inputs[idx].Raw)
			}
		})

		It("trailing dropped foreign thinking does not demote final_answer", func() {
			payload := []byte(`{"model":"gpt-6.2-sol","messages":[
			{"role":"user","content":"Hi"},
			{"role":"assistant","content":[
				{"type":"text","text":"Done"},
				{"type":"thinking","thinking":"claude thought","signature":"EqoBCkgIARABGAIqQ"}
			]},
			{"role":"user","content":"Next"}
		]}`)
			result, errConvert := ConvertClaudeRequestToCodex("gpt-6.2-sol", payload, false)
			Expect(errConvert).NotTo(HaveOccurred())
			inputs := ojson.GetBytesNoCopy(result, "input").Array()
			Expect(inputs).To(HaveLen(3), "want 3 input items: %s", result)
			Expect(inputs[1].Get("phase").String()).To(Equal("final_answer"),
				"assistant input[1].phase: %s", inputs[1].Raw)
		})

		It(
			"no-output tool_search_tool_result and unknown tool_reference do not demote final_answer",
			func() {
				payload := []byte(`{"model":"gpt-6.2-sol","messages":[
			{"role":"user","content":"Hi"},
			{"role":"assistant","content":[
				{"type":"text","text":"Done"},
				{"type":"tool_search_tool_result","tool_use_id":"srvtoolu_1","content":{"type":"tool_search_tool_search_result","tool_references":[]}},
				{"type":"tool_reference","tool_name":"UnknownDeferredTool"}
			]}
		]}`)
				result, errConvert := ConvertClaudeRequestToCodex("gpt-6.2-sol", payload, false)
				Expect(errConvert).NotTo(HaveOccurred())
				inputs := ojson.GetBytesNoCopy(result, "input").Array()
				Expect(inputs).To(HaveLen(2), "want 2 input items: %s", result)
				Expect(inputs[1].Get("phase").String()).To(Equal("final_answer"),
					"assistant input[1].phase: %s", inputs[1].Raw)
			},
		)

		It("consecutive split assistant messages demote earlier text to commentary", func() {
			payload := []byte(`{"model":"gpt-6.2-sol","messages":[
			{"role":"user","content":"Run checks"},
			{"role":"assistant","content":[{"type":"text","text":"Let me check first."}]},
			{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]},
			{"role":"assistant","content":[{"type":"text","text":"Part one"}]},
			{"role":"assistant","content":[{"type":"text","text":"Final part"}]},
			{"role":"assistant","content":[{"type":"thinking","thinking":"foreign","signature":"EqoBCkgIARABGAIqQ"}]},
			{"role":"user","content":"Thanks"}
		]}`)
			result, errConvert := ConvertClaudeRequestToCodex("gpt-6.2-sol", payload, false)
			Expect(errConvert).NotTo(HaveOccurred())
			inputs := ojson.GetBytesNoCopy(result, "input").Array()
			// user, commentary("Let me check first."), function_call, function_call_output, commentary("Part one"), final_answer("Final part"), user
			Expect(inputs).To(HaveLen(7), "want 7 input items: %s", result)
			Expect(inputs[1].Get("phase").String()).To(Equal("commentary"),
				"split preamble input[1].phase: %s", inputs[1].Raw)
			Expect(inputs[4].Get("phase").String()).To(Equal("commentary"),
				"split first text input[4].phase: %s", inputs[4].Raw)
			Expect(inputs[5].Get("phase").String()).To(Equal("final_answer"),
				"split closing text input[5].phase: %s", inputs[5].Raw)
		})

		It(
			"non-GPT responses targets do not receive inferred phase while GPT and aliases do",
			func() {
				payload := []byte(`{"model":"placeholder","messages":[
			{"role":"user","content":"Hi"},
			{"role":"assistant","content":[{"type":"text","text":"Answer"}]},
			{"role":"user","content":"Next"}
		]}`)
				for _, tc := range []struct {
					name string
					fn   func() ([]byte, error)
				}{
					{
						name: "codex grok",
						fn:   func() ([]byte, error) { return ConvertClaudeRequestToCodex("grok-4.5", payload, false) },
					},
					{
						name: "codex meta muse",
						fn:   func() ([]byte, error) { return ConvertClaudeRequestToCodex("muse-spark-1.3", payload, false) },
					},
					{
						name: "codex kimi",
						fn:   func() ([]byte, error) { return ConvertClaudeRequestToCodex("kimi-k2.5", payload, false) },
					},
					{
						name: "generic responses unknown model",
						fn:   func() ([]byte, error) { return ConvertClaudeRequestToResponses("my-unknown-model", payload, false) },
					},
				} {
					result, errConvert := tc.fn()
					Expect(errConvert).NotTo(HaveOccurred(), "%s conversion error", tc.name)
					inputs := ojson.GetBytesNoCopy(result, "input").Array()
					Expect(inputs[1].Get("phase").Exists()).To(BeFalse(),
						"%s must not receive inferred assistant phase: %s", tc.name, inputs[1].Raw)
				}
				for _, tc := range []struct {
					name string
					fn   func() ([]byte, error)
				}{
					{
						name: "codex gpt",
						fn:   func() ([]byte, error) { return ConvertClaudeRequestToCodex("gpt-6.2-sol", payload, false) },
					},
					{
						name: "responses gpt",
						fn:   func() ([]byte, error) { return ConvertClaudeRequestToResponses("gpt-6.2-sol", payload, false) },
					},
					{
						name: "codex unmapped deployment alias",
						fn:   func() ([]byte, error) { return ConvertClaudeRequestToCodex("my-deployment", payload, false) },
					},
				} {
					result, errConvert := tc.fn()
					Expect(errConvert).NotTo(HaveOccurred(), "%s conversion error", tc.name)
					inputs := ojson.GetBytesNoCopy(result, "input").Array()
					Expect(inputs[1].Get("phase").String()).To(Equal("final_answer"),
						"%s assistant phase: %s", tc.name, inputs[1].Raw)
				}
			},
		)
	})

	It("compat replay restores commentary text, not reasoning", func() {
		payload := []byte(
			`{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"COMMENTARY_SENTINEL","signature":"` + testCommentaryMarkerSignature + `"}]}]}`,
		)

		result, errConvert := ConvertClaudeRequestToCodexWithCompat("deepseek-v4", payload, false)
		Expect(errConvert).NotTo(HaveOccurred())
		Expect(string(result)).NotTo(ContainSubstring(testCommentaryMarkerSignature),
			"internal marker leaked into upstream request: %s", result)
		inputs := ojson.GetBytesNoCopy(result, "input").Array()
		Expect(inputs).To(HaveLen(1), "want 1 input item: %s", result)
		Expect(inputs[0].Get("type").String()).To(Equal("message"),
			"compat replay should restore a commentary message, got %s", inputs[0].Raw)
		Expect(inputs[0].Get("phase").String()).To(Equal("commentary"),
			"compat replay should restore a commentary message, got %s", inputs[0].Raw)
		Expect(inputs[0].Get("content.0.text").String()).To(Equal("COMMENTARY_SENTINEL"),
			"compat replay should restore a commentary message, got %s", inputs[0].Raw)
	})
})
