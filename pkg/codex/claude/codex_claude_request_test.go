// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/translator/codex/claude/codex_claude_request_test.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package claude

import (
	"fmt"
	"strings"
	"testing"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/ojson"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/claude-code-router/pkg/codex/internal/util"
)

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Max Output Tokens", func() {
		tests := []struct {
			name  string
			input string
			want  string
		}{
			{"no limit", `{}`, ""},
			{"max_tokens", `{"max_tokens":1024}`, "1024"},
			{"max_output_tokens fallback", `{"max_output_tokens":2048}`, "2048"},
			{"max_tokens takes precedence", `{"max_tokens":1024,"max_output_tokens":2048}`, "1024"},
			{"zero takes precedence", `{"max_tokens":0,"max_output_tokens":2048}`, "0"},
			{"string ignored", `{"max_tokens":"1024"}`, ""},
			{"null ignored", `{"max_tokens":null}`, ""},
			{"boolean ignored", `{"max_tokens":true}`, ""},
			{"object ignored", `{"max_tokens":{}}`, ""},
			{
				"invalid primary does not use fallback",
				`{"max_tokens":"1024","max_output_tokens":2048}`,
				"",
			},
			{
				"null primary does not use fallback",
				`{"max_tokens":null,"max_output_tokens":2048}`,
				"",
			},
			{"invalid fallback ignored", `{"max_output_tokens":"2048"}`, ""},
		}
		for _, tt := range tests {
			It(tt.name, func() {
				out, errConvert := ConvertClaudeRequestToCodex(
					"codex-test",
					[]byte(tt.input),
					false,
				)
				Expect(errConvert).NotTo(HaveOccurred())
				Expect(
					ojson.GetBytesNoCopy(out, "max_output_tokens").Raw,
				).To(Equal(tt.want), "max_output_tokens = %q, want %q; output=%s", ojson.GetBytesNoCopy(out, "max_output_tokens").Raw, tt.want, out)
				Expect(
					ojson.GetBytesNoCopy(out, "max_tokens").Exists(),
				).To(BeFalse(), "max_tokens should not be forwarded; output=%s", out)
			})
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Defaults Missing Tool Input To Empty Object", func() {
		input := []byte(
			`{"model":"test-model","messages":[{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"get_time"}]}]}`,
		)

		out, errConvert := ConvertClaudeRequestToCodex("test-model", input, false)
		Expect(errConvert).NotTo(HaveOccurred())

		functionCall := ojson.GetBytesNoCopy(out, `input.#(type=="function_call")`)
		arguments := functionCall.Get("arguments")
		Expect(
			arguments.Type,
		).To(Equal(ojson.String), "function_call.arguments type = %v, want string; item=%s", arguments.Type, functionCall.Raw)
		Expect(
			arguments.String(),
		).To(Equal("{}"), "function_call.arguments = %q, want %q; item=%s", arguments.String(), "{}", functionCall.Raw)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("System Message Scenarios", func() {
		tests := []struct {
			name             string
			inputJSON        string
			wantHasDeveloper bool
			wantTexts        []string
		}{
			{
				name: "No system field",
				inputJSON: `{
				"model": "claude-3-opus",
				"messages": [{"role": "user", "content": "hello"}]
			}`,
				wantHasDeveloper: false,
			},
			{
				name: "Empty string system field",
				inputJSON: `{
				"model": "claude-3-opus",
				"system": "",
				"messages": [{"role": "user", "content": "hello"}]
			}`,
				wantHasDeveloper: false,
			},
			{
				name: "String system field",
				inputJSON: `{
				"model": "claude-3-opus",
				"system": "Be helpful",
				"messages": [{"role": "user", "content": "hello"}]
			}`,
				wantHasDeveloper: true,
				wantTexts:        []string{"Be helpful"},
			},
			{
				name: "Message system role does not become developer",
				inputJSON: `{
				"model": "claude-3-opus",
				"messages": [
					{"role": "system", "content": "Follow the project instructions"},
					{"role": "user", "content": "hello"}
				]
			}`,
				wantHasDeveloper: false,
			},
			{
				name: "Array system field with filtered billing header",
				inputJSON: `{
				"model": "claude-3-opus",
				"system": [
					{"type": "text", "text": "x-anthropic-billing-header: tenant-123"},
					{"type": "text", "text": "Block 1"},
					{"type": "text", "text": "Block 2"}
				],
				"messages": [{"role": "user", "content": "hello"}]
			}`,
				wantHasDeveloper: true,
				wantTexts:        []string{"Block 1", "Block 2"},
			},
		}

		for _, tt := range tests {
			It(tt.name, func() {
				result, _ := ConvertClaudeRequestToCodex("test-model", []byte(tt.inputJSON), false)
				resultJSON := util.ParseGJSONBytesNoCopy(result)
				inputs := resultJSON.Get("input").Array()

				hasDeveloper := len(inputs) > 0 && inputs[0].Get("role").String() == "developer"
				Expect(
					hasDeveloper,
				).To(Equal(tt.wantHasDeveloper), "got hasDeveloper = %v, want %v. Output: %s", hasDeveloper, tt.wantHasDeveloper, resultJSON.Get("input").Raw)

				if !tt.wantHasDeveloper {
					return
				}

				content := inputs[0].Get("content").Array()
				Expect(
					content,
				).To(HaveLen(len(tt.wantTexts)), "got %d system content items, want %d. Content: %s", len(content), len(tt.wantTexts), inputs[0].Get("content").Raw)

				for i, wantText := range tt.wantTexts {
					Expect(
						content[i].Get("type").String(),
					).To(Equal("input_text"), "content[%d] type = %q, want %q", i, content[i].Get("type").String(), "input_text")
					Expect(
						content[i].Get("text").String(),
					).To(Equal(wantText), "content[%d] text = %q, want %q", i, content[i].Get("text").String(), wantText)
				}
			})
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Message System Role Wraps As User Reminder", func() {
		inputJSON := `{
		"model": "claude-3-opus",
		"system": [{"type": "text", "text": "Top-level rules"}],
		"messages": [
			{"role": "user", "content": "hello"},
			{"role": "system", "content": "Follow the project instructions"},
			{"role": "assistant", "content": [{"type": "text", "text": "ok"}]},
			{"role": "system", "content": [{"type": "text", "text": "Use the current repo"}]}
		]
	}`

		result, _ := ConvertClaudeRequestToCodex("test-model", []byte(inputJSON), false)
		inputs := ojson.GetBytesNoCopy(result, "input").Array()
		Expect(
			inputs,
		).To(HaveLen(5), "got %d input items, want 5: %s", len(inputs), ojson.GetBytesNoCopy(result, "input").Raw)

		Expect(inputs[0].Get("role").String()).To(Equal("developer"))
		Expect(inputs[2].Get("role").String()).To(Equal("user"))
		Expect(
			inputs[2].Get("content.0.text").String(),
		).To(Equal("<system-reminder>\nFollow the project instructions\n</system-reminder>"))
		Expect(inputs[4].Get("role").String()).To(Equal("user"))
		Expect(
			inputs[4].Get("content.0.text").String(),
		).To(Equal("<system-reminder>\nUse the current repo\n</system-reminder>"))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Preserves Tool Adjacency With Intervening System Message", func() {
		inputJSON := `{
		"model": "gpt-5.4",
		"messages": [
			{"role": "user", "content": [{"type": "text", "text": "Execute tools"}]},
			{
				"role": "assistant",
				"content": [
					{"type": "tool_use", "id": "call_1", "name": "tool_one", "input": {"a": 1}},
					{"type": "tool_use", "id": "call_2", "name": "tool_two", "input": {"b": 2}}
				]
			},
			{"role": "system", "content": "Context update between tool call and tool result"},
			{
				"role": "user",
				"content": [
					{"type": "tool_result", "tool_use_id": "call_2", "content": "result 2"},
					{"type": "tool_result", "tool_use_id": "call_1", "content": "result 1"},
					{"type": "text", "text": "Now summarize"}
				]
			}
		]
	}`

		result, _ := ConvertClaudeRequestToCodex("gpt-5.4", []byte(inputJSON), false)
		inputs := ojson.GetBytesNoCopy(result, "input").Array()

		// Expected item types:
		// 0: message (role: user, "Execute tools")
		// 1: function_call (call_id: call_1)
		// 2: function_call (call_id: call_2)
		// 3: function_call_output (call_id: call_1)
		// 4: function_call_output (call_id: call_2)
		// 5: message (role: user, text: <system-reminder>...)
		// 6: message (role: user, text: Now summarize)
		types := make([]string, 0, len(inputs))
		for _, item := range inputs {
			types = append(types, item.Get("type").String())
		}
		wantTypes := []string{
			"message",
			"function_call",
			"function_call",
			"function_call_output",
			"function_call_output",
			"message",
			"message",
		}
		Expect(
			fmt.Sprintf("%v", types),
		).To(Equal(fmt.Sprintf("%v", wantTypes)), "unexpected types: got %v, want %v", types, wantTypes)

		Expect(
			inputs[3].Get("call_id").String(),
		).To(Equal("call_1"), "expected output 0 to respond to call_1, got %q", inputs[3].Get("call_id").String())
		Expect(
			inputs[4].Get("call_id").String(),
		).To(Equal("call_2"), "expected output 1 to respond to call_2, got %q", inputs[4].Get("call_id").String())
		Expect(
			inputs[5].Get("content.0.text").String(),
		).To(Equal("<system-reminder>\nContext update between tool call and tool result\n</system-reminder>"), "unexpected system reminder content: %q", inputs[5].Get("content.0.text").String())
		Expect(
			inputs[6].Get("content.0.text").String(),
		).To(Equal("Now summarize"), "unexpected user summary content: %q", inputs[6].Get("content.0.text").String())
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Parallel Tool Calls", func() {
		tests := []struct {
			name                  string
			inputJSON             string
			wantParallelToolCalls bool
		}{
			{
				name: "Default to true when tool_choice.disable_parallel_tool_use is absent",
				inputJSON: `{
				"model": "claude-3-opus",
				"messages": [{"role": "user", "content": "hello"}]
			}`,
				wantParallelToolCalls: true,
			},
			{
				name: "Disable parallel tool calls when client opts out",
				inputJSON: `{
				"model": "claude-3-opus",
				"tool_choice": {"disable_parallel_tool_use": true},
				"messages": [{"role": "user", "content": "hello"}]
			}`,
				wantParallelToolCalls: false,
			},
			{
				name: "Keep parallel tool calls enabled when client explicitly allows them",
				inputJSON: `{
				"model": "claude-3-opus",
				"tool_choice": {"disable_parallel_tool_use": false},
				"messages": [{"role": "user", "content": "hello"}]
			}`,
				wantParallelToolCalls: true,
			},
		}

		for _, tt := range tests {
			It(tt.name, func() {
				result, _ := ConvertClaudeRequestToCodex("test-model", []byte(tt.inputJSON), false)
				resultJSON := util.ParseGJSONBytesNoCopy(result)

				Expect(
					resultJSON.Get("parallel_tool_calls").Bool(),
				).To(Equal(tt.wantParallelToolCalls), "parallel_tool_calls = %v, want %v. Output: %s", resultJSON.Get("parallel_tool_calls").Bool(), tt.wantParallelToolCalls, string(result))
			})
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Service Tier", func() {
		tests := []struct {
			name            string
			serviceTierJSON string
			speedJSON       string
			want            string
			wantExists      bool
		}{
			{
				name:            "Priority passes through",
				serviceTierJSON: `"priority"`,
				want:            "priority",
				wantExists:      true,
			},
			{
				name:            "Fast tier normalizes to priority",
				serviceTierJSON: `"fast"`,
				want:            "priority",
				wantExists:      true,
			},
			{
				name:            "Unsupported tier is omitted",
				serviceTierJSON: `"default"`,
			},
			{
				name:            "Non-string tier is omitted",
				serviceTierJSON: `true`,
			},
			{
				name:       "Fast speed maps to priority",
				speedJSON:  `"fast"`,
				want:       "priority",
				wantExists: true,
			},
			{
				name:      "Standard speed is omitted",
				speedJSON: `"standard"`,
			},
			{
				name:      "Non-string speed is omitted",
				speedJSON: `true`,
			},
			{
				name:            "Fast speed overrides unsupported Anthropic tier",
				serviceTierJSON: `"auto"`,
				speedJSON:       `"fast"`,
				want:            "priority",
				wantExists:      true,
			},
		}

		for _, tt := range tests {
			It(tt.name, func() {
				inputDoc := ojson.NewDocString(`{
				"model": "gpt-5.4",
				"messages": [{"role": "user", "content": "Reply with OK"}]
			}`)
				if tt.serviceTierJSON != "" {
					_ = inputDoc.SetRawBytes("service_tier", []byte(tt.serviceTierJSON))
				}
				if tt.speedJSON != "" {
					_ = inputDoc.SetRawBytes("speed", []byte(tt.speedJSON))
				}
				inputJSON := inputDoc.Bytes()

				result, _ := ConvertClaudeRequestToCodex("gpt-5.4", inputJSON, false)
				serviceTierResult := ojson.GetBytesNoCopy(result, "service_tier")
				Expect(
					serviceTierResult.Exists(),
				).To(Equal(tt.wantExists), "service_tier exists = %v, want %v. Output: %s", serviceTierResult.Exists(), tt.wantExists, string(result))
				if !tt.wantExists {
					return
				}
				Expect(
					serviceTierResult.String(),
				).To(Equal(tt.want), "service_tier = %q, want %q. Output: %s", serviceTierResult.String(), tt.want, string(result))
			})
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Shorten Long Tool Use IDs", func() {
		longID := "toolu_" + strings.Repeat("a", 62)
		Expect(
			len(longID) <= 64,
		).To(BeFalse(), "test setup error: longID length = %d, want > 64", len(longID))

		inputJSON := `{
		"model": "claude-3-opus",
		"messages": [
			{"role": "user", "content": [{"type":"text","text":"run pwd"}]},
			{"role": "assistant", "content": [
				{"type":"tool_use","id":"` + longID + `","name":"Bash","input":{"cmd":"pwd"}}
			]},
			{"role": "user", "content": [
				{"type":"tool_result","tool_use_id":"` + longID + `","content":"ok"}
			]}
		]
	}`

		result, _ := ConvertClaudeRequestToCodex("test-model", []byte(inputJSON), false)
		inputs := ojson.GetBytesNoCopy(result, "input").Array()

		var callID string
		var outputCallID string
		for _, item := range inputs {
			switch item.Get("type").String() {
			case "function_call":
				callID = item.Get("call_id").String()
			case "function_call_output":
				outputCallID = item.Get("call_id").String()
			}
		}

		Expect(callID).NotTo(Equal(""), "missing function_call item. Output: %s", string(result))
		Expect(
			outputCallID,
		).NotTo(Equal(""), "missing function_call_output item. Output: %s", string(result))
		Expect(
			callID,
		).To(Equal(outputCallID), "call_id mismatch: function_call=%q function_call_output=%q. Output: %s", callID, outputCallID, string(result))
		Expect(
			len(callID),
		).To(BeNumerically("<=", 64), "call_id length = %d, want <= 64: %q", len(callID), callID)
		Expect(callID).NotTo(Equal(longID), "long call_id was not shortened: %q", callID)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Tool Choice Mode Mapping", func() {
		tests := []struct {
			name                string
			claudeToolChoice    string
			wantCodexToolChoice string
		}{
			{
				name:                "Any requires at least one tool",
				claudeToolChoice:    `{"type":"any"}`,
				wantCodexToolChoice: "required",
			},
			{
				name:                "None disables tools",
				claudeToolChoice:    `{"type":"none"}`,
				wantCodexToolChoice: "none",
			},
			{
				name:                "Auto stays auto",
				claudeToolChoice:    `{"type":"auto"}`,
				wantCodexToolChoice: "auto",
			},
		}

		for _, tt := range tests {
			It(tt.name, func() {
				inputJSON := `{
				"model": "claude-3-opus",
				"tools": [
					{"name": "lookup", "description": "Lookup", "input_schema": {"type":"object","properties":{}}}
				],
				"tool_choice": ` + tt.claudeToolChoice + `,
				"messages": [{"role": "user", "content": "hello"}]
			}`

				result, _ := ConvertClaudeRequestToCodex("test-model", []byte(inputJSON), false)
				resultJSON := util.ParseGJSONBytesNoCopy(result)

				Expect(
					resultJSON.Get("tool_choice").String(),
				).To(Equal(tt.wantCodexToolChoice), "tool_choice = %q, want %q. Output: %s", resultJSON.Get("tool_choice").String(), tt.wantCodexToolChoice, string(result))
			})
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Tool Choice Specific Function Uses Converted Name", func() {
		longName := "mcp__server_with_a_very_long_name_that_exceeds_sixty_four_characters__search"
		inputJSON := `{
		"model": "claude-3-opus",
		"tools": [
			{"name": "` + longName + `", "description": "Search", "input_schema": {"type":"object","properties":{}}}
		],
		"tool_choice": {"type":"tool","name":"` + longName + `"},
		"messages": [{"role": "user", "content": "hello"}]
	}`

		result, _ := ConvertClaudeRequestToCodex("test-model", []byte(inputJSON), false)
		resultJSON := util.ParseGJSONBytesNoCopy(result)

		Expect(
			resultJSON.Get("tool_choice.type").String(),
		).To(Equal("function"), "tool_choice.type = %q, want function. Output: %s", resultJSON.Get("tool_choice.type").String(), string(result))
		toolName := resultJSON.Get("tools.0.name").String()
		choiceName := resultJSON.Get("tool_choice.name").String()
		Expect(
			choiceName,
		).To(Equal(toolName), "tool_choice.name = %q, want converted tool name %q. Output: %s", choiceName, toolName, string(result))
		Expect(
			choiceName,
		).NotTo(Equal(longName), "tool_choice.name should use shortened Codex tool name. Output: %s", string(result))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Web Search Sources Include", func() {
		tests := []struct {
			name        string
			tools       string
			wantSources bool
		}{
			{name: "no tools"},
			{name: "empty tools", tools: `[]`},
			{
				name:  "ordinary function",
				tools: `[{"name":"lookup","input_schema":{"type":"object"}}]`,
			},
			{
				name:  "same name function",
				tools: `[{"name":"web_search","input_schema":{"type":"object"}}]`,
			},
			{
				name:  "unsupported type",
				tools: `[{"type":"web_search_20990101","name":"web_search"}]`,
			},
			{
				name:        "20250305",
				tools:       `[{"type":"web_search_20250305","name":"web_search"}]`,
				wantSources: true,
			},
			{
				name:        "20260209",
				tools:       `[{"type":"web_search_20260209","name":"web_search"}]`,
				wantSources: true,
			},
			{
				name:        "custom name",
				tools:       `[{"type":"web_search_20250305","name":"browser_search"}]`,
				wantSources: true,
			},
			{name: "nameless search", tools: `[{"type":"web_search_20250305"}]`, wantSources: true},
			{
				name:        "multiple searches and function",
				tools:       `[{"type":"web_search_20250305","name":"search_one"},{"type":"web_search_20260209","name":"search_two"},{"name":"lookup","input_schema":{"type":"object"}}]`,
				wantSources: true,
			},
		}
		for _, tt := range tests {
			It(tt.name, func() {
				for _, stream := range []bool{false, true} {
					inputJSON := `{"model":"claude-opus-4-7","messages":[{"role":"user","content":"hello"}]`
					if tt.tools != "" {
						inputJSON += `,"tools":` + tt.tools
					}
					inputJSON += `}`
					result, _ := ConvertClaudeRequestToCodex(
						"test-model",
						[]byte(inputJSON),
						stream,
					)
					wantInclude := `["reasoning.encrypted_content"]`
					if tt.wantSources {
						wantInclude = `["reasoning.encrypted_content","web_search_call.action.sources"]`
					}
					Expect(
						ojson.GetBytesNoCopy(result, "include").Raw,
					).To(Equal(wantInclude), "stream=%v: include = %s, want %s", stream, ojson.GetBytesNoCopy(result, "include").Raw, wantInclude)
				}
			})
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Web Search Tool Mapping", func() {
		inputJSON := `{
		"model": "claude-3-opus",
		"tools": [
			{
				"type": "web_search_20260209",
				"name": "web_search",
				"allowed_domains": ["example.com"],
				"blocked_domains": ["blocked.example"],
				"user_location": {
					"type": "approximate",
					"city": "Beijing",
					"country": "CN",
					"timezone": "Asia/Shanghai"
				}
			}
		],
		"tool_choice": {"type":"tool","name":"web_search"},
		"messages": [{"role": "user", "content": "hello"}]
	}`

		result, _ := ConvertClaudeRequestToCodex("test-model", []byte(inputJSON), false)
		resultJSON := util.ParseGJSONBytesNoCopy(result)

		Expect(
			resultJSON.Get("tools.0.type").String(),
		).To(Equal("web_search"), "tools.0.type = %q, want web_search. Output: %s", resultJSON.Get("tools.0.type").String(), string(result))
		Expect(
			resultJSON.Get("tools.0.filters.allowed_domains.0").String(),
		).To(Equal("example.com"), "tools.0.filters.allowed_domains.0 = %q, want example.com. Output: %s", resultJSON.Get("tools.0.filters.allowed_domains.0").String(), string(result))
		Expect(
			resultJSON.Get("tools.0.blocked_domains").Exists(),
		).To(BeFalse(), "tools.0.blocked_domains should not be forwarded to Codex. Output: %s", string(result))
		Expect(
			resultJSON.Get("tools.0.user_location.city").String(),
		).To(Equal("Beijing"), "tools.0.user_location.city = %q, want Beijing. Output: %s", resultJSON.Get("tools.0.user_location.city").String(), string(result))
		Expect(
			resultJSON.Get("tool_choice.type").String(),
		).To(Equal("web_search"), "tool_choice.type = %q, want web_search. Output: %s", resultJSON.Get("tool_choice.type").String(), string(result))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Web Search Tool Choice Uses Declared Typed Tool Name", func() {
		inputJSON := `{
		"model": "claude-opus-4-7",
		"tools": [
			{"type": "web_search_20250305", "name": "browser_search"},
			{"name": "web_search", "description": "Local search", "input_schema": {"type":"object","properties":{}}}
		],
		"tool_choice": {"type":"tool","name":"web_search"},
		"messages": [{"role": "user", "content": "hello"}]
	}`

		result, _ := ConvertClaudeRequestToCodex("test-model", []byte(inputJSON), false)
		resultJSON := util.ParseGJSONBytesNoCopy(result)

		Expect(
			resultJSON.Get("tool_choice.type").String(),
		).To(Equal("function"), "tool_choice.type = %q, want function. Output: %s", resultJSON.Get("tool_choice.type").String(), string(result))
		Expect(
			resultJSON.Get("tool_choice.name").String(),
		).To(Equal("web_search"), "tool_choice.name = %q, want web_search. Output: %s", resultJSON.Get("tool_choice.name").String(), string(result))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Assistant Thinking Signature To Reasoning Item", func() {
		signature := validCodexReasoningSignature()
		inputJSON := `{
		"model": "claude-3-opus",
		"messages": [
			{
				"role": "assistant",
				"content": [
					{
						"type": "thinking",
						"thinking": "visible summary must not be replayed",
						"signature": "` + signature + `"
					},
					{
						"type": "text",
						"text": "visible answer"
					}
				]
			},
			{
				"role": "user",
				"content": "continue"
			}
		]
	}`

		result, _ := ConvertClaudeRequestToCodex("test-model", []byte(inputJSON), false)
		resultJSON := util.ParseGJSONBytesNoCopy(result)
		inputs := resultJSON.Get("input").Array()
		Expect(
			inputs,
		).To(HaveLen(3), "got %d input items, want 3. Output: %s", len(inputs), string(result))

		reasoning := inputs[0]
		Expect(
			reasoning.Get("type").String(),
		).To(Equal("reasoning"), "first input type = %q, want reasoning. Output: %s", reasoning.Get("type").String(), string(result))
		Expect(reasoning.Get("encrypted_content").String()).To(Equal(signature))
		Expect(reasoning.Get("summary").Raw).To(Equal("[]"))
		Expect(reasoning.Get("content").Raw).To(Equal("null"))

		assistantMessage := inputs[1]
		Expect(
			assistantMessage.Get("role").String(),
		).To(Equal("assistant"), "second input role = %q, want assistant. Output: %s", assistantMessage.Get("role").String(), string(result))
		Expect(assistantMessage.Get("content.0.type").String()).To(Equal("output_text"))
		Expect(assistantMessage.Get("content.0.text").String()).To(Equal("visible answer"))
		Expect(
			string(result),
		).NotTo(ContainSubstring("visible summary must not be replayed"), "thinking text should not be replayed into Codex input. Output: %s", string(result))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Preserves Base64 PDFDocument Content", func() {
		inputJSON := `{
		"messages": [{
			"role": "user",
			"content": [
				{"type": "text", "text": "before"},
				{"type": "document", "source": {"type": "base64", "media_type": "application/pdf", "data": "JVBERi0xLjQK"}},
				{"type": "text", "text": "after"}
			]
		}]
	}`

		result, _ := ConvertClaudeRequestToCodex("gpt-5.6-sol", []byte(inputJSON), false)
		content := ojson.GetBytesNoCopy(result, "input.0.content").Array()
		Expect(
			content,
		).To(HaveLen(3), "got %d content items, want 3. Output: %s", len(content), result)

		wantTypes := []string{"input_text", "input_file", "input_text"}
		for i, wantType := range wantTypes {
			Expect(
				content[i].Get("type").String(),
			).To(Equal(wantType), "content[%d].type = %q, want %q. Output: %s", i, content[i].Get("type").String(), wantType, result)
		}
		Expect(content[0].Get("text").String()).To(Equal("before"))
		Expect(
			content[1].Get("file_data").String(),
		).To(Equal("data:application/pdf;base64,JVBERi0xLjQK"))
		Expect(content[1].Get("filename").String()).To(Equal("document.pdf"))
		Expect(content[2].Get("text").String()).To(Equal("after"))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Preserves Content Order Across Tool And Reasoning Items", func() {
		signature := validCodexReasoningSignature()
		inputJSON := `{
		"system": "system rules",
		"messages": [
			{"role":"assistant","content":[
				{"type":"text","text":"before reasoning"},
				{"type":"thinking","signature":"` + signature + `"},
				{"type":"text","text":"before tool"},
				{"type":"tool_use","id":"toolu_1","name":"lookup","input":{"query":"test"}},
				{"type":"text","text":"after tool"}
			]},
			{"role":"user","content":[
				{"type":"tool_result","tool_use_id":"toolu_1","content":[
					{"type":"text","text":"tool output"},
					{"type":"image","source":{"media_type":"image/png","data":"aW1hZ2U="}}
				]},
				{"type":"text","text":"continue"}
			]}
		],
		"tools": [{"name":"lookup","input_schema":{"type":"object"}}]
	}`

		result, _ := ConvertClaudeRequestToCodex("gpt-5.4", []byte(inputJSON), false)
		inputs := ojson.GetBytesNoCopy(result, "input").Array()
		Expect(inputs).To(HaveLen(8), "got %d input items, want 8. Output: %s", len(inputs), result)

		wantTypes := []string{
			"message",
			"message",
			"reasoning",
			"message",
			"function_call",
			"message",
			"function_call_output",
			"message",
		}
		for i := 0; i < len(wantTypes); i++ {
			Expect(
				inputs[i].Get("type").String(),
			).To(Equal(wantTypes[i]), "input[%d].type = %q, want %q. Output: %s", i, inputs[i].Get("type").String(), wantTypes[i], result)
		}

		Expect(inputs[1].Get("content.0.text").String()).To(Equal("before reasoning"))
		Expect(inputs[3].Get("content.0.text").String()).To(Equal("before tool"))
		Expect(inputs[5].Get("content.0.text").String()).To(Equal("after tool"))
		Expect(inputs[6].Get("output.0.type").String()).To(Equal("input_text"))
		Expect(
			inputs[6].Get("output.1.image_url").String(),
		).To(Equal("data:image/png;base64,aW1hZ2U="))
		Expect(inputs[7].Get("content.0.text").String()).To(Equal("continue"))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Assistant Grok Signature To Reasoning Item", func() {
		signature := "HmlYdr2aCAqCYP/m9mr8PS6KOsdMs72FGDigmydR+Jsmuv8KX97yWPlbOwmXJgWn0CbHaCacdQD3+n5EvpgLfPNmafS3kdICBjRuDf4bzHy7uBiUhNVhqPtp/ee1y9q4imPE4LYgD1VZ4J+bp9mTeqA1+nC9Oue58CiNEMV9SVaGenCD+aBnVuSTzQhD32Y+68i6HLJW0Dx6ifaRfb8hxYtA/sPM+/FTvAMW11nRho5a2BBSkpnzfqqAz/e/vGJ77/bygpXM823QA9wL9i0X"
		payload := []byte(
			`{"model":"grok-4.5","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"summary","signature":""},{"type":"text","text":"answer"}]},{"role":"user","content":"next"}]}`,
		)
		payload, _ = ojson.SetBytes(payload, "messages.0.content.0.signature", signature)

		out, _ := ConvertClaudeRequestToCodex("grok-4.5", payload, false)
		reasoning := ojson.GetBytesNoCopy(out, "input.0")
		Expect(
			reasoning.Get("type").String(),
		).To(Equal("reasoning"), "input.0 type = %q, want reasoning; output=%s", reasoning.Get("type").String(), out)
		Expect(reasoning.Get("encrypted_content").String()).To(Equal(signature))
	})
})

func testMetaClaudeSignature() string {
	// Shape-valid synthetic Meta envelope; no captured value is embedded.
	signature := "Q-PaDgE"
	for len(signature) < 1426 {
		signature += "A"
	}
	return signature
}

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Assistant Meta Signature To Reasoning Item", func() {
		signature := testMetaClaudeSignature()
		payload := []byte(
			`{"model":"muse-spark-1.3","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"summary","signature":""},{"type":"text","text":"answer"}]},{"role":"user","content":"next"}]}`,
		)
		payload, _ = ojson.SetBytes(payload, "messages.0.content.0.signature", signature)

		out, _ := ConvertClaudeRequestToCodex("muse-spark-1.3", payload, false)
		reasoning := ojson.GetBytesNoCopy(out, "input.0")
		Expect(
			reasoning.Get("type").String(),
		).To(Equal("reasoning"), "input.0 type = %q, want reasoning; output=%s", reasoning.Get("type").String(), out)
		Expect(reasoning.Get("encrypted_content").String()).To(Equal(signature))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Ignores Meta Signature For Non Meta Targets", func() {
		signature := testMetaClaudeSignature()
		payload := []byte(
			`{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"summary","signature":""},{"type":"text","text":"answer"}]},{"role":"user","content":"next"}]}`,
		)
		payload, _ = ojson.SetBytes(payload, "messages.0.content.0.signature", signature)

		for _, modelName := range []string{"gpt-5.4", "claude-sonnet-4-6", "grok-4.5"} {
			It(modelName, func() {
				out, _ := ConvertClaudeRequestToCodex(modelName, payload, false)
				Expect(
					countRequestInputItemsByType(out, "reasoning"),
				).To(Equal(0), "got %d reasoning items for non-Meta target, want 0; output=%s", countRequestInputItemsByType(out, "reasoning"), out)
			})
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Assistant Routed Meta Signature To Reasoning Item", func() {
		// OpenRouter serves Meta Muse models and appends a dot-delimited
		// alphanumeric suffix to the native envelope; the full value must replay
		// verbatim.
		signature := testMetaClaudeSignature() + "." + strings.Repeat("Ab3", 23)[:67]
		payload := []byte(
			`{"model":"meta/muse-wonder","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"summary","signature":""},{"type":"text","text":"answer"}]},{"role":"user","content":"next"}]}`,
		)
		payload, _ = ojson.SetBytes(payload, "messages.0.content.0.signature", signature)

		out, _ := ConvertClaudeRequestToCodex("meta/muse-wonder", payload, false)
		reasoning := ojson.GetBytesNoCopy(out, "input.0")
		Expect(
			reasoning.Get("type").String(),
		).To(Equal("reasoning"), "input.0 type = %q, want reasoning; output=%s", reasoning.Get("type").String(), out)
		Expect(reasoning.Get("encrypted_content").String()).To(Equal(signature))

		out, _ = ConvertClaudeRequestToCodex("gpt-5.4", payload, false)
		Expect(
			countRequestInputItemsByType(out, "reasoning"),
		).To(Equal(0), "got %d reasoning items for non-Meta target, want 0; output=%s", countRequestInputItemsByType(out, "reasoning"), out)

		// A foreign GPT signature must not be replayed when the target is a Meta Muse model.
		gptPayload := []byte(
			`{"model":"muse-spark-1.3","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"summary","signature":""},{"type":"text","text":"answer"}]},{"role":"user","content":"next"}]}`,
		)
		gptPayload, _ = ojson.SetBytes(
			gptPayload,
			"messages.0.content.0.signature",
			validCodexReasoningSignature(),
		)
		out, _ = ConvertClaudeRequestToCodex("muse-spark-1.3", gptPayload, false)
		Expect(
			countRequestInputItemsByType(out, "reasoning"),
		).To(Equal(0), "got %d reasoning items for GPT signature on Meta target, want 0; output=%s", countRequestInputItemsByType(out, "reasoning"), out)

		// When modelName is an unmapped upstream deployment alias, the client-requested
		// Meta Muse model in the payload preserves Meta signatures.
		aliasOut, _ := ConvertClaudeRequestToCodex("deployment-123", payload, false)
		Expect(
			countRequestInputItemsByType(aliasOut, "reasoning"),
		).To(Equal(1), "got %d reasoning items for aliased Meta target, want 1; output=%s", countRequestInputItemsByType(aliasOut, "reasoning"), aliasOut)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Resolves Replay Target Model Once Per Request", func() {
		if raceDetectorEnabled {
			Skip("allocation budgets are not meaningful with race detector instrumentation")
		}

		const thinkingBlocks = 64
		var body strings.Builder
		body.WriteString(`{"messages":[{"role":"assistant","content":[`)
		for i := 0; i < thinkingBlocks; i++ {
			if i > 0 {
				body.WriteByte(',')
			}
			body.WriteString(`{"type":"thinking","thinking":"step","signature":"x"}`)
		}
		body.WriteString(`,{"type":"text","text":"done"}]}],"model":"MY-DEPLOYMENT"}`)
		payload := []byte(body.String())

		mappedAllocs := testing.AllocsPerRun(20, func() {
			_, _ = ConvertClaudeRequestToCodex("gpt-5", payload, false)
		})
		unmappedAllocs := testing.AllocsPerRun(20, func() {
			_, _ = ConvertClaudeRequestToCodex("my-deployment", payload, false)
		})

		extraAllocs := unmappedAllocs - mappedAllocs
		Expect(
			extraAllocs,
		).To(BeNumerically("<=", 4), "unmapped model allocated %v more times than mapped model across %d thinking blocks (unmapped=%v, mapped=%v); expected O(1) target model resolution per request", extraAllocs, thinkingBlocks, unmappedAllocs, mappedAllocs)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Ignores Grok Signature For Non Grok Targets", func() {
		signature := "HmlYdr2aCAqCYP/m9mr8PS6KOsdMs72FGDigmydR+Jsmuv8KX97yWPlbOwmXJgWn0CbHaCacdQD3+n5EvpgLfPNmafS3kdICBjRuDf4bzHy7uBiUhNVhqPtp/ee1y9q4imPE4LYgD1VZ4J+bp9mTeqA1+nC9Oue58CiNEMV9SVaGenCD+aBnVuSTzQhD32Y+68i6HLJW0Dx6ifaRfb8hxYtA/sPM+/FTvAMW11nRho5a2BBSkpnzfqqAz/e/vGJ77/bygpXM823QA9wL9i0X"
		payload := []byte(
			`{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"summary","signature":""},{"type":"text","text":"answer"}]},{"role":"user","content":"next"}]}`,
		)
		payload, _ = ojson.SetBytes(payload, "messages.0.content.0.signature", signature)

		for _, modelName := range []string{"gpt-5.4", "claude-sonnet-4-6"} {
			It(modelName, func() {
				out, _ := ConvertClaudeRequestToCodex(modelName, payload, false)
				Expect(
					countRequestInputItemsByType(out, "reasoning"),
				).To(Equal(0), "got %d reasoning items for non-Grok target, want 0; output=%s", countRequestInputItemsByType(out, "reasoning"), out)
			})
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Ignores Non Codex Thinking Signatures", func() {
		tests := []struct {
			name      string
			inputJSON string
		}{
			{
				name: "Ignore user thinking even with Codex-shaped signature",
				inputJSON: `{
				"model": "claude-3-opus",
				"messages": [
					{
						"role": "user",
						"content": [
							{
								"type": "thinking",
								"thinking": "user supplied thinking",
								"signature": "` + validCodexReasoningSignature() + `"
							},
							{
								"type": "text",
								"text": "hello"
							}
						]
					}
				]
			}`,
			},
			{
				name: "Ignore Anthropic native signature",
				inputJSON: `{
				"model": "claude-3-opus",
				"messages": [
					{
						"role": "assistant",
						"content": [
							{
								"type": "thinking",
								"thinking": "anthropic thinking",
								"signature": "Eo8Canthropic-state"
							},
							{
								"type": "text",
								"text": "visible answer"
							}
						]
					}
				]
			}`,
			},
		}

		for _, tt := range tests {
			It(tt.name, func() {
				result, _ := ConvertClaudeRequestToCodex("test-model", []byte(tt.inputJSON), false)
				Expect(
					countRequestInputItemsByType(result, "reasoning"),
				).To(Equal(0), "got %d reasoning items, want 0. Output: %s", countRequestInputItemsByType(result, "reasoning"), string(result))
			})
		}
	})
})

func countRequestInputItemsByType(result []byte, itemType string) int {
	count := 0
	ojson.GetBytesNoCopy(result, "input").ForEach(func(_, item ojson.Result) bool {
		if item.Get("type").String() == itemType {
			count++
		}
		return true
	})
	return count
}

func validCodexReasoningSignature() string {
	raw := make([]byte, 1+8+16+16+32)
	raw[0] = 0x80
	raw[8] = 1
	return base64.URLEncoding.EncodeToString(raw)
}

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Output Config Format", func() {
		It("Valid json_schema format", func() {
			payload := []byte(`{
			"model": "gpt-5.4",
			"max_tokens": 128,
			"messages": [
				{"role": "user", "content": "Return an object with one string field named answer."}
			],
			"output_config": {
				"format": {
					"type": "json_schema",
					"schema": {
						"type": "object",
						"properties": {
							"answer": {"type": "string"}
						},
						"required": ["answer"],
						"additionalProperties": false
					}
				}
			}
		}`)

			translated, _ := ConvertClaudeRequestToCodex("gpt-5.4", payload, false)
			root := util.ParseGJSONBytesNoCopy(translated)

			Expect(
				root.Get("text.format").Exists(),
			).To(BeTrue(), "expected text.format in translated payload, got: %s", translated)
			Expect(root.Get("text.format.type").String()).To(Equal("json_schema"))
			Expect(root.Get("text.format.name").String()).To(Equal("cli_proxy_structured_output"))
			Expect(root.Get("text.format.strict").Bool()).To(BeTrue())
			Expect(
				root.Get("text.format.schema.properties.answer.type").String(),
			).To(Equal("string"))
		})

		It("Valid json_schema format with custom name and strict false", func() {
			payload := []byte(`{
			"model": "gpt-5.4",
			"messages": [
				{"role": "user", "content": "hello"}
			],
			"output_config": {
				"format": {
					"type": "json_schema",
					"name": "custom_schema",
					"strict": false,
					"schema": {
						"type": "object"
					}
				}
			}
		}`)

			translated, _ := ConvertClaudeRequestToCodex("gpt-5.4", payload, false)
			root := util.ParseGJSONBytesNoCopy(translated)

			Expect(root.Get("text.format.name").String()).To(Equal("custom_schema"))
			Expect(root.Get("text.format.strict").Bool()).To(BeFalse())
		})

		It("No output_config.format", func() {
			payload := []byte(`{
			"model": "gpt-5.4",
			"messages": [
				{"role": "user", "content": "hello"}
			]
		}`)

			translated, _ := ConvertClaudeRequestToCodex("gpt-5.4", payload, false)
			root := util.ParseGJSONBytesNoCopy(translated)
			Expect(
				root.Get("text.format").Exists(),
			).To(BeFalse(), "expected no text.format in translated payload, got: %s", translated)
		})

		It("output_config with effort only", func() {
			payload := []byte(`{
			"model": "gpt-5.4",
			"output_config": {"effort": "high"},
			"messages": [
				{"role": "user", "content": "hello"}
			]
		}`)

			translated, _ := ConvertClaudeRequestToCodex("gpt-5.4", payload, false)
			root := util.ParseGJSONBytesNoCopy(translated)
			Expect(
				root.Get("text.format").Exists(),
			).To(BeFalse(), "expected no text.format in translated payload, got: %s", translated)
			Expect(root.Get("reasoning.effort").String()).To(Equal("high"))
		})

		It("json_schema with optional property downgrades strict", func() {
			payload := []byte(`{
			"model": "gpt-5.4",
			"messages": [
				{"role": "user", "content": "hello"}
			],
			"output_config": {
				"format": {
					"type": "json_schema",
					"name": "cli_proxy_structured_output",
					"strict": true,
					"schema": {
						"type": "object",
						"properties": {
							"answer": {"type": "string"},
							"impossible": {"type": "string"}
						},
						"required": ["answer"],
						"additionalProperties": false
					}
				}
			}
		}`)

			translated, _ := ConvertClaudeRequestToCodex("gpt-5.4", payload, false)
			root := util.ParseGJSONBytesNoCopy(translated)
			Expect(
				root.Get("text.format.strict").Bool(),
			).To(BeFalse(), "expected text.format.strict to be false for non-strict-compatible schema, got %v (%s)", root.Get("text.format.strict").Bool(), translated)
			Expect(root.Get("text.format.name").String()).To(Equal("cli_proxy_structured_output"))
		})

		It("json_schema fully required keeps strict", func() {
			payload := []byte(`{
			"model": "gpt-5.4",
			"messages": [
				{"role": "user", "content": "hello"}
			],
			"output_config": {
				"format": {
					"type": "json_schema",
					"schema": {
						"type": "object",
						"properties": {
							"answer": {"type": "string"}
						},
						"required": ["answer"],
						"additionalProperties": false
					}
				}
			}
		}`)

			translated, _ := ConvertClaudeRequestToCodex("gpt-5.4", payload, false)
			root := util.ParseGJSONBytesNoCopy(translated)
			Expect(
				root.Get("text.format.strict").Bool(),
			).To(BeTrue(), "expected text.format.strict to stay true for strict-compatible schema, got %v (%s)", root.Get("text.format.strict").Bool(), translated)
		})
	})
})

var _ = Describe("NormalizeToolParameters", func() {
	It("Strips Nested Schema And Id", func() {
		input := `{
		"type": "object",
		"$schema": "http://json-schema.org/draft-07/schema#",
		"$id": "https://example.invalid/root",
		"properties": {
			"q": {
				"type": "string",
				"$schema": "http://json-schema.org/draft-07/schema#",
				"$id": "https://example.invalid/q"
			},
			"tags": {
				"type": "array",
				"items": {"type": "string", "$id": "https://example.invalid/tag"}
			},
			"mode": {
				"anyOf": [
					{"type": "string", "$schema": "http://json-schema.org/draft-07/schema#"},
					{"type": "null"}
				]
			},
			"refField": {
				"$ref": "#/$defs/hint"
			}
		},
		"$defs": {
			"hint": {"type": "string", "$id": "https://example.invalid/hint"}
		},
		"required": ["q"]
	}`

		got := normalizeToolParameters(input)
		parsed := ojson.Parse(got)

		Expect(
			parsed.Get("$schema").Exists(),
		).To(BeFalse(), "expected root $schema to be removed, got %v", parsed.Get("$schema").Raw)
		Expect(
			parsed.Get("$id").Exists(),
		).To(BeFalse(), "expected root $id to be removed, got %v", parsed.Get("$id").Raw)
		Expect(
			parsed.Get("properties.q.$schema").Exists(),
		).To(BeFalse(), "expected properties.q.$schema to be removed, got %v", parsed.Get("properties.q.$schema").Raw)
		Expect(
			parsed.Get("properties.q.$id").Exists(),
		).To(BeFalse(), "expected properties.q.$id to be removed, got %v", parsed.Get("properties.q.$id").Raw)
		Expect(
			parsed.Get("properties.tags.items.$id").Exists(),
		).To(BeFalse(), "expected properties.tags.items.$id to be removed, got %v", parsed.Get("properties.tags.items.$id").Raw)
		Expect(
			parsed.Get("properties.mode.anyOf.0.$schema").Exists(),
		).To(BeFalse(), "expected properties.mode.anyOf.0.$schema to be removed, got %v", parsed.Get("properties.mode.anyOf.0.$schema").Raw)
		Expect(
			parsed.Get("$defs.hint.$id").Exists(),
		).To(BeFalse(), "expected $defs.hint.$id to be removed, got %v", parsed.Get("$defs.hint.$id").Raw)
		Expect(
			parsed.Get("properties.refField.$ref").String(),
		).To(Equal("#/$defs/hint"), "expected $ref to be preserved, got %v", parsed.Get("properties.refField.$ref").Raw)
		Expect(
			parsed.Get("properties.q.type").String(),
		).To(Equal("string"), "expected properties.q.type to be 'string', got %v", parsed.Get("properties.q.type").Raw)
	})
})

var _ = Describe("NormalizeToolParameters", func() {
	It("Preserves Property Names And Literal Data", func() {
		input := `{
		"type": "object",
		"properties": {
			"$schema": {
				"type": "string",
				"$schema": "http://json-schema.org/draft-07/schema#",
				"$id": "https://example.invalid/sub-schema"
			},
			"$id": {
				"type": "string"
			},
			"config": {
				"type": "object",
				"default": {
					"$id": "default-id-123"
				}
			}
		}
	}`

		got := normalizeToolParameters(input)
		parsed := ojson.Parse(got)

		Expect(
			parsed.Get("properties.$schema").Exists(),
		).To(BeTrue(), "expected property named '$schema' to be preserved")
		Expect(
			parsed.Get("properties.$schema.$schema").Exists(),
		).To(BeFalse(), "expected properties.$schema.$schema dialect keyword to be removed")
		Expect(
			parsed.Get("properties.$schema.$id").Exists(),
		).To(BeFalse(), "expected properties.$schema.$id dialect keyword to be removed")
		Expect(
			parsed.Get("properties.$id").Exists(),
		).To(BeTrue(), "expected property named '$id' to be preserved")
		Expect(parsed.Get("properties.config.default.$id").String()).To(Equal("default-id-123"))

		// Test empty / null / invalid fallback
		Expect(normalizeToolParameters("")).To(Equal(`{"type":"object","properties":{}}`))
		Expect(normalizeToolParameters("null")).To(Equal(`{"type":"object","properties":{}}`))

		// Test array union type preservation (e.g. ["object", "null"])
		unionInput := `{"type": ["object", "null"]}`
		unionGot := normalizeToolParameters(unionInput)
		unionParsed := ojson.Parse(unionGot)
		typeArr := unionParsed.Get("type").Array()
		Expect(
			len(typeArr) != 2 || typeArr[0].String() != "object" || typeArr[1].String() != "null",
		).To(BeFalse(), "expected union type array to be preserved, got %s", unionParsed.Get("type").Raw)
		Expect(
			unionParsed.Get("properties").Exists(),
		).To(BeTrue(), "expected properties to be added when object is part of union type")
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Strips Nested Tool Schema Meta", func() {
		inputJSON := `{
		"model": "gpt-5",
		"messages": [{"role": "user", "content": "hi"}],
		"tools": [{
			"name": "lookup",
			"description": "Lookup",
			"input_schema": {
				"type": "object",
				"$schema": "http://json-schema.org/draft-07/schema#",
				"properties": {
					"q": {
						"type": "string",
						"$schema": "http://json-schema.org/draft-07/schema#",
						"$id": "https://example.invalid/q"
					},
					"tags": {
						"type": "array",
						"items": {"type": "string", "$id": "https://example.invalid/tag"}
					},
					"mode": {
						"anyOf": [
							{"type": "string", "$schema": "http://json-schema.org/draft-07/schema#"},
							{"type": "null"}
						]
					}
				},
				"$defs": {
					"hint": {"type": "string", "$id": "https://example.invalid/hint"}
				},
				"required": ["q"]
			}
		}]
	}`

		translated, _ := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
		tools := ojson.GetBytesNoCopy(translated, "tools").Array()
		Expect(tools).NotTo(BeEmpty(), "expected tools in translated payload, got: %s", translated)
		params := tools[0].Get("parameters")
		Expect(
			params.Get("$schema").Exists(),
		).To(BeFalse(), "expected root parameters.$schema to be removed, got %v", params.Get("$schema").Raw)
		Expect(
			params.Get("properties.q.$schema").Exists(),
		).To(BeFalse(), "expected parameters.properties.q.$schema to be removed, got %v", params.Get("properties.q.$schema").Raw)
		Expect(
			params.Get("properties.q.$id").Exists(),
		).To(BeFalse(), "expected parameters.properties.q.$id to be removed, got %v", params.Get("properties.q.$id").Raw)
		Expect(
			params.Get("properties.tags.items.$id").Exists(),
		).To(BeFalse(), "expected parameters.properties.tags.items.$id to be removed, got %v", params.Get("properties.tags.items.$id").Raw)
		Expect(
			params.Get("properties.mode.anyOf.0.$schema").Exists(),
		).To(BeFalse(), "expected parameters.properties.mode.anyOf.0.$schema to be removed, got %v", params.Get("properties.mode.anyOf.0.$schema").Raw)
		Expect(
			params.Get("$defs.hint.$id").Exists(),
		).To(BeFalse(), "expected parameters.$defs.hint.$id to be removed, got %v", params.Get("$defs.hint.$id").Raw)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Strips Unsupported Unicode Property Escape Patterns", func() {
		inputJSON := `{
		"model": "gpt-5.6",
		"messages": [{"role": "user", "content": "hello"}],
		"tools": [{
			"name": "Artifact",
			"description": "Render an HTML file to an Artifact",
			"input_schema": {
				"type": "object",
				"properties": {
					"field": {
						"type": "string",
						"description": "field to replace",
						"pattern": "^(?!__.*__$)[^\\p{Cc}\\p{Cf}\\p{Zl}\\p{Zp}\"\\\\./[\\]]{1,200}$"
					},
					"asset_id": {
						"type": "string",
						"pattern": "^[0-9a-f]{32}$"
					},
					"lookahead_safe": {
						"type": "string",
						"pattern": "^(?!__.*__$).{1,200}$"
					},
					"literal_p": {
						"type": "string",
						"pattern": "^\\\\p{Cc}$"
					},
					"nested": {
						"type": "object",
						"properties": {
							"inner_field": {
								"type": "string",
								"pattern": "\\P{L}+"
							}
						}
					},
					"union_field": {
						"anyOf": [
							{
								"type": "string",
								"pattern": "\\p{N}+"
							},
							{
								"type": "null"
							}
						]
					}
				},
				"required": ["field"]
			}
		}]
	}`

		translated, _ := ConvertClaudeRequestToCodex("gpt-5.6", []byte(inputJSON), false)
		tools := ojson.GetBytesNoCopy(translated, "tools").Array()
		Expect(tools).NotTo(BeEmpty(), "expected tools in translated payload, got: %s", translated)
		params := tools[0].Get("parameters")

		// The \p{...} pattern on field must be removed to avoid Python re failure upstream
		Expect(
			params.Get("properties.field.pattern").Exists(),
		).To(BeFalse(), "expected properties.field.pattern to be removed, got %v", params.Get("properties.field.pattern").Raw)
		// Other attributes on field must be preserved
		Expect(params.Get("properties.field.type").String()).To(Equal("string"))
		Expect(params.Get("properties.field.description").String()).To(Equal("field to replace"))

		// Valid patterns without unescaped \p must be preserved
		Expect(params.Get("properties.asset_id.pattern").String()).To(Equal("^[0-9a-f]{32}$"))
		Expect(
			params.Get("properties.lookahead_safe.pattern").String(),
		).To(Equal("^(?!__.*__$).{1,200}$"))
		Expect(params.Get("properties.literal_p.pattern").String()).To(Equal("^\\\\p{Cc}$"))

		// Nested object with \P{L}+ must have its pattern removed
		Expect(
			params.Get("properties.nested.properties.inner_field.pattern").Exists(),
		).To(BeFalse(), "expected properties.nested.properties.inner_field.pattern to be removed, got %v", params.Get("properties.nested.properties.inner_field.pattern").Raw)
		Expect(
			params.Get("properties.nested.properties.inner_field.type").String(),
		).To(Equal("string"))

		// Union anyOf with \p{N}+ must have its pattern removed
		Expect(
			params.Get("properties.union_field.anyOf.0.pattern").Exists(),
		).To(BeFalse(), "expected union_field.anyOf.0.pattern to be removed, got %v", params.Get("properties.union_field.anyOf.0.pattern").Raw)

		// Required array must be preserved
		Expect(params.Get("required.0").String()).To(Equal("field"))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Strips Pattern Properties Incompatible Keys", func() {
		inputJSON := `{
		"model": "gpt-5.6",
		"messages": [{"role": "user", "content": "hello"}],
		"tools": [{
			"name": "pattern_tool",
			"input_schema": {
				"type": "object",
				"patternProperties": {
					"^\\\\p{L}+$": {
						"type": "string"
					},
					"^[a-z]+$": {
						"type": "number"
					}
				}
			}
		}]
	}`

		translated, _ := ConvertClaudeRequestToCodex("gpt-5.6", []byte(inputJSON), false)
		tools := ojson.GetBytesNoCopy(translated, "tools").Array()
		Expect(tools).NotTo(BeEmpty(), "expected tools in translated payload, got: %s", translated)
		params := tools[0].Get("parameters")

		patternProps := params.Get("patternProperties").Map()
		Expect(patternProps).NotTo(HaveKey(`^\p{L}+$`),
			"expected patternProperties key '^\\\\p{L}+$' to be removed, got: %s",
			params.Get("patternProperties").Raw,
		)
		Expect(patternProps).To(HaveKey(`^[a-z]+$`),
			"expected patternProperties key '^[a-z]+$' to be preserved, got: %s",
			params.Get("patternProperties").Raw,
		)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Mid Conversation Tool Additions", func() {
		longMCPTool := "mcp__very_long_server_name_for_testing__deliver_final_subagent_handback_report"
		inputJSON := `{
		"model": "gpt-6.1-sol",
		"tools": [
			{
				"name": "Read",
				"description": "Read a file",
				"input_schema": {"type": "object", "properties": {"path": {"type": "string"}}}
			},
			{
				"name": "deferred_lookup",
				"description": "Look up deferred notes",
				"defer_loading": true,
				"input_schema": {"type": "object", "properties": {"query": {"type": "string"}}, "required": ["query"]}
			}
		],
		"messages": [
			{"role": "user", "content": "Start task"},
			{
				"role": "system",
				"content": [
					{"type": "text", "text": "<system-reminder>SubagentHandback is now available</system-reminder>"},
					{
						"type": "tool_addition",
						"tool": {
							"type": "tool_definition",
							"definition": {
								"name": "SubagentHandback",
								"description": "Deliver subagent report",
								"input_schema": {
									"$schema": "https://json-schema.org/draft/2020-12/schema",
									"type": "object",
									"properties": {"summary": {"type": "string"}},
									"required": ["summary"]
								}
							}
						}
					},
					{
						"type": "tool_addition",
						"tool": {"type": "tool_reference", "name": "deferred_lookup"}
					},
					{
						"type": "tool_removal",
						"tool": {"type": "tool_reference", "name": "Read"}
					}
				]
			},
			{
				"role": "assistant",
				"content": [
					{"type": "tool_use", "id": "call_1", "name": "Read", "input": {"path": "README.md"}}
				]
			},
			{
				"role": "system",
				"content": [
					{
						"type": "tool_addition",
						"tool": {
							"type": "tool_definition",
							"definition": {
								"name": "` + longMCPTool + `",
								"description": "Long MCP handback tool",
								"input_schema": {"type": "object"}
							}
						}
					}
				]
			},
			{
				"role": "user",
				"content": [
					{"type": "tool_result", "tool_use_id": "call_1", "content": "file contents"},
					{"type": "text", "text": "Finish up"}
				]
			}
		]
	}`

		translated, err := ConvertClaudeRequestToCodex("gpt-6.1-sol", []byte(inputJSON), false)
		Expect(err).NotTo(HaveOccurred())

		// Top-level tools[] must include only non-deferred tools (Read) to preserve the prompt cache prefix.
		topTools := ojson.GetBytesNoCopy(translated, "tools").Array()
		Expect(
			topTools,
		).To(HaveLen(1), "expected 1 top-level tool, got %d: %s", len(topTools), ojson.GetBytesNoCopy(translated, "tools").Raw)
		Expect(
			topTools[0].Get("name").String(),
		).To(Equal("Read"), "unexpected top-level tool name: %q", topTools[0].Get("name").String())

		// Expected input items:
		// 0: message (user: "Start task")
		// 1: message (user: "<system-reminder>...")
		// 2: additional_tools (developer: SubagentHandback, deferred_lookup)
		// 3: function_call (call_1)
		// 4: function_call_output (call_1)
		// 5: additional_tools (developer: shortened longMCPTool, deferred after function_call_output)
		// 6: message (user: "Finish up")
		inputs := ojson.GetBytesNoCopy(translated, "input").Array()
		Expect(
			inputs,
		).To(HaveLen(7), "expected 7 input items, got %d: %s", len(inputs), ojson.GetBytesNoCopy(translated, "input").Raw)

		addTools1 := inputs[2]
		Expect(
			addTools1.Get("type").String(),
		).To(Equal("additional_tools"), "inputs[2].type = %q, want additional_tools: %s", addTools1.Get("type").String(), addTools1.Raw)
		Expect(
			addTools1.Get("role").String(),
		).To(Equal("developer"), "inputs[2].role = %q, want developer: %s", addTools1.Get("role").String(), addTools1.Raw)
		addTools1List := addTools1.Get("tools").Array()
		Expect(
			addTools1List,
		).To(HaveLen(2), "expected 2 tools in first additional_tools, got %d: %s", len(addTools1List), addTools1.Raw)
		Expect(
			addTools1List[0].Get("type").String() != "function" ||
				addTools1List[0].Get("name").String() != "SubagentHandback",
		).To(BeFalse(), "unexpected first additional tool: %s", addTools1List[0].Raw)
		Expect(
			addTools1List[0].Get("strict").Type,
		).To(Equal(ojson.False), "expected strict=false on SubagentHandback, got: %s", addTools1List[0].Raw)
		Expect(
			addTools1List[0].Get("input_schema").Exists() ||
				addTools1List[0].Get("parameters.$schema").Exists(),
		).To(BeFalse(), "expected input_schema and parameters.$schema to be stripped: %s", addTools1List[0].Raw)
		Expect(
			addTools1List[0].Get("parameters.properties.summary.type").String(),
		).To(Equal("string"), "expected normalized parameters on SubagentHandback, got: %s", addTools1List[0].Raw)
		Expect(
			addTools1List[1].Get("type").String() != "function" ||
				addTools1List[1].Get("name").String() != "deferred_lookup",
		).To(BeFalse(), "unexpected second additional tool (resolved tool_reference): %s", addTools1List[1].Raw)
		Expect(
			addTools1List[1].Get("defer_loading").Exists(),
		).To(BeFalse(), "expected defer_loading to be stripped on resolved tool_reference: %s", addTools1List[1].Raw)

		Expect(
			inputs[3].Get("type").String() != "function_call" ||
				inputs[4].Get("type").String() != "function_call_output",
		).To(BeFalse(), "expected function_call (3) followed by function_call_output (4), got %q and %q", inputs[3].Get("type").String(), inputs[4].Get("type").String())
		addTools2 := inputs[5]
		Expect(
			addTools2.Get("type").String(),
		).To(Equal("additional_tools"), "inputs[5].type = %q, want additional_tools: %s", addTools2.Get("type").String(), addTools2.Raw)
		shortLongName := addTools2.Get("tools.0.name").String()
		Expect(
			shortLongName == "" || shortLongName == longMCPTool || len(shortLongName) > 64,
		).To(BeFalse(), "expected shortened MCP tool name <= 64 chars, got %q (len=%d)", shortLongName, len(shortLongName))
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Tool Search Deferred Loading Preserves Prompt Cache Prefix", func() {
		beforeDiscoveryJSON := `{
		"model": "gpt-6-astra",
		"system": "You are Claude Code.",
		"tools": [
			{
				"name": "ToolSearch",
				"description": "Search deferred tools",
				"input_schema": {
					"type": "object",
					"properties": {
						"query": {"type": "string"},
						"max_results": {"type": "number"}
					},
					"required": ["query"]
				}
			},
			{
				"name": "Workflow",
				"description": "Run workflow",
				"input_schema": {"type": "object", "properties": {"name": {"type": "string"}}}
			},
			{
				"name": "DeferredToolPlaceholder",
				"description": "Placeholder for deferred tools",
				"defer_loading": true,
				"input_schema": {"type": "object", "properties": {}}
			},
			{
				"name": "Write",
				"description": "Write file",
				"input_schema": {"type": "object", "properties": {"path": {"type": "string"}}}
			}
		],
		"messages": [
			{"role": "user", "content": "Load WebSearch and WebFetch"},
			{
				"role": "assistant",
				"content": [
					{
						"type": "tool_use",
						"id": "toolu_search_1",
						"name": "ToolSearch",
						"input": {"query": "select:WebSearch,WebFetch", "max_results": 2}
					}
				]
			}
		]
	}`

		afterDiscoveryJSON := `{
		"model": "gpt-6-astra",
		"system": "You are Claude Code.",
		"tools": [
			{
				"name": "ToolSearch",
				"description": "Search deferred tools",
				"input_schema": {
					"type": "object",
					"properties": {
						"query": {"type": "string"},
						"max_results": {"type": "number"}
					},
					"required": ["query"]
				}
			},
			{
				"name": "WebFetch",
				"description": "Fetch a URL",
				"defer_loading": true,
				"input_schema": {
					"$schema": "https://json-schema.org/draft/2020-12/schema",
					"type": "object",
					"properties": {"url": {"type": "string"}},
					"required": ["url"]
				}
			},
			{
				"name": "WebSearch",
				"description": "Search the web",
				"defer_loading": true,
				"input_schema": {
					"$schema": "https://json-schema.org/draft/2020-12/schema",
					"type": "object",
					"properties": {"query": {"type": "string"}},
					"required": ["query"]
				}
			},
			{
				"name": "Workflow",
				"description": "Run workflow",
				"input_schema": {"type": "object", "properties": {"name": {"type": "string"}}}
			},
			{
				"name": "DeferredToolPlaceholder",
				"description": "Placeholder for deferred tools",
				"defer_loading": true,
				"input_schema": {"type": "object", "properties": {}}
			},
			{
				"name": "Write",
				"description": "Write file",
				"input_schema": {"type": "object", "properties": {"path": {"type": "string"}}}
			}
		],
		"messages": [
			{"role": "user", "content": "Load WebSearch and WebFetch"},
			{
				"role": "assistant",
				"content": [
					{
						"type": "tool_use",
						"id": "toolu_search_1",
						"name": "ToolSearch",
						"input": {"query": "select:WebSearch,WebFetch", "max_results": 2}
					}
				]
			},
			{
				"role": "user",
				"content": [
					{
						"type": "tool_result",
						"tool_use_id": "toolu_search_1",
						"content": [
							{"type": "tool_reference", "tool_name": "WebSearch"},
							{"type": "tool_reference", "tool_name": "WebFetch"},
							{"type": "tool_reference", "tool_name": "WebSearch"}
						]
					}
				]
			}
		]
	}`

		beforeOut, err := ConvertClaudeRequestToCodex(
			"gpt-6-astra",
			[]byte(beforeDiscoveryJSON),
			false,
		)
		Expect(err).NotTo(HaveOccurred())
		afterOut, err := ConvertClaudeRequestToCodex(
			"gpt-6-astra",
			[]byte(afterDiscoveryJSON),
			false,
		)
		Expect(err).NotTo(HaveOccurred())

		beforeToolsRaw := ojson.GetBytesNoCopy(beforeOut, "tools").Raw
		afterToolsRaw := ojson.GetBytesNoCopy(afterOut, "tools").Raw
		Expect(
			beforeToolsRaw,
		).To(Equal(afterToolsRaw), "top-level tools[] changed after ToolSearch discovery:\nbefore: %s\nafter:  %s", beforeToolsRaw, afterToolsRaw)

		topTools := ojson.GetBytesNoCopy(afterOut, "tools").Array()
		Expect(
			topTools,
		).To(HaveLen(3), "expected 3 non-deferred top-level tools (ToolSearch, Workflow, Write), got %d: %s", len(topTools), afterToolsRaw)
		wantTopNames := []string{"ToolSearch", "Workflow", "Write"}
		for i, wantName := range wantTopNames {
			Expect(
				topTools[i].Get("name").String(),
			).To(Equal(wantName), "topTools[%d].name = %q, want %q", i, topTools[i].Get("name").String(), wantName)
		}

		beforeInputs := ojson.GetBytesNoCopy(beforeOut, "input").Array()
		afterInputs := ojson.GetBytesNoCopy(afterOut, "input").Array()
		Expect(
			beforeInputs,
		).To(HaveLen(3), "expected 3 input items before discovery, got %d: %s", len(beforeInputs), ojson.GetBytesNoCopy(beforeOut, "input").Raw)
		Expect(
			afterInputs,
		).To(HaveLen(5), "expected 5 input items after discovery (developer, user, function_call, function_call_output, additional_tools), got %d: %s", len(afterInputs), ojson.GetBytesNoCopy(afterOut, "input").Raw)
		for i := 0; i < len(beforeInputs); i++ {
			Expect(
				beforeInputs[i].Raw,
			).To(Equal(afterInputs[i].Raw), "input[%d] prefix changed after discovery:\nbefore: %s\nafter:  %s", i, beforeInputs[i].Raw, afterInputs[i].Raw)
		}

		Expect(afterInputs[3].Get("type").String()).To(Equal("function_call_output"))
		addTools := afterInputs[4]
		Expect(
			addTools.Get("type").String(),
		).To(Equal("additional_tools"), "afterInputs[4].type = %q, want additional_tools: %s", addTools.Get("type").String(), addTools.Raw)
		Expect(
			addTools.Get("role").String(),
		).To(Equal("developer"), "afterInputs[4].role = %q, want developer: %s", addTools.Get("role").String(), addTools.Raw)
		discovered := addTools.Get("tools").Array()
		Expect(
			discovered,
		).To(HaveLen(2), "expected 2 deduplicated discovered tools in additional_tools, got %d: %s", len(discovered), addTools.Raw)
		Expect(discovered[0].Get("name").String()).To(Equal("WebSearch"))
		Expect(discovered[1].Get("name").String()).To(Equal("WebFetch"))
		for i, tool := range discovered {
			Expect(
				tool.Get("defer_loading").Exists(),
			).To(BeFalse(), "discovered[%d] still has defer_loading: %s", i, tool.Raw)
			Expect(
				tool.Get("input_schema").Exists() || tool.Get("parameters.$schema").Exists(),
			).To(BeFalse(), "discovered[%d] still has unnormalized schema fields: %s", i, tool.Raw)
			Expect(
				tool.Get("strict").Type,
			).To(Equal(ojson.False), "discovered[%d] expected strict=false: %s", i, tool.Raw)
		}
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Repeated Tool Search And Long MCPTool Mapping", func() {
		// Two >64-char MCP tools that collide under shortenNameIfNeeded ("mcp__shared-long-server_deliver_final_subagent_handback_report"):
		// eagerLongTool is non-deferred; deferredLongTool is deferred and inserted earlier in tools[] after discovery.
		eagerLongTool := "mcp__shared-long-server-11111111-2222-3333-4444-555555555555_deliver_final_subagent_handback_report"
		deferredLongTool := "mcp__shared-long-server-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee_deliver_final_subagent_handback_report"

		beforeJSON := fmt.Sprintf(`{
		"model": "gpt-6-astra",
		"tools": [
			{"name": "ToolSearch", "input_schema": {"type": "object"}},
			{"name": %q, "description": "Eager MCP tool", "input_schema": {"type": "object"}}
		],
		"messages": [
			{"role": "user", "content": "Search tools"}
		]
	}`, eagerLongTool)

		afterJSON := fmt.Sprintf(`{
		"model": "gpt-6-astra",
		"tools": [
			{"name": "ToolSearch", "input_schema": {"type": "object"}},
			{"name": %q, "description": "Deferred MCP tool inserted before eager tool", "defer_loading": true, "input_schema": {"type": "object"}},
			{"name": %q, "description": "Eager MCP tool", "input_schema": {"type": "object"}}
		],
		"messages": [
			{"role": "user", "content": "Search tools"},
			{
				"role": "assistant",
				"content": [
					{"type": "tool_use", "id": "call_ts_1", "name": "ToolSearch", "input": {"query": "action"}}
				]
			},
			{
				"role": "user",
				"content": [
					{
						"type": "tool_result",
						"tool_use_id": "call_ts_1",
						"content": [
							{"type": "tool_reference", "tool_name": %q}
						]
					}
				]
			},
			{
				"role": "assistant",
				"content": [
					{"type": "tool_use", "id": "call_ts_2", "name": "ToolSearch", "input": {"query": "action again"}},
					{"type": "tool_use", "id": "call_mcp_1", "name": %q, "input": {}}
				]
			},
			{
				"role": "user",
				"content": [
					{
						"type": "tool_result",
						"tool_use_id": "call_ts_2",
						"content": [
							{"type": "tool_reference", "tool_name": %q}
						]
					},
					{
						"type": "tool_result",
						"tool_use_id": "call_mcp_1",
						"content": "done"
					}
				]
			}
		]
	}`, deferredLongTool, eagerLongTool, deferredLongTool, deferredLongTool, deferredLongTool)

		beforeOut, err := ConvertClaudeRequestToCodex("gpt-6-astra", []byte(beforeJSON), false)
		Expect(err).NotTo(HaveOccurred())
		afterOut, err := ConvertClaudeRequestToCodex("gpt-6-astra", []byte(afterJSON), false)
		Expect(err).NotTo(HaveOccurred())

		// Top-level tools[] must stay byte-identical even when a colliding deferred tool is inserted earlier in tools[].
		gotBefore := ojson.GetBytesNoCopy(beforeOut, "tools").Raw
		gotAfter := ojson.GetBytesNoCopy(afterOut, "tools").Raw
		Expect(gotAfter).To(Equal(gotBefore),
			"top-level tools[] changed when colliding deferred tool was inserted:\nbefore: %s\nafter:  %s",
			gotBefore,
			gotAfter,
		)

		inputs := ojson.GetBytesNoCopy(afterOut, "input").Array()
		// Count additional_tools items: only the first ToolSearch result should emit additional_tools;
		// the second ToolSearch result references the same already-loaded tool and must not emit a duplicate additional_tools item.
		var addToolsItems []ojson.Result
		for _, item := range inputs {
			if item.Get("type").String() == "additional_tools" {
				addToolsItems = append(addToolsItems, item)
			}
		}
		Expect(
			addToolsItems,
		).To(HaveLen(1), "expected exactly 1 additional_tools item across repeated references, got %d: %s", len(addToolsItems), ojson.GetBytesNoCopy(afterOut, "input").Raw)

		deferredShortName := addToolsItems[0].Get("tools.0.name").String()
		eagerShortName := ojson.GetBytesNoCopy(afterOut, "tools.1.name").String()
		Expect(
			deferredShortName == "" || deferredShortName == deferredLongTool ||
				len(deferredShortName) > 64,
		).To(BeFalse(), "expected shortened deferred tool name <= 64 chars, got %q", deferredShortName)
		Expect(
			deferredShortName,
		).NotTo(Equal(eagerShortName), "expected colliding deferred and eager tools to have distinct short names, both got %q", deferredShortName)

		Expect(
			strings.HasSuffix(deferredShortName, "_1"),
		).To(BeTrue(), "expected deferred colliding tool to receive _1 suffix so eager tool keeps base name, got eager=%q deferred=%q", eagerShortName, deferredShortName)

		// Verify the assistant tool_use for deferredLongTool and the response reverse map use the same shortened name.
		Expect(
			ojson.GetBytesNoCopy(afterOut, `input.#(call_id=="call_mcp_1").name`).String(),
		).To(Equal(deferredShortName))
		revMap := buildReverseMapFromClaudeOriginalShortToOriginal([]byte(afterJSON))
		Expect(
			revMap[deferredShortName],
		).To(Equal(deferredLongTool), "reverse map[%q] = %q, want %q", deferredShortName, revMap[deferredShortName], deferredLongTool)
		Expect(
			revMap[eagerShortName],
		).To(Equal(eagerLongTool), "reverse map[%q] = %q, want %q", eagerShortName, revMap[eagerShortName], eagerLongTool)
		// Verify function_call_output.output also rewrote tool_reference.tool_name to the shortened name.
		var ts1Output string
		for _, item := range inputs {
			if item.Get("type").String() == "function_call_output" &&
				item.Get("call_id").String() == "call_ts_1" {
				ts1Output = item.Get("output").String()
				break
			}
		}
		Expect(
			ts1Output,
		).To(ContainSubstring(deferredShortName), "expected function_call_output.output to use shortened tool_name %q, got %s", deferredShortName, ts1Output)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Tool Result Mixed Content And Unknown Tool Reference", func() {
		inputJSON := `{
		"model": "gpt-6-astra",
		"tools": [
			{"name": "ToolSearch", "input_schema": {"type": "object"}},
			{"name": "WebSearch", "defer_loading": true, "input_schema": {"type": "object", "properties": {"query": {"type": "string"}}}}
		],
		"messages": [
			{"role": "user", "content": "Find tools"},
			{
				"role": "assistant",
				"content": [
					{"type": "tool_use", "id": "call_1", "name": "ToolSearch", "input": {"query": "web"}}
				]
			},
			{
				"role": "user",
				"content": [
					{
						"type": "tool_result",
						"tool_use_id": "call_1",
						"content": [
							{"type": "text", "text": "Matched tools:"},
							{"type": "tool_reference", "tool_name": "WebSearch"},
							{"type": "tool_reference", "tool_name": "NonExistentTool"}
						]
					}
				]
			}
		]
	}`

		out, err := ConvertClaudeRequestToCodex("gpt-6-astra", []byte(inputJSON), false)
		Expect(err).NotTo(HaveOccurred())

		outputParts := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`).
			Array()
		Expect(
			outputParts,
		).To(HaveLen(3), "expected 3 output parts in mixed tool_result, got %d: %s", len(outputParts), ojson.GetBytesNoCopy(out, `input.#(call_id=="call_1").output`).Raw)
		Expect(
			outputParts[0].Get("text").String(),
		).To(Equal("Matched tools:"), "unexpected outputParts[0]: %s", outputParts[0].Raw)
		Expect(
			outputParts[1].Get("text").String(),
		).To(ContainSubstring("WebSearch"), "expected WebSearch tool_reference in outputParts[1], got: %s", outputParts[1].Raw)

		addTools := ojson.GetBytesNoCopy(out, `input.#(type=="additional_tools").tools`).Array()
		Expect(
			len(addTools) != 1 || addTools[0].Get("name").String() != "WebSearch",
		).To(BeFalse(), "expected only known WebSearch in additional_tools, got: %s", ojson.GetBytesNoCopy(out, `input.#(type=="additional_tools")`).Raw)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	It("Standalone Tool Reference And Search Result Ordering", func() {
		longDeferredTool := "mcp__shared-long-server-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee_deliver_final_subagent_handback_report"
		inputJSON := fmt.Sprintf(`{
		"model": "gpt-6-astra",
		"tools": [
			{"name": "ToolSearch", "input_schema": {"type": "object"}},
			{"name": "WebSearch", "defer_loading": true, "input_schema": {"type": "object", "properties": {"query": {"type": "string"}}}},
			{"name": "WebFetch", "defer_loading": true, "input_schema": {"type": "object", "properties": {"url": {"type": "string"}}}},
			{"name": %q, "defer_loading": true, "input_schema": {"type": "object"}}
		],
		"messages": [
			{
				"role": "user",
				"content": [
					{"type": "text", "text": "before standalone ref"},
					{"type": "tool_reference", "tool_name": "WebSearch"},
					{"type": "text", "text": "between ref and search result"},
					{
						"type": "tool_search_tool_result",
						"tool_use_id": "srvtoolu_1",
						"content": {
							"type": "tool_search_tool_search_result",
							"tool_references": [
								{"type": "tool_reference", "tool_name": "WebFetch"}
							]
						}
					},
					{"type": "text", "text": "after search result"}
				]
			},
			{
				"role": "assistant",
				"content": [
					{"type": "tool_use", "id": "call_img_ref", "name": "ToolSearch", "input": {"query": "long"}}
				]
			},
			{
				"role": "user",
				"content": [
					{
						"type": "tool_result",
						"tool_use_id": "call_img_ref",
						"content": [
							{
								"type": "image",
								"source": {"type": "base64", "media_type": "image/png", "data": "aGVsbG8="}
							},
							{"type": "tool_reference", "tool_name": %q}
						]
					}
				]
			}
		]
	}`, longDeferredTool, longDeferredTool)

		out, err := ConvertClaudeRequestToCodex("gpt-6-astra", []byte(inputJSON), false)
		Expect(err).NotTo(HaveOccurred())

		inputs := ojson.GetBytesNoCopy(out, "input").Array()
		// Expected input sequence:
		// 0: message ("before standalone ref")
		// 1: additional_tools (WebSearch)
		// 2: message ("between ref and search result")
		// 3: additional_tools (WebFetch)
		// 4: message ("after search result")
		// 5: function_call (call_img_ref)
		// 6: function_call_output (call_img_ref with input_image + shortened tool_reference input_text)
		// 7: additional_tools (shortened longDeferredTool)
		Expect(
			inputs,
		).To(HaveLen(8), "expected 8 input items, got %d: %s", len(inputs), ojson.GetBytesNoCopy(out, "input").Raw)
		Expect(
			inputs[0].Get("type").String() != "message" ||
				inputs[0].Get("content.0.text").String() != "before standalone ref",
		).To(BeFalse(), "inputs[0] = %s, want message 'before standalone ref'", inputs[0].Raw)
		Expect(
			inputs[1].Get("type").String() != "additional_tools" ||
				inputs[1].Get("tools.0.name").String() != "WebSearch",
		).To(BeFalse(), "inputs[1] = %s, want additional_tools(WebSearch)", inputs[1].Raw)
		Expect(
			inputs[2].Get("type").String() != "message" ||
				inputs[2].Get("content.0.text").String() != "between ref and search result",
		).To(BeFalse(), "inputs[2] = %s, want message 'between ref and search result'", inputs[2].Raw)
		Expect(
			inputs[3].Get("type").String() != "additional_tools" ||
				inputs[3].Get("tools.0.name").String() != "WebFetch",
		).To(BeFalse(), "inputs[3] = %s, want additional_tools(WebFetch)", inputs[3].Raw)
		Expect(
			inputs[4].Get("type").String() != "message" ||
				inputs[4].Get("content.0.text").String() != "after search result",
		).To(BeFalse(), "inputs[4] = %s, want message 'after search result'", inputs[4].Raw)
		Expect(
			inputs[6].Get("type").String(),
		).To(Equal("function_call_output"), "inputs[6] = %s, want function_call_output", inputs[6].Raw)
		outArr := inputs[6].Get("output").Array()
		Expect(
			len(outArr) != 2 || outArr[0].Get("type").String() != "input_image" ||
				outArr[1].Get("type").String() != "input_text",
		).To(BeFalse(), "expected [input_image, input_text] in mixed tool_result output, got: %s", inputs[6].Get("output").Raw)
		shortLong := inputs[7].Get("tools.0.name").String()
		Expect(
			shortLong == "" || shortLong == longDeferredTool ||
				!strings.Contains(outArr[1].Get("text").String(), shortLong),
		).To(BeFalse(), "expected shortened tool name %q in mixed tool_result input_text, got: %s", shortLong, outArr[1].Raw)
	})
})

var _ = Describe("ConvertClaudeRequestToCodex", func() {
	Context("Tool Result Media Document And URLImage", func() {
		It("array text and pdf document", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_pdf", "name": "read_file", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_pdf", "content": [
					{"type": "text", "text": "Loaded sample.pdf"},
					{"type": "document", "source": {"type": "base64", "media_type": "application/pdf", "data": "JVBERi0xLjQK"}}
				]}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(output.IsArray()).To(BeTrue(), "expected array output, got %s", output.Raw)
			arr := output.Array()
			Expect(arr).To(HaveLen(2), "expected 2 output items, got %d: %s", len(arr), output.Raw)
			Expect(
				arr[0].Get("type").String() != "input_text" ||
					arr[0].Get("text").String() != "Loaded sample.pdf",
			).To(BeFalse(), "arr[0] = %s, want input_text", arr[0].Raw)
			Expect(
				arr[1].Get("type").String() != "input_file" || arr[1].Get("filename").String() != "document.pdf" ||
					arr[1].Get("file_data").String() != "data:application/pdf;base64,JVBERi0xLjQK",
			).To(BeFalse(), "arr[1] = %s, want input_file with PDF data URL", arr[1].Raw)
		})

		It("array pdf document only", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_pdf", "name": "read_file", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_pdf", "content": [
					{"type": "document", "source": {"type": "base64", "media_type": "application/pdf", "data": "JVBERi0xLjQK"}}
				]}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(
				!output.IsArray() || len(output.Array()) != 1,
			).To(BeFalse(), "expected 1-element array output, got %s", output.Raw)
			part := output.Array()[0]
			Expect(
				part.Get("type").String() != "input_file" || part.Get("filename").String() != "document.pdf" ||
					part.Get("file_data").String() != "data:application/pdf;base64,JVBERi0xLjQK",
			).To(BeFalse(), "part = %s, want input_file", part.Raw)
		})

		It("singleton object pdf document", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_pdf", "name": "read_file", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_pdf", "content": {
					"type": "document",
					"source": {"type": "base64", "media_type": "application/pdf", "data": "JVBERi0xLjQK"}
				}}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(
				!output.IsArray() || len(output.Array()) != 1,
			).To(BeFalse(), "expected 1-element array output, got %s", output.Raw)
			part := output.Array()[0]
			Expect(
				part.Get("type").String() != "input_file" || part.Get("filename").String() != "document.pdf" ||
					part.Get("file_data").String() != "data:application/pdf;base64,JVBERi0xLjQK",
			).To(BeFalse(), "part = %s, want input_file", part.Raw)
		})

		It("array text and url image", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_img", "name": "fetch_img", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_img", "content": [
					{"type": "text", "text": "Chart"},
					{"type": "image", "source": {"type": "url", "url": "https://example.com/chart.png"}}
				]}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(
				!output.IsArray() || len(output.Array()) != 2,
			).To(BeFalse(), "expected 2-element array output, got %s", output.Raw)
			img := output.Array()[1]
			Expect(
				img.Get("type").String() != "input_image" ||
					img.Get("image_url").String() != "https://example.com/chart.png",
			).To(BeFalse(), "img = %s, want input_image with URL", img.Raw)
		})

		It("singleton object url image", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_img", "name": "fetch_img", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_img", "content": {
					"type": "image",
					"source": {"type": "url", "url": "https://example.com/chart.png"}
				}}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(
				!output.IsArray() || len(output.Array()) != 1,
			).To(BeFalse(), "expected 1-element array output, got %s", output.Raw)
			img := output.Array()[0]
			Expect(
				img.Get("type").String() != "input_image" ||
					img.Get("image_url").String() != "https://example.com/chart.png",
			).To(BeFalse(), "img = %s, want input_image with URL", img.Raw)
		})

		It("singleton object base64 image", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_img", "name": "fetch_img", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_img", "content": {
					"type": "image",
					"source": {"type": "base64", "media_type": "image/png", "data": "aGVsbG8="}
				}}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(
				!output.IsArray() || len(output.Array()) != 1,
			).To(BeFalse(), "expected 1-element array output, got %s", output.Raw)
			img := output.Array()[0]
			Expect(
				img.Get("type").String() != "input_image" ||
					img.Get("image_url").String() != "data:image/png;base64,aGVsbG8=",
			).To(BeFalse(), "img = %s, want input_image with data URL", img.Raw)
		})

		It(
			"array text and non-pdf document emits explicit placeholder instead of silent drop",
			func() {
				inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_doc", "name": "read_file", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_doc", "content": [
					{"type": "text", "text": "Header"},
					{"type": "document", "source": {"type": "base64", "media_type": "text/plain", "data": "aGVsbG8="}}
				]}]}
			]
		}`
				out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
				Expect(err).NotTo(HaveOccurred())
				output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
				Expect(
					!output.IsArray() || len(output.Array()) != 2,
				).To(BeFalse(), "expected 2-element array output, got %s", output.Raw)
				arr := output.Array()
				Expect(
					arr[1].Get("type").String() != "input_text" ||
						arr[1].Get("text").String() != codexUnsupportedDocumentPlaceholder,
				).To(BeFalse(), "arr[1] = %s, want input_text placeholder %q", arr[1].Raw, codexUnsupportedDocumentPlaceholder)
			},
		)

		It("singleton non-pdf document does not dump raw base64 JSON", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_doc", "name": "read_file", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_doc", "content": {
					"type": "document",
					"source": {"type": "base64", "media_type": "text/plain", "data": "aGVsbG8="}
				}}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(
				output.Raw,
			).NotTo(ContainSubstring("aGVsbG8="), "raw base64 leaked into output: %s", output.Raw)
			Expect(
				!output.IsArray() || len(output.Array()) != 1 ||
					output.Array()[0].Get("text").String() != codexUnsupportedDocumentPlaceholder,
			).To(BeFalse(), "output = %s, want 1-element placeholder input_text", output.Raw)
		})

		It("array text-source document preserves text", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_doc", "name": "read_file", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_doc", "content": [
					{"type": "document", "title": "notes.txt", "source": {"type": "text", "media_type": "text/plain", "data": "ORANGE-42"}}
				]}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(
				!output.IsArray() || len(output.Array()) != 1,
			).To(BeFalse(), "expected 1-element array output, got %s", output.Raw)
			got := output.Array()[0].Get("text").String()
			Expect(
				!strings.Contains(got, "ORANGE-42") || !strings.Contains(got, "notes.txt"),
			).To(BeFalse(), "text-source document lost content: %s", output.Raw)
		})

		It("singleton text-source document preserves text", func() {
			inputJSON := `{
			"model": "gpt-5",
			"messages": [
				{"role": "assistant", "content": [{"type": "tool_use", "id": "call_doc", "name": "read_file", "input": {}}]},
				{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "call_doc", "content": {
					"type": "document",
					"source": {"type": "text", "media_type": "text/plain", "data": "ORANGE-42"}
				}}]}
			]
		}`
			out, err := ConvertClaudeRequestToCodex("gpt-5", []byte(inputJSON), false)
			Expect(err).NotTo(HaveOccurred())
			output := ojson.GetBytesNoCopy(out, `input.#(type=="function_call_output").output`)
			Expect(
				!output.IsArray() || len(output.Array()) != 1 ||
					output.Array()[0].Get("text").String() != "ORANGE-42",
			).To(BeFalse(), "singleton text-source document lost content: %s", output.Raw)
		})
	})
})
