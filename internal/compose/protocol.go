package compose

import (
	"encoding/json"

	"github.com/herlanai/omnix/pkg/llm"
)

type chatPayload struct {
	Model    string        `json:"model"`
	Stream   bool          `json:"stream"`
	Messages []chatMessage `json:"messages"`
	Tools    []chatTool    `json:"tools,omitempty"`
}

type chatTool struct {
	Type     string         `json:"type"`
	Function llm.ToolSchema `json:"function"`
}

type chatMessage struct {
	Role      string           `json:"role,omitempty"`
	Content   string           `json:"content"`
	Reasoning string           `json:"reasoning_content,omitempty"`
	Calls     []chatCall       `json:"tool_calls,omitempty"`
	CallID    string           `json:"tool_call_id,omitempty"`
	Refusal   string           `json:"refusal,omitempty"`
	Legacy    *json.RawMessage `json:"function_call,omitempty"`
}

type chatCall struct {
	Index    int    `json:"index,omitempty"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Only the task and (optionally) one completed local clock lookup may be
// sent to the provider. Never forward arbitrary agent history or tools.
func makePayload(req llm.ChatRequest) (chatPayload, bool) {
	p := chatPayload{Model: req.Model, Stream: true}
	m := req.Messages
	if (len(m) != 1 && len(m) != 3) || m[0].Role != llm.RoleUser || len(m[0].Content) != 1 || m[0].Content[0].Kind != llm.BlockText {
		return p, false
	}
	p.Messages = []chatMessage{{Role: "system", Content: req.System}, {Role: "user", Content: m[0].Content[0].Text}}
	if len(req.Tools) != 0 {
		if len(req.Tools) != 1 || req.Tools[0].Name != clockName || len(m) != 1 {
			return p, false
		}
		p.Tools = []chatTool{{Type: "function", Function: req.Tools[0]}}
	}
	if len(m) == 3 {
		if m[1].Role != llm.RoleAssistant || len(m[1].Content) != 1 || m[1].Content[0].Kind != llm.BlockToolUse ||
			m[2].Role != llm.RoleUser || len(m[2].Content) != 1 || m[2].Content[0].Kind != llm.BlockToolResult {
			return p, false
		}
		c, result := m[1].Content[0].ToolCall, m[2].Content[0].ToolResult
		if c == nil || c.Name != clockName || c.ID == "" || !validClockArgs(c.Input) ||
			result == nil || result.IsError || result.ToolUseID != c.ID || !json.Valid([]byte(result.Content)) {
			return p, false
		}
		args, err := json.Marshal(c.Input)
		if err != nil {
			return p, false
		}
		call := chatCall{ID: c.ID, Type: "function"}
		call.Function.Name, call.Function.Arguments = clockName, string(args)
		p.Messages = append(p.Messages,
			chatMessage{Role: "assistant", Calls: []chatCall{call}},
			chatMessage{Role: "tool", CallID: c.ID, Content: result.Content})
	}
	return p, true
}
