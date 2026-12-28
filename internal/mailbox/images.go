package mailbox

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"

	"golang.org/x/net/html"
)

const (
	inlineBytes    = 1 << 20
	imageCIDPrefix = "omnimail-image-"
)

var (
	errImage     = errors.New("请插入有效的 PNG、JPEG、GIF 或 WebP 图片")
	errImageSize = errors.New("正文图片总大小不能超过 1 MB")
)

type inlineImage struct {
	contentID string
	kind      string
	data      []byte
}

// ValidateInlineImages applies the same rules to local examples as to messages
// prepared for an IMAP or SMTP server.
func ValidateInlineImages(source string) error {
	_, _, err := embedImages(source)
	return err
}

// Only transform embedded image sources. Never fetch external URLs, or
// rewrite text, styles and other attributes that happen to contain data URIs.
func embedImages(source string) (string, []inlineImage, error) {
	if source == "" {
		return "", nil, nil
	}
	seen := make(map[[32]byte]string)
	var images []inlineImage
	left := inlineBytes
	z := html.NewTokenizer(strings.NewReader(source))
	var out strings.Builder
	for {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() != io.EOF {
				return "", nil, errImage
			}
			return out.String(), images, nil
		case html.StartTagToken, html.SelfClosingTagToken:
			// Token() may normalize the tokenizer buffer in place.
			raw := string(z.Raw())
			token := z.Token()
			if token.Data == "img" {
				for i, attr := range token.Attr {
					src := strings.TrimSpace(attr.Val)
					if attr.Key != "src" || len(src) < 5 || !strings.EqualFold(src[:5], "data:") {
						continue
					}
					kind, data, err := decodeImage(src[5:])
					if err != nil {
						return "", nil, err
					}
					key := sha256.Sum256(data)
					id := seen[key]
					if id == "" {
						left -= len(data)
						if left < 0 {
							return "", nil, errImageSize
						}
						id = imageCIDPrefix + rand.Text() + "@omnimail.local"
						seen[key] = id
						images = append(images, inlineImage{id, kind, data})
					}
					token.Attr[i].Val = "cid:" + id
					raw = token.String()
				}
			}
			out.WriteString(raw)
		default:
			out.Write(z.Raw())
		}
	}
}

func decodeImage(source string) (string, []byte, error) {
	meta, payload, ok := strings.Cut(source, ",")
	kind, encoded := strings.CutSuffix(strings.ToLower(meta), ";base64")
	if !ok || !encoded {
		return "", nil, errImage
	}
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return "", nil, errImage
	}
	if len(payload) > base64.StdEncoding.EncodedLen(inlineBytes) {
		return "", nil, errImageSize
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || http.DetectContentType(data) != kind {
		return "", nil, errImage
	}
	return kind, data, nil
}
