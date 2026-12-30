package compose

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/herlanai/omnix/pkg/llm"
)

const (
	maxResponse   = 1 << 20
	maxWireStream = 8 << 20 // SSE envelopes can outweigh the visible text.
)

type completionPacket struct {
	Error *json.RawMessage `json:"error"`
	Usage *struct {
		Prompt     int `json:"prompt_tokens"`
		Completion int `json:"completion_tokens"`
	} `json:"usage"`
	Choices []struct {
		Index   int          `json:"index"`
		Message *chatMessage `json:"message"`
		Delta   *chatMessage `json:"delta"`
		Finish  string       `json:"finish_reason"`
	} `json:"choices"`
}

type completionStream struct {
	emit       func(llm.StreamChunk)
	preview    func(string)
	allowClock bool
	usage      llm.Usage
	finish     string
	textBytes  int
	call       *chatCall
	replay     strings.Builder
}

// Some compatible endpoints ignore stream=true or return the wrong Content-Type.
// Sniff the first non-space byte without waiting for a complete response.
func (a *chatAdapter) readCompletion(ctx context.Context, body io.Reader, clock bool, emit func(llm.StreamChunk)) (llm.Usage, error) {
	en := a.en
	stream := completionStream{emit: emit, allowClock: clock}
	stream.preview, _ = ctx.Value(streamKey{}).(func(string))
	wire := &io.LimitedReader{R: body, N: maxWireStream + 1}
	r := bufio.NewReader(wire)
	for {
		b, err := r.ReadByte()
		if err != nil {
			return stream.usage, incomplete(en)
		}
		if b == ' ' || b == '\r' || b == '\n' || b == '\t' {
			continue
		}
		_ = r.UnreadByte()
		if b == '{' {
			data, err := io.ReadAll(io.LimitReader(r, maxResponse+1))
			if err != nil || ctx.Err() != nil || len(data) > maxResponse || !stream.packet(data, false) {
				return stream.usage, incomplete(en)
			}
		} else if !stream.events(ctx, r) || wire.N == 0 {
			return stream.usage, incomplete(en)
		}
		break
	}
	if err := ctx.Err(); err != nil {
		return stream.usage, err
	}
	if stream.call != nil {
		c := stream.call
		var args map[string]any
		if stream.finish != "" && stream.finish != "tool_calls" || c.Type != "function" || c.Function.Name != clockName ||
			strings.TrimSpace(c.ID) == "" || json.Unmarshal([]byte(c.Function.Arguments), &args) != nil || !validClockArgs(args) {
			return stream.usage, incomplete(en)
		}
		a.toolReplay = stream.replay.String()
		emit(llm.StreamChunk{Kind: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: c.ID, Name: clockName, Input: args}})
	} else if stream.textBytes == 0 || stream.finish != "" && stream.finish != "stop" {
		return stream.usage, incomplete(en)
	}
	emit(llm.StreamChunk{Kind: llm.ChunkDone})
	return stream.usage, nil
}

// Emit each completed data event immediately. A clean terminal marker is
// required, so a lost connection can never turn partial mail into a draft.
func (s *completionStream) events(ctx context.Context, reader io.Reader) bool {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), maxResponse)
	var event []byte
	for scanner.Scan() {
		if ctx.Err() != nil {
			return false
		}
		line := scanner.Bytes()
		if len(line) == 0 {
			if len(event) > 0 {
				if !s.packet(event, true) {
					return false
				}
				event = event[:0]
			}
			continue
		}
		field, data, ok := bytes.Cut(line, []byte(":"))
		switch string(field) {
		case "", "id", "retry":
			continue
		case "event":
			if strings.TrimSpace(string(data)) == "error" {
				return false
			}
			continue
		case "data":
			if !ok {
				return false
			}
		default:
			return false
		}
		data = bytes.TrimSpace(data)
		if len(event) == 0 && bytes.Equal(data, []byte("[DONE]")) {
			return true
		}
		if len(event) > 0 {
			event = append(event, '\n')
		}
		event = append(event, data...)
		if len(event) > maxResponse {
			return false
		}
	}
	return scanner.Err() == nil && (len(event) == 0 || s.packet(event, true)) && s.finish != ""
}

func (s *completionStream) packet(data []byte, streaming bool) bool {
	var packet completionPacket
	if !utf8.Valid(data) || json.Unmarshal(data, &packet) != nil || packet.Error != nil {
		return false
	}
	if u := packet.Usage; u != nil {
		s.usage = llm.Usage{PromptTokens: u.Prompt, CompletionTokens: u.Completion}
	}
	if streaming && len(packet.Choices) == 0 {
		return packet.Usage != nil
	}
	if len(packet.Choices) != 1 || s.finish != "" {
		return false
	}
	choice := packet.Choices[0]
	m := choice.Message
	if streaming {
		m = choice.Delta
	}
	if choice.Index != 0 || m == nil || m.Refusal != "" || m.Legacy != nil || m.Role != "" && m.Role != "assistant" {
		return false
	}
	switch choice.Finish {
	case "", "stop", "tool_calls":
		s.finish = choice.Finish
	default:
		return false
	}
	if s.allowClock && m.Reasoning != "" && s.textBytes == 0 {
		if s.replay.Len()+len(m.Reasoning) > maxResponse {
			return false
		}
		s.replay.WriteString(m.Reasoning)
	}
	// Never preview reasoning, tool arguments, refusals or raw provider errors.
	if len(m.Calls) > 0 {
		if !s.allowClock || len(m.Calls) != 1 || s.textBytes != 0 || m.Content != "" || !s.mergeCall(m.Calls[0]) {
			return false
		}
	}
	if m.Content != "" {
		if s.call != nil || s.finish == "tool_calls" || s.textBytes+len(m.Content) > maxResponse {
			return false
		}
		s.textBytes += len(m.Content)
		s.emit(llm.StreamChunk{Kind: llm.ChunkText, Text: m.Content})
		if s.preview != nil {
			s.preview(m.Content)
		}
	}
	return true
}

func (s *completionStream) mergeCall(part chatCall) bool {
	if part.Index != 0 {
		return false
	}
	if s.call == nil {
		s.call = &chatCall{}
	}
	c := s.call
	if part.ID != "" {
		if len(part.ID) > 256 || c.ID != "" && part.ID != c.ID {
			return false
		}
		c.ID = part.ID
	}
	if part.Type != "" {
		if part.Type != "function" {
			return false
		}
		c.Type = part.Type
	}
	c.Function.Name += part.Function.Name
	c.Function.Arguments += part.Function.Arguments
	return strings.HasPrefix(clockName, c.Function.Name) && len(c.Function.Arguments) <= 256
}
