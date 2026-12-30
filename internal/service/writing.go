package service

import (
	"context"

	"github.com/herlanai/omnimail/internal/compose"
)

// WritingInput contains only editor or reader text. No account, envelope,
// attachment, or conversation identifier is needed for a preview.
type WritingInput struct {
	Body        string   `json:"body"`
	Earlier     []string `json:"earlier,omitempty"` // Summary only. Nearest parent first.
	Instruction string   `json:"instruction"`
	Mode        string   `json:"mode"`
	English     bool     `json:"english"`
}

type WritingResult struct {
	Body      string             `json:"body"`
	Citations []compose.Citation `json:"citations,omitempty"`
	Error     string             `json:"error"`
}

// Writing returns a preview. This method never commits a draft or changes history.
func (s *Service) Writing(ctx context.Context, r WritingInput) WritingResult {
	cfg, err := s.model(s.read().Model)
	if err != nil {
		if r.English {
			return WritingResult{Error: "Could not access the model key. Check Keychain permissions."}
		}
		return WritingResult{Error: err.Error()}
	}
	body, citations, err := compose.RewriteWithSources(ctx, cfg, r.Mode, r.Body, r.Instruction, r.English, r.Earlier)
	if err != nil {
		return WritingResult{Error: err.Error()}
	}
	return WritingResult{Body: body, Citations: citations}
}
