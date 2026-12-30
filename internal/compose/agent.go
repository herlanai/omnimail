package compose

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/herlanai/omnix/pkg/agent"
	"github.com/herlanai/omnix/pkg/brand"
	"github.com/herlanai/omnix/pkg/llm"
	"github.com/herlanai/omnix/pkg/session"
	"github.com/herlanai/omnix/pkg/sysprompt"
	"github.com/herlanai/omnix/pkg/tools"
)

type streamKey struct{}

// WithStream delivers assistant text deltas serially as a provisional preview.
// Only the complete, validated return value may be saved or acted on.
func WithStream(ctx context.Context, emit func(string)) context.Context {
	return context.WithValue(ctx, streamKey{}, emit)
}

// Only the current task belongs in the model's context. The chat store owns
// the draft across turns. A new, in-memory log prevents snippets, addresses
// or other messages from being replayed into a subsequent task.
func completion(ctx context.Context, cfg Config, en english, prompt string, fields map[string]any, clock bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	input, err := json.Marshal(fields)
	if err != nil {
		return "", incomplete(en)
	}
	// OmniX has a default model, but an empty model is a configuration
	// error here: never silently choose a different provider model.
	if strings.TrimSpace(cfg.Model) == "" {
		return "", errors.New(en.choose("请检查模型服务地址和模型名称", "Check your model URL and name."))
	}
	return runAgent(ctx, &chatAdapter{cfg: cfg, en: en}, cfg.Model, prompt, string(input), en, clock)
}

func runAgent(ctx context.Context, adapter llm.LLMAdapter, model, prompt, input string, en english, clock bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	id := brand.NewSessionID(rand.Text())
	log := session.NewSessionLog(id)
	system := sysprompt.New()
	system.Register("mail", 100, prompt)
	// Never share the service's separate, confirmation-only sending pipeline.
	opts := agent.AgentOptions{Model: model, MaxSteps: 1, MaxToolCallsPerStep: 1}
	var pipeline *tools.Pipeline
	if clock {
		opts.MaxSteps = 2
		pipeline = tools.NewPipeline().WithTool(tools.NewCurrentTimeTool())
		system.Register("clock", 110, clockPrompt(en, time.Now()))
	}
	a := agent.NewAgent(id, log, system, pipeline, adapter, opts)
	defer a.Dispose()
	if clock {
		a.SetPreStep(func(_ context.Context, _, step uint64, input []agent.UserMessage) (agent.PreStepDecision, error) {
			decision := agent.EnterPreStep(input...)
			if step > 1 {
				decision.AllowedTools = []string{} // Final text only.
			}
			return decision, nil
		})
	}
	a.SetRunContext(ctx, 0)
	if err := a.Run(input); err != nil {
		return "", incomplete(en)
	}
	if err := a.WhenIdle(ctx); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	// An accepted turn may end in a provider failure after emitting partial
	// text. Only a finalized assistant message in a finished turn is usable.
	var text string
	for _, event := range log.Events() {
		switch data := event.Data.(type) {
		case session.LLMErrorData:
			// chatAdapter returns only sanitized errors, never raw response data.
			return "", errors.New(data.Error)
		case session.AssistantMessageData:
			text = data.Content
		case session.TurnEndData:
			if data.Reason == session.ReasonFinished && strings.TrimSpace(text) != "" {
				return text, nil
			}
		}
	}
	return "", incomplete(en)
}
