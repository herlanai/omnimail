// Package mailcli is the narrow, non-interactive entry point to OmniMail.
package mailcli

import (
	"context"
	"strings"

	"github.com/herlanai/omnimail/internal/service"
)

// Request crosses the local socket only after the client has read the files.
// The desktop process never opens paths supplied by an external caller.
type Request struct {
	Command string         `json:"command"`
	Letter  service.Letter `json:"letter"`
	Confirm bool           `json:"confirm"`
	DryRun  bool           `json:"dryRun"`
}

type Account struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Demo    bool   `json:"demo"`
	CanSend bool   `json:"canSend"`
}

type Result struct {
	OK       bool      `json:"ok"`
	Status   string    `json:"status"`
	Accounts []Account `json:"accounts,omitempty"`
	From     string    `json:"from,omitempty"`
	Demo     bool      `json:"demo,omitempty"`
	ID       string    `json:"id,omitempty"`
	Warning  string    `json:"warning,omitempty"`
	Error    string    `json:"error,omitempty"`
}

func (r Result) ExitCode() int {
	switch {
	case r.OK:
		return 0
	case r.Status == "invalid_input" || r.Status == "confirmation_required":
		return 2
	case r.Status == "unknown":
		return 3
	default:
		return 1
	}
}

func (r Request) authorize() Result {
	switch r.Command {
	case "accounts", "draft":
		if r.Confirm || r.DryRun {
			return Result{Status: "invalid_input", Error: "Only send accepts --confirm or --dry-run."}
		}
	case "send":
		if r.Confirm && r.DryRun {
			return Result{Status: "invalid_input", Error: "Choose either --dry-run or --confirm."}
		}
		if !r.Confirm && !r.DryRun {
			return Result{Status: "confirmation_required", Error: "Use --dry-run to validate, or --confirm only with explicit permission to send."}
		}
	default:
		return Result{Status: "invalid_input", Error: "Expected accounts, draft or send."}
	}
	return Result{OK: true}
}

// Execute checks the request again in the owning process. An invocation can
// create one new plain-text message. It cannot overwrite or delete a draft.
func Execute(ctx context.Context, s *service.Service, r Request) Result {
	if result := r.authorize(); !result.OK {
		return result
	}
	var accounts []Account
	for _, a := range s.State(ctx, struct{}{}).Accounts {
		accounts = append(accounts, Account{
			Name: a.Name, Email: a.Email, Demo: a.Local,
			CanSend: !a.Local && !a.Google && a.Server != nil && a.Server.SMTPHost != "",
		})
	}
	if r.Command == "accounts" {
		return Result{OK: true, Status: "accounts", Accounts: accounts}
	}
	l := r.Letter
	if l.ID != "" || l.HTML != "" || l.Markdown != "" || strings.ContainsAny(l.From, "\r\n\x00") {
		return Result{Status: "invalid_input", Error: "Expected a new plain-text message."}
	}
	var sender Account
	for _, account := range accounts {
		if strings.EqualFold(account.Email, l.From) {
			sender = account
			break
		}
	}
	if sender.Email == "" {
		return Result{Status: "account_not_found", Error: "Use an address listed by omnimail accounts for --from."}
	}
	l.From = sender.Email
	if r.Command == "send" && !sender.Demo && !sender.CanSend {
		return Result{Status: "smtp_unavailable", Error: "Configure SMTP in OmniMail before sending from this account."}
	}
	if err := l.Validate(r.Command == "send"); err != nil {
		return Result{Status: "invalid_input", Error: err.Error()}
	}
	result := Result{OK: true, From: sender.Email, Demo: sender.Demo}
	if r.DryRun {
		result.Status = "validated"
		return result
	}
	input := service.WriteInput{Letter: &l, Confirm: r.Confirm, PreserveSelection: true}
	var receipt service.Receipt
	if r.Command == "draft" {
		receipt = s.Compose(ctx, input)
		result.Status = "draft_saved"
	} else {
		receipt = s.Send(ctx, input)
		result.Status = "submitted"
		if sender.Demo {
			result.Status = "simulated"
		}
	}
	if receipt.Uncertain() || (receipt.Error == "" && receipt.ID == "") {
		return unknownResult()
	}
	if receipt.Error != "" {
		return Result{Status: "failed", Error: receipt.Error}
	}
	result.ID, result.Warning = receipt.ID, receipt.Warning
	return result
}

func unknownResult() Result {
	return Result{Status: "unknown", Error: "Result unconfirmed. Check the original mailbox before retrying."}
}
