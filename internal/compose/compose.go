// Package compose turns a conversation turn into an editable draft. It has no
// mailbox credentials or mail transport. Only the caller can persist a result.
package compose

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"unicode"
)

type Address struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Draft struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

type Request struct {
	Text        string                       `json:"text"`
	Accounts    []Address                    `json:"accounts"`
	Contacts    []Address                    `json:"contacts"`
	AddressBook func(email string) []Address `json:"-"`
	Selected    string                       `json:"selected"` // Email selected in the composer.
	Current     *Draft                       `json:"current"`
}

type Result struct {
	Reply      string `json:"reply"`
	Draft      *Draft `json:"draft,omitempty"` // Reuse as Current even when incomplete.
	Ready      bool   `json:"ready"`           // All fields resolved, ready for saving.
	ReviewSend bool   `json:"-"`               // Request editor review, never delivery.
	English    bool   `json:"-"`               // Locale of this turn's reply.
}

// Config is server-side only. An empty Config never makes network requests.
type Config struct {
	BaseURL, APIKey, Model string
}

func Compose(ctx context.Context, req Request, cfg Config) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	var d Draft
	if req.Current != nil {
		d = *req.Current
	} else {
		d.From = req.Selected
		if d.From == "" && len(req.Accounts) == 1 {
			d.From = req.Accounts[0].Email
		}
	}
	req.Text = strings.TrimSpace(req.Text)
	en := englishTurn(req.Text, d)
	ask := func(zh, eng string) (Result, error) {
		return Result{Reply: en.choose(zh, eng), Draft: &d, English: bool(en)}, nil
	}
	switch strings.ToLower(strings.Trim(req.Text, trimMarks+".")) {
	case "", "你好", "您好", "嗨", "hello", "hi", "帮助", "你能做什么", "help", "what can you do":
		return ask("想写给谁？也可以告诉我主题和想说的内容。", "Who would you like to write to? Tell me the subject and what you'd like to say.")
	}
	if len(req.Text)+len(d.Subject)+len(d.Body) > 100000 {
		return Result{}, errors.New(en.choose("内容太长，请精简后再试", "Please shorten your message and try again."))
	}
	if SendOnly(req.Text) {
		res, err := ask("请先准备一封完整的草稿，或从草稿箱打开要发送的邮件。", "Prepare a complete draft first, or open one from Drafts.")
		res.ReviewSend = validAddress(d.To) && lookup(req.Accounts, d.From) != "" && d.Subject != "" && d.Body != ""
		return res, err
	}

	if cfg == (Config{}) && translateRE.MatchString(req.Text) {
		return ask("请先在设置中配置 AI 模型。", "Set up an AI model in Settings first.")
	}

	// Resolve addresses locally. Model output cannot introduce recipients,
	// select mailboxes, or mark a draft as saved.
	var change edit
	if en {
		change = parseEnglish(req, &d)
	} else {
		change = parse(req, &d)
	}
	if cfg == (Config{}) || change.exact || (d.Body != "" && change.content == "") {
		// A tone edit should preserve the letter's existing language even
		// when the user switches the language of the request.
		writeEN := bool(en)
		if d.Body != "" && !change.exact {
			writeEN = englishText(d.Body)
		}
		if writeEN {
			writeEnglish(&d, change)
		} else {
			writeLocal(&d, change)
		}
	} else if change.content != "" || change.subject != "" {
		if err := writeModel(ctx, &d, req.Text, cfg, en); err != nil {
			return Result{}, err
		}
		if change.subject != "" {
			d.Subject = change.subject
		}
	}
	d.Subject = strings.TrimSpace(d.Subject)
	d.Body = strings.TrimSpace(d.Body)
	if strings.IndexFunc(d.Subject, unicode.IsControl) >= 0 || len(d.Subject) > 1000 ||
		len(d.Body) > 100000 || strings.ContainsRune(d.Body, 0) {
		return Result{}, errors.New(en.choose("邮件内容过长或包含无效字符，请修改后重试", "Please shorten the draft or remove invalid characters and try again."))
	}
	if len(req.Accounts) == 0 {
		return ask("请先添加发件邮箱，再告诉我用哪个地址写信。", "Please connect the account you'd like to write from.")
	}
	if d.From == "" {
		return ask("用哪个邮箱写这封信？请告诉我发件邮箱地址。", "Which email address should I write from?")
	}
	if account := lookup(req.Accounts, d.From); account == "" {
		return ask("没找到唯一匹配的发件邮箱「"+d.From+"」。请提供已添加的邮箱地址，或先添加这个账号。", "I couldn't identify a sending account for “"+d.From+"”. Please give me a connected email address or add this account first.")
	} else {
		d.From = account
	}
	if !validAddress(d.To) {
		return ask("这封信写给谁？请告诉我收件人邮箱，或点加号选择通讯录里的联系人。", "Who should receive this email? Enter their address or use the plus button to pick a contact.")
	}
	if d.Subject == "" || d.Body == "" {
		return ask("想和对方说些什么？告诉我主题或几个要点就好。", "What would you like to say? A subject or a few key points will do.")
	}
	if req.Current != nil && d == *req.Current {
		return ask("草稿没有改动。可以试试「语气更正式一些」「加一句……」或「主题改成……」。", "The draft is unchanged. Try “Make it more formal”, “Add a sentence…” or “Change the subject to…”.")
	}
	return Result{Reply: en.choose("草稿已写好。", "Your draft is ready."), Draft: &d, Ready: true, ReviewSend: sendLetterRE.MatchString(req.Text), English: bool(en)}, nil
}

func validAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254 && strings.IndexFunc(s, unicode.IsControl) < 0
}

// A repeated display name must be disambiguated by address.
func lookup(book []Address, value string) string {
	key := strings.TrimSuffix(strings.TrimSpace(value), "邮箱")
	if key == "" {
		return ""
	}
	var address string
	for _, a := range book {
		if !validAddress(a.Email) {
			continue
		}
		if strings.EqualFold(a.Email, key) {
			return a.Email
		}
		if strings.Contains(key, "@") || !strings.EqualFold(strings.TrimSuffix(a.Name, "邮箱"), key) {
			continue
		}
		if address != "" && !strings.EqualFold(address, a.Email) {
			return ""
		}
		address = a.Email
	}
	return address
}
