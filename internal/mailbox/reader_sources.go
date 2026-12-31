package mailbox

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func imageAttr(n *html.Node, key string) string {
	for _, attr := range n.Attr {
		if attr.Namespace == "" && attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

// Pick the first candidate without copying the sender's srcset into the
// document. Commas can be part of an image URL, including data URIs.
func firstImageCandidate(set string) string {
	set = strings.TrimSpace(set)
	if end := strings.IndexAny(set, " \t\r\n\f"); end >= 0 {
		set = set[:end]
	}
	return strings.TrimRight(set, ",")
}

func (r relatedImages) readerSource(n *html.Node, incoming bool) (readerImage, string) {
	src := strings.TrimSpace(imageAttr(n, "src"))
	if !incoming {
		// A second pass may retain an existing marker, but must not turn a
		// URL in a local draft or a raw snapshot into a new marker.
		if raw := imageAttr(n, "data-reader-image"); src == "" && IsRemoteImageURL(raw) {
			return readerImage{}, raw
		}
		return r.lookup(src), ""
	}
	sources := []string{src, imageAttr(n, "data-src"), imageAttr(n, "data-original"),
		imageAttr(n, "data-lazy-src"), firstImageCandidate(imageAttr(n, "srcset")),
		firstImageCandidate(imageAttr(n, "data-srcset"))}
	if n.Parent != nil && n.Parent.Data == "picture" {
		// A malformed picture can contain many img siblings. Don't scan
		// through another image, or repeatedly traverse the whole picture.
		var candidate string
		for child := n.PrevSibling; child != nil; child = child.PrevSibling {
			if child.Type != html.ElementNode {
				continue
			}
			if child.Data != "source" {
				break
			}
			if child.Namespace == "" && !hiddenReaderNode(child) {
				if raw := firstImageCandidate(imageAttr(child, "srcset")); raw != "" {
					candidate = raw
				}
			}
		}
		sources = append(sources, candidate)
	}
	var remote string
	var placeholder readerImage
	for _, candidate := range sources {
		raw := strings.TrimSpace(candidate)
		if raw == "" {
			continue
		}
		// Prefer an embedded part even if its Content-Location is an
		// absolute URL, or the newsletter supplied an external fallback.
		if local := r.lookup(raw); local.uri != "" {
			if local.pixels == 1 && len(raw) >= 5 && strings.EqualFold(raw[:5], "data:") {
				// A one-pixel data URI commonly stands in for a lazy image.
				placeholder = local
				continue
			}
			return local, ""
		}
		if strings.HasPrefix(raw, "//") {
			raw = "https:" + raw
		}
		if remote == "" && IsRemoteImageURL(raw) {
			remote = raw
		}
	}
	if remote != "" {
		return readerImage{}, remote
	}
	return placeholder, ""
}

// Ignore explicitly tiny remote pixels and spacers. Normal images often
// specify only one dimension, so missing or percentage sizes aren't zero.
func tinyImage(n *html.Node, rules string) bool {
	tiny := func(size string) bool {
		size, _, _ = strings.Cut(strings.ToLower(size), "!")
		value, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(size), "px"), 64)
		return err == nil && value <= 1
	}
	if tiny(imageAttr(n, "width")) || tiny(imageAttr(n, "height")) {
		return true
	}
	for _, style := range []string{rules, imageAttr(n, "style")} {
		for decl := range strings.SplitSeq(style, ";") {
			key, value, _ := strings.Cut(decl, ":")
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "width", "height", "max-width", "max-height":
				if tiny(value) {
					return true
				}
			}
		}
	}
	return false
}
