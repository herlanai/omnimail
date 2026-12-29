package mailbox

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"
)

const (
	popListLimit    = 4 << 20
	popMessageLimit = 10 << 20
	popBatchLimit   = 24 << 20
	popBatchCount   = 50
	popOversized    = "邮件超过 10 MB，请在原邮箱查看"
)

var (
	errPOP         = errors.New("无法连接 POP3 服务器，请检查主机、TLS 设置和网络")
	errPOPAuth     = errors.New("POP3 登录失败，请确认已开启 POP3 并使用客户端授权码")
	errPOPUIDL     = errors.New("POP3 服务器必须支持 UIDL，才能避免重复收取")
	errPOPList     = errors.New("POP3 邮件标识列表无效或过大")
	errPOPRead     = errors.New("POP3 邮件读取失败，请稍后重试")
	ErrPOPOriginal = errors.New("服务器上找不到这封原信或身份不符，已保留本地邮件")
)

type popSession struct {
	*textproto.Conn
	socket    net.Conn
	close     func()
	namespace string
}

// Status lines are bounded by the reader buffer. Never propagate server text:
// even authentication failures can contain account names or passwords.
func (p *popSession) status() (string, bool) {
	raw, err := p.R.ReadSlice('\n')
	if err != nil {
		return "", false
	}
	line := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	return line, line == "+OK" || strings.HasPrefix(line, "+OK ")
}

func (p *popSession) command(cmd string) (string, bool) {
	if p.PrintfLine("%s", cmd) != nil {
		return "", false
	}
	return p.status()
}

func (p *popSession) quit() {
	// A missing final acknowledgement cannot invalidate a completed download.
	p.socket.SetDeadline(time.Now().Add(2 * time.Second))
	p.command("QUIT")
}

func connectPOP(ctx context.Context, a Account) (_ *popSession, err error) {
	if a.Protocol != "pop3" {
		return nil, errProtocol
	}
	if err := a.prepareIncoming(); err != nil {
		return nil, err
	}
	conn, closeConn, err := a.dialIncoming(ctx, 90*time.Second)
	if err != nil {
		return nil, errPOP
	}
	defer func() {
		if err != nil {
			closeConn()
		}
	}()
	p := &popSession{Conn: textproto.NewConn(conn), socket: conn, close: closeConn}
	if _, ok := p.status(); !ok {
		return nil, errPOP
	}
	if a.IncomingStartTLS {
		if _, ok := p.command("STLS"); !ok || p.R.Buffered() != 0 {
			return nil, errPOP
		}
		secure := tls.Client(conn, a.tlsConfig(a.Host))
		if secure.HandshakeContext(ctx) != nil {
			return nil, errPOP
		}
		p.Conn = textproto.NewConn(secure)
	}
	if _, ok := p.command("USER " + a.Username); !ok {
		return nil, errPOPAuth
	}
	if _, ok := p.command("PASS " + a.Password); !ok {
		return nil, errPOPAuth
	}
	p.namespace = strings.ToLower(a.Host) + "\x00" + a.Email + "\x00" + a.Username + "\x00"
	return p, nil
}

type popEntry struct {
	number int
	uid    string
}

// Sequence numbers can change between sessions. Validate the entire UIDL
// mapping before issuing any RETR, then use sequence only within this session.
func parseUIDL(raw []byte) ([]popEntry, error) {
	var entries []popEntry
	numbers := map[int]bool{}
	uids := map[string]bool{}
	for line := range bytes.Lines(raw) {
		fields := bytes.Fields(line)
		if len(fields) != 2 || len(fields[1]) > 70 || len(entries) >= 100000 {
			return nil, errPOPList
		}
		n, err := strconv.ParseUint(string(fields[0]), 10, 31)
		if err != nil || n == 0 || numbers[int(n)] || uids[string(fields[1])] {
			return nil, errPOPList
		}
		for _, b := range fields[1] {
			if b < 0x21 || b > 0x7e {
				return nil, errPOPList
			}
		}
		uid := string(fields[1])
		numbers[int(n)], uids[uid] = true, true
		entries = append(entries, popEntry{int(n), uid})
	}
	slices.SortFunc(entries, func(a, b popEntry) int { return cmp.Compare(b.number, a.number) })
	return entries, nil
}

func (p *popSession) list() ([]popEntry, error) {
	if _, ok := p.command("UIDL"); !ok {
		return nil, errPOPUIDL
	}
	data, err := io.ReadAll(io.LimitReader(p.DotReader(), popListLimit+1))
	if err != nil || len(data) > popListLimit {
		return nil, errPOPList
	}
	entries, err := parseUIDL(data)
	for i, e := range entries {
		entries[i].uid = fmt.Sprintf("pop-%x", sha256.Sum256([]byte(p.namespace+e.uid)))
	}
	return entries, err
}

func (p *popSession) size(number string) (uint64, error) {
	line, ok := p.command("LIST " + number)
	parts := strings.Fields(line)
	if !ok || len(parts) < 3 || parts[1] != number {
		return 0, errPOPRead
	}
	size, err := strconv.ParseUint(parts[2], 10, 63)
	if err != nil {
		return 0, errPOPRead
	}
	return size, nil
}

func (p *popSession) retrieve(number string, limit int) ([]byte, error) {
	if _, ok := p.command("RETR " + number); !ok {
		return nil, errPOPRead
	}
	// LIST is advisory. Bound the response even if the server understates it.
	limit = min(limit, popMessageLimit)
	raw, err := io.ReadAll(io.LimitReader(p.DotReader(), int64(limit)+1))
	if err != nil || len(raw) > limit {
		return nil, errPOPRead
	}
	return raw, nil
}

// IsPOPID distinguishes received copies from local drafts and SMTP submissions.
func IsPOPID(id string) bool {
	digest, ok := strings.CutPrefix(id, "pop-")
	return ok && len(digest) == 2*sha256.Size && strings.Trim(digest, "0123456789abcdef") == ""
}

// ReadOriginal is only used for an explicit reload. POP sequence numbers
// expire on disconnect, so match the account-scoped UIDL in this session.
func ReadOriginal(ctx context.Context, a Account, key, id string) (Message, error) {
	if a.Protocol != "pop3" {
		return Read(ctx, a, key, id)
	}
	if key != "inbox" || !IsPOPID(id) {
		return Message{}, ErrPOPOriginal
	}
	p, err := connectPOP(ctx, a)
	if err != nil {
		return Message{}, err
	}
	defer p.close()
	entries, err := p.list()
	if err != nil {
		return Message{}, err
	}
	i := slices.IndexFunc(entries, func(e popEntry) bool { return e.uid == id })
	if i < 0 {
		p.quit()
		return Message{}, ErrPOPOriginal
	}
	number := strconv.Itoa(entries[i].number)
	size, err := p.size(number)
	if err != nil {
		return Message{}, err
	}
	if size > popMessageLimit {
		p.quit()
		return Message{}, errors.New(popOversized)
	}
	raw, err := p.retrieve(number, popMessageLimit)
	if err != nil {
		return Message{}, err
	}
	p.quit()
	m := Message{ID: id, Folder: "inbox"}
	m.parsePOP(raw)
	return m, nil
}

// FetchPOP downloads copies only. No operation marks messages for deletion.
// A failed batch can be retried with the same known IDs. The caller persists
// returned IDs even for moved messages so local changes survive later polls.
func FetchPOP(ctx context.Context, a Account, known map[string]bool) ([]Message, error) {
	return FetchPOPBatch(ctx, a, known, nil)
}

// FetchPOPBatch optionally records the whole UIDL snapshot, including older
// mail that won't fit in this download. Those IDs are not new on later pages.
func FetchPOPBatch(ctx context.Context, a Account, known map[string]bool, snapshot *[]string) ([]Message, error) {
	p, err := connectPOP(ctx, a)
	if err != nil {
		return nil, err
	}
	defer p.close()
	entries, err := p.list()
	if err != nil {
		return nil, err
	}
	if snapshot != nil {
		for _, e := range entries {
			if !known[e.uid] {
				*snapshot = append(*snapshot, e.uid)
			}
		}
	}
	out := make([]Message, 0, min(len(entries), popBatchCount))
	// A common fallback preserves sequence order when a stable date sort is
	// later applied to messages with missing or invalid Date headers.
	received := time.Now()
	left := popBatchLimit
	for _, e := range entries {
		if ctx.Err() != nil {
			return nil, errPOPRead
		}
		if len(out) == popBatchCount || left == 0 {
			break
		}
		id := e.uid
		if known[id] {
			continue
		}
		number := strconv.Itoa(e.number)
		size, err := p.size(number)
		if err != nil {
			return nil, err
		}
		m := Message{ID: id, Folder: "inbox", Unread: true, Date: received}
		if size > popMessageLimit {
			// Remember the UID so a large item cannot block older messages.
			m.Warning = popOversized
			out = append(out, m)
			continue
		}
		if size > uint64(left) {
			break
		}
		raw, err := p.retrieve(number, left)
		if err != nil {
			return nil, err
		}
		left -= max(len(raw), int(size))
		m.parsePOP(raw)
		out = append(out, m)
	}
	p.quit()
	return out, nil
}

func (m *Message) parsePOP(raw []byte) {
	reader, _ := mail.CreateReader(bytes.NewReader(raw))
	if reader == nil {
		m.Warning = "邮件内容无法解析，请在原邮箱查看"
		return
	}
	defer reader.Close()
	h := &reader.Header
	m.Subject, _ = h.Subject()
	if from, _ := h.AddressList("From"); len(from) > 0 {
		m.From, m.FromName = from[0].Address, from[0].Name
	}
	addresses := func(key string) string {
		list, _ := h.AddressList(key)
		var values []string
		for _, address := range list {
			values = append(values, address.Address)
		}
		return strings.Join(values, ", ")
	}
	m.To, m.Cc, m.Bcc = addresses("To"), addresses("Cc"), addresses("Bcc")
	if date, err := h.Date(); err == nil && !date.IsZero() {
		// Reject malformed time zones which cannot be persisted in JSON.
		if _, err := date.MarshalJSON(); err == nil {
			m.Date = date
		}
	}
	m.readMIME(reader, true)
	m.Full = m.Warning == ""
	m.Markdown = ""
	m.Preview = preview(m.Body)
}
