package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"sync"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

// OmniGo's desktop bridge accepts 64 KiB requests and 4 MiB responses.
// Keep larger letters in bounded, short-lived memory, never in a temp file.
type transfers struct {
	sync.Mutex
	items map[string]*transfer
}
type transfer struct {
	body     bytes.Buffer
	download bool
	expires  time.Time
}

const transferError = "邮件传输已中断，请重新打开邮件或重试"
const maxTransfer = 12 << 20

func (t *transfers) create(download bool) (string, *transfer) {
	if t.items == nil {
		t.items = make(map[string]*transfer)
	}
	if len(t.items) >= 4 {
		return "", nil
	}
	key := id()
	f := &transfer{download: download, expires: time.Now().Add(2 * time.Minute)}
	t.items[key] = f
	time.AfterFunc(2*time.Minute, func() { t.Lock(); defer t.Unlock(); delete(t.items, key) })
	return key, f
}

type Part struct {
	Key    string `json:"key"`
	Data   string `json:"data,omitempty"`
	Offset int    `json:"offset"`
}
type Progress struct {
	Key   string `json:"key"`
	Data  string `json:"data,omitempty"`
	Done  bool   `json:"done"`
	Error string `json:"error"`
}

func (s *Service) Upload(_ context.Context, p Part) Progress {
	b, err := base64.StdEncoding.DecodeString(p.Data)
	if err != nil || len(b) == 0 || len(b) > 42<<10 {
		return Progress{Error: transferError}
	}
	t := &s.transfers
	t.Lock()
	defer t.Unlock()
	f := t.items[p.Key]
	if p.Key == "" && p.Offset == 0 {
		p.Key, f = t.create(false)
	}
	if f == nil || f.download || time.Now().After(f.expires) || f.body.Len() != p.Offset || f.body.Len()+len(b) > maxTransfer {
		return Progress{Error: transferError}
	}
	f.body.Write(b)
	return Progress{Key: p.Key}
}

func uploaded[T any](ctx context.Context, s *Service, key string) *T {
	t := &s.transfers
	t.Lock()
	defer t.Unlock()
	f := t.items[key]
	if ctx.Err() != nil || f == nil || f.download || time.Now().After(f.expires) {
		return nil
	}
	delete(t.items, key)
	var value T
	if json.Unmarshal(f.body.Bytes(), &value) != nil {
		return nil
	}
	return &value
}

func (s *Service) Download(_ context.Context, p Part) Progress {
	t := &s.transfers
	t.Lock()
	defer t.Unlock()
	f := t.items[p.Key]
	if f == nil || !f.download || time.Now().After(f.expires) || p.Offset < 0 || p.Offset >= f.body.Len() {
		return Progress{Error: transferError}
	}
	end := min(p.Offset+(512<<10), f.body.Len())
	result := Progress{Key: p.Key, Data: base64.StdEncoding.EncodeToString(f.body.Bytes()[p.Offset:end]), Done: end == f.body.Len()}
	if result.Done {
		delete(t.items, p.Key)
	}
	return result
}
func (s *Service) details(m mailbox.Message) MailResult {
	// Only a sanitized display fragment can leave the service.
	if m.RichBody == "" && m.HTML != "" {
		m.RichBody = mailbox.SafeHTML(m.HTML)
	}
	m.HTML = ""
	result := MailResult{Messages: []mailbox.Message{m}}
	b, err := json.Marshal(m)
	limit := maxTransfer
	if len(b) > limit && m.AISummary != nil && m.AISummary.Valid() {
		// Saving a bounded local summary must not push previously readable
		// mail with large attachments over the original message size limit.
		extra, _ := json.Marshal(m.AISummary)
		limit += len(extra) + len(`,"aiSummary":`)
	}
	if err != nil || len(b) > limit {
		return MailResult{Error: "邮件过大，无法在此打开"}
	}
	if len(b) < 2<<20 {
		return result
	}
	return s.downloadBytes(b)
}

func (s *Service) downloadBytes(b []byte) MailResult {
	t := &s.transfers
	t.Lock()
	defer t.Unlock()
	key, f := t.create(true)
	if f == nil {
		return MailResult{Error: transferError}
	}
	f.body.Write(b)
	return MailResult{Download: key}
}

// Export uses a native save sheet on desktop. Browser previews receive only a
// short-lived download key. No RPC accepts a client-supplied filesystem path.
func (s *Service) Export(ctx context.Context, q MailQuery, save func(context.Context, []byte) (bool, error)) Progress {
	q.BodyFirst = false // Exports always include every file.
	d := s.read()
	a, ok := d.account(q.Email)
	if !ok {
		return Progress{Error: missingAccount}
	}
	m, err := s.message(ctx, d, a, q, mailbox.Read)
	if err != nil {
		return Progress{Error: err.Error()}
	}
	raw, err := mailbox.ExportEML(m, id()+"@omnimail.local")
	if err != nil {
		return Progress{Error: err.Error()}
	}
	if s.desktop {
		done, err := save(ctx, raw)
		if err != nil {
			return Progress{Error: "无法导出邮件，请检查保存位置并重试"}
		}
		return Progress{Done: done}
	}
	result := s.downloadBytes(raw)
	return Progress{Key: result.Download, Error: result.Error}
}
