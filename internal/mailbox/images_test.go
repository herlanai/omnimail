package mailbox

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-message"
)

const pixelPNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+cCisAAAAASUVORK5CYII="

func TestInlineImagesOnWire(t *testing.T) {
	m := richMessage()
	m.From = "writer@example.org"
	m.HTML += `<img src="` + pixelPNG + `" alt="一 &amp; 二"><img src='` + pixelPNG + `'/><img src="https://example.invalid/photo.png">`
	m.Markdown += "\n![图](" + pixelPNG + ")"
	wire, _, err := encodeMessage(m, "test@example.org", true)
	if err != nil {
		t.Fatal(err)
	}
	root, err := message.Read(bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	var tree []string
	var content, cid string
	err = root.Walk(func(path []int, e *message.Entity, err error) error {
		if err != nil {
			return err
		}
		kind, params, err := e.Header.ContentType()
		if err != nil {
			return err
		}
		tree = append(tree, fmt.Sprint(path)+" "+kind)
		switch kind {
		case "multipart/related":
			if params["type"] != "text/html" {
				t.Fatal("missing HTML root type")
			}
		case "text/html":
			b, err := io.ReadAll(e.Body)
			if err != nil {
				return err
			}
			content = string(b)
		case "image/png":
			cid = strings.Trim(e.Header.Get("Content-ID"), "<>")
			disp, _, _ := e.Header.ContentDisposition()
			data, err := io.ReadAll(e.Body)
			if err != nil {
				return err
			}
			if disp != "inline" || "data:image/png;base64,"+base64.StdEncoding.EncodeToString(data) != pixelPNG {
				t.Fatal("wrong image bytes or disposition")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"[] multipart/mixed", "[0] multipart/alternative", "[0 0] text/plain", "[0 1] multipart/related", "[0 1 0] text/html", "[0 1 1] image/png", "[1] application/octet-stream"}
	if !slices.Equal(tree, want) {
		t.Fatalf("wrong MIME tree: %v", tree)
	}
	if cid == "" || strings.Count(content, "cid:"+cid) != 2 || strings.Contains(content, "data:image") ||
		!strings.Contains(content, "https://example.invalid/photo.png") || !strings.Contains(content, "一 &amp; 二") {
		t.Fatalf("bad HTML rewrite: %q", content)
	}
}

func TestInlineDraftReopens(t *testing.T) {
	m := richMessage()
	m.From, m.Folder = "writer@example.org", "drafts"
	m.HTML += `<img src="` + pixelPNG + `">`
	m.Markdown += "\n\n![图](" + pixelPNG + ")"
	for _, files := range [][]Attachment{nil, m.Attachments} {
		m.Attachments = files
		raw, err := encodeDraft(m, "omnimail.test@omnimail.local")
		if err != nil {
			t.Fatal(err)
		}
		var result Message
		result.parseContent(raw, true)
		if result.Warning != "" || result.HTML != "" || !strings.Contains(result.RichBody, pixelPNG) || result.Body != m.Body || result.Markdown != m.Markdown ||
			!slices.Equal(result.Attachments, m.Attachments) {
			t.Fatal("image was lost, raw HTML exposed, or CID duplicated as an attachment")
		}
	}
}

func TestInlineImageLimits(t *testing.T) {
	tag := func(kind string, data []byte) string {
		return `<img src="data:` + kind + ";base64," + base64.StdEncoding.EncodeToString(data) + `">`
	}
	for kind, signature := range map[string]string{
		"image/png": "\x89PNG\r\n\x1a\n", "image/gif": "GIF89a", "image/jpeg": "\xff\xd8\xff", "image/webp": "RIFF\x00\x00\x00\x00WEBPVP8 ",
	} {
		if err := ValidateInlineImages(tag(kind, []byte(signature))); err != nil {
			t.Fatalf("%s signature: %v", kind, err)
		}
	}
	for _, input := range []string{tag("image/svg+xml", []byte("<svg/>")), tag("image/jpeg", []byte("GIF89a")), `<img src="data:image/png;base64,???">`, `<img src="data:image/gif,not-base64">`} {
		if !errors.Is(ValidateInlineImages(input), errImage) {
			t.Fatal("invalid image accepted")
		}
	}
	full := make([]byte, inlineBytes)
	copy(full, "GIF89a")
	input := tag("image/gif", full)
	if !errors.Is(ValidateInlineImages(input+`<img src="`+pixelPNG+`">`), errImageSize) {
		t.Fatal("inline byte limit not enforced")
	}
	m := richMessage()
	m.From, m.Folder = "writer@example.org", "drafts"
	m.HTML += input
	m.Markdown += "\n![](" + "data:image/gif;base64," + base64.StdEncoding.EncodeToString(full) + ")"
	m.Attachments = []Attachment{{Name: "full.bin", Data: base64.StdEncoding.EncodeToString(make([]byte, attachmentBytes))}}
	if _, err := encodeDraft(m, "omnimail.test@omnimail.local"); err != nil {
		t.Fatalf("independent image and attachment quotas: %v", err)
	}
}
