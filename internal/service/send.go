package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnix/pkg/brand"
	"github.com/herlanai/omnix/pkg/tools"
)

const (
	sendCanceled       = "操作已取消，请刷新后重试"
	sendingAlready     = "这封邮件正在发送，请勿重复提交"
	sentAccountChanged = "邮件已提交，账号已变更，请在原邮箱查看发送结果"
)

type sendKey struct {
	from, draft string
	content     [sha256.Size]byte
}

// An unsaved message has no stable draft ID. Reject overlapping identical
// submissions without retaining the message or its attachments.
func submissionKey(l *Letter) sendKey {
	k := sendKey{from: l.From, draft: l.ID}
	if l.ID == "" {
		raw, _ := json.Marshal(l)
		k.content = sha256.Sum256(raw)
	}
	return k
}

// Local drafts can be updated in place, even with the same timestamp.
// Preserve edits without treating unrelated inbox syncs as draft changes.
func (s *Service) markDraftEdits(email string, put []mailbox.Message) {
	for _, m := range put {
		if m.Full && m.Folder == "drafts" {
			if edited, ok := s.sending.Load(sendKey{from: email, draft: m.ID}); ok {
				edited.(*atomic.Bool).Store(true)
			}
		}
	}
}

// runSend is private to a single confirmed submission. Never register this tool with
// the chat agent. Only the closure sees the letter, upload key and receipt.
func runSend(ctx context.Context, confirmed bool, submit func(context.Context) Receipt) Receipt {
	pipeline := tools.NewPipeline().UsePre(tools.PreDecisionMiddleware(
		func(*tools.ToolCallRequest) (tools.PreToolDecision, error) { return tools.PreAsk, nil },
		func(*tools.ToolCallRequest) (bool, error) { return confirmed, nil },
	))
	var receipt *Receipt
	tool := &tools.Tool{
		Name:   "mail_send",
		Schema: &tools.JsonSchemaNode{Type: tools.TypeObject, AdditionalProperties: new(false)},
		Execute: func(ctx context.Context, _ map[string]any) (any, error) {
			r := submit(ctx)
			receipt = &r
			if r.Error != "" {
				return nil, errors.New("mail submission failed")
			}
			return nil, nil
		},
	}
	req := &tools.ToolCallRequest{CallID: brand.NewToolCallID(id()), Tool: tool.Name, Input: map[string]any{}}
	result := pipeline.Run(ctx, req, tool)
	// A late cancellation must never replace an SMTP acknowledgement, warning
	// or uncertain submission error with a suggestion to retry.
	if receipt != nil {
		return *receipt
	}
	if !confirmed {
		return Receipt{Error: "请先核对收件人并确认发送"}
	}
	if result.ErrorCode == tools.AbortedBeforeDispatch {
		return Receipt{Error: sendCanceled}
	}
	// A panic caught by the pipeline may contain private data, or may have
	// happened after SMTP accepted DATA. Never surface it or retry here.
	return Receipt{Error: mailbox.SendUnconfirmed}
}
