package mailcli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/herlanai/omnimail/internal/mailbox"
)

const (
	maxBody            = 256 << 10
	maxJSON            = 2 << 20
	maxAttachmentBytes = 5 << 20
)

var errOptions = errors.New("invalid, missing or repeated command option")

// Parse accepts only explicit CLI switches for actions. Stdin can describe a
// letter, never authorize delivery or select an existing draft for replacement.
func Parse(args []string, stdin io.Reader) (Request, error) {
	if len(args) == 0 {
		return Request{}, errors.New("expected accounts, draft or send")
	}
	r := Request{Command: args[0]}
	switch r.Command {
	case "accounts":
		if len(args) != 1 {
			return Request{}, errors.New("accounts takes no options")
		}
		return r, nil
	case "draft", "send":
	default:
		return Request{}, errors.New("expected accounts, draft or send")
	}

	l := &r.Letter
	fields := map[string]*string{
		"from": &l.From, "to": &l.To, "cc": &l.Cc, "bcc": &l.Bcc, "subject": &l.Subject, "body": &l.Body,
	}
	var paths []string
	var bodyFile string
	seen := make(map[string]bool)
	for i := 1; i < len(args); i++ {
		option, value, inline := strings.Cut(args[i], "=")
		name, ok := strings.CutPrefix(option, "--")
		repeat := name == "to" || name == "cc" || name == "bcc" || name == "attach"
		if !ok || (seen[name] && !repeat) {
			return Request{}, errOptions
		}
		seen[name] = true
		switch name {
		case "json", "confirm", "dry-run":
			if inline || (name != "json" && r.Command != "send") {
				return Request{}, errOptions
			}
			continue
		}
		if !inline {
			i++
			if i == len(args) || strings.HasPrefix(args[i], "--") {
				return Request{}, errOptions
			}
			value = args[i]
		}
		switch name {
		case "attach":
			paths = append(paths, value)
		case "body-file":
			bodyFile = value
		default:
			field := fields[name]
			if field == nil {
				return Request{}, errOptions
			}
			if repeat && *field != "" {
				*field += ", "
			}
			*field += value
		}
	}
	r.Confirm, r.DryRun = seen["confirm"], seen["dry-run"]
	if r.Confirm && r.DryRun {
		return Request{}, errors.New("choose either --confirm or --dry-run")
	}
	if seen["json"] {
		for name := range seen {
			if name != "json" && name != "confirm" && name != "dry-run" {
				return Request{}, errors.New("--json cannot be combined with letter options")
			}
		}
		data, ok := readBounded(stdin, maxJSON)
		if !ok || !utf8.Valid(data) || !decodeLetter(data, fields, &paths) {
			return Request{}, errors.New("expected one UTF-8 JSON letter up to 2 MiB with valid fields")
		}
	}
	for _, header := range []string{l.From, l.To, l.Cc, l.Bcc, l.Subject} {
		if !utf8.ValidString(header) || strings.ContainsAny(header, "\x00\r\n") {
			return Request{}, errors.New("message headers must be single-line UTF-8 text")
		}
	}
	l.From = strings.TrimSpace(l.From)
	if l.From == "" {
		return Request{}, errors.New("a sender address is required (--from or JSON from)")
	}
	if seen["body-file"] {
		if seen["body"] {
			return Request{}, errors.New("choose either --body or --body-file")
		}
		var data []byte
		var ok bool
		if bodyFile == "-" {
			data, ok = readBounded(stdin, maxBody)
		} else {
			data, ok = readRegular(bodyFile, maxBody)
		}
		if !ok {
			return Request{}, errors.New("cannot read body file or body exceeds 256 KiB")
		}
		l.Body = string(data)
	}
	if len(l.Body) > maxBody || !utf8.ValidString(l.Body) {
		return Request{}, errors.New("body must be UTF-8 text up to 256 KiB")
	}
	if len(paths) > 20 {
		return Request{}, errors.New("at most 20 attachments are allowed")
	}
	remaining := maxAttachmentBytes
	for _, path := range paths {
		data, ok := readRegular(path, remaining)
		if !ok || !utf8.ValidString(filepath.Base(path)) {
			return Request{}, errors.New("attachments must be readable regular files totaling at most 5 MiB")
		}
		remaining -= len(data)
		l.Attachments = append(l.Attachments, mailbox.Attachment{Name: filepath.Base(path), Data: base64.StdEncoding.EncodeToString(data)})
	}
	return r, nil
}

// Decode keys explicitly. Decoding directly into a struct would accept
// case variants, duplicate keys and null in place of a string.
func decodeLetter(data []byte, fields map[string]*string, paths *[]string) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return false
	}
	for d.More() {
		k, err := d.Token()
		name, ok := k.(string)
		if err != nil || !ok {
			return false
		}
		if name == "attachments" {
			if *paths != nil || d.Decode(paths) != nil || *paths == nil {
				return false
			}
			continue
		}
		field := fields[name]
		if field == nil {
			return false
		}
		value, err := d.Token()
		text, ok := value.(string)
		if err != nil || !ok {
			return false
		}
		*field = text
		delete(fields, name)
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

func readBounded(r io.Reader, limit int) ([]byte, bool) {
	if r == nil {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	return data, err == nil && len(data) <= limit
}

func readRegular(path string, limit int) ([]byte, bool) {
	// Check before opening to avoid blocking on a FIFO.
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	if current, err := f.Stat(); err != nil || !os.SameFile(info, current) {
		return nil, false
	}
	return readBounded(f, limit)
}
