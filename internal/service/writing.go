package service

import (
	"context"

	"github.com/herlanai/omnimail/internal/compose"
)

// WritingInput intentionally contains only editor text. No account, envelope,
// attachment, or conversation identifier is needed for a preview.
type WritingInput struct {
	Body        string `json:"body"`
	Instruction string `json:"instruction"`
	Mode        string `json:"mode"`
	English     bool   `json:"english"`
}

type WritingResult struct {
	Body  string `json:"body"`
	Error string `json:"error"`
}

// Writing returns a proposed Markdown body for review. Applying it is an
// explicit editor action. This method never commits a draft or changes history.
func (s *Service) Writing(ctx context.Context, r WritingInput) WritingResult {
	cfg, err := s.model(s.read().Model)
	if err != nil {
		if r.English {
			return WritingResult{Error: "Could not access the model key. Check Keychain permissions."}
		}
		return WritingResult{Error: err.Error()}
	}
	body, err := compose.Rewrite(ctx, cfg, r.Mode, r.Body, r.Instruction, r.English)
	if err != nil {
		return WritingResult{Error: err.Error()}
	}
	return WritingResult{Body: body}
}
