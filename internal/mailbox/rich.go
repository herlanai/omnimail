package mailbox

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

const richLimit = 2 << 20

// SafeHTML produces a read-only fragment for a local draft or sent message.
// Remote mail uses the same policy with its own bounded MIME image map.
func SafeHTML(source string) string {
	return cleanRichBody(source, relatedImages{}, false)
}

// IsWebLink validates the original destination before either rendering a
// message link or handing it to the OS. Never resolve a relative URL against
// the application's loopback origin, or allow a different system handler.
func IsWebLink(raw string) bool {
	if raw == "" || len(raw) > 8192 || !utf8.ValidString(raw) || strings.ContainsAny(raw, "\\\"<>") ||
		strings.IndexFunc(raw, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
		}) >= 0 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if p := u.Port(); p != "" {
		if port, err := strconv.ParseUint(p, 10, 16); err != nil || port == 0 {
			return false
		}
	}
	host := u.Hostname()
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(host)
		return err == nil && ip.Is6() && ip.Zone() == ""
	}
	return !strings.ContainsAny(host, "[]:%") && !strings.HasPrefix(host, ".") && !strings.Contains(host, "..")
}

func linkFragment(href string) string {
	const maxName = 512
	if !strings.HasPrefix(href, "#") || len(href) > 1+3*maxName { // '#' plus percent-encoded bytes
		return ""
	}
	name, err := url.PathUnescape(href[1:])
	if err != nil || len(name) > maxName || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ""
	}
	return name
}

func readerHref(n *html.Node) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == "href" {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

// Only preserve names referenced by local links. The display layer chooses
// its own IDs; sender-supplied names cannot collide with application controls.
func writeReaderAnchor(out *strings.Builder, n *html.Node, targets map[string]bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && (a.Key == "id" || a.Key == "data-reader-anchor" || n.Data == "a" && a.Key == "name") && targets[a.Val] {
			out.WriteString(` data-reader-anchor="` + html.EscapeString(a.Val) + `"`)
			delete(targets, a.Val)
			return
		}
	}
}

// Only raster data verified locally may become an image source. CID and
// Content-Location are lookup keys, never browser-visible URLs.
type readerImage struct {
	uri           string
	bytes, pixels int
}

func rasterImage(data []byte) readerImage {
	if len(data) == 0 || len(data) > inlineBytes {
		return readerImage{}
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 {
		return readerImage{}
	}
	switch kind {
	case "png", "jpeg", "gif", "webp":
		return readerImage{
			uri:   "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(data),
			bytes: len(data), pixels: config.Width * config.Height,
		}
	}
	return readerImage{}
}

type relatedImages struct {
	images map[string]readerImage
	size   int
}

func (r *relatedImages) readPart(cid, location string, src io.Reader) {
	data, err := io.ReadAll(io.LimitReader(src, int64(inlineBytes-r.size)+1))
	if err == nil {
		r.add(cid, location, data)
	}
}

func (r *relatedImages) add(cid, location string, data []byte) {
	if (cid == "" && location == "") || len(r.images) >= 64 || len(data) > inlineBytes-r.size {
		return
	}
	img := rasterImage(data)
	if img.uri == "" {
		return
	}
	if r.images == nil {
		r.images = make(map[string]readerImage)
	}
	r.size += img.bytes
	if cid != "" {
		r.images["cid:"+cid] = img
	}
	if location != "" {
		r.images[location] = img
	}
}

func (r *relatedImages) lookup(source string) readerImage {
	src := strings.TrimSpace(source)
	if len(src) >= 4 && strings.EqualFold(src[:4], "cid:") {
		if key, err := url.PathUnescape(strings.Trim(src[4:], " <>")); err == nil {
			return r.images["cid:"+key]
		}
	}
	if len(src) >= 5 && strings.EqualFold(src[:5], "data:") {
		if _, data, err := decodeImage(src[5:]); err == nil {
			return rasterImage(data)
		}
	}
	return r.images[src]
}

// Newsletter previews are meant for a mailbox list. Remove them before
// stripping selector names and CSS so they cannot reappear in the body.
func hiddenReaderNode(n *html.Node) bool {
	for _, attr := range n.Attr {
		if attr.Namespace != "" {
			continue
		}
		switch attr.Key {
		case "hidden":
			return true
		case "class", "id":
			for name := range strings.FieldsSeq(strings.ToLower(attr.Val)) {
				switch name {
				case "preheader", "preheader-text", "email-preheader", "mcnpreviewtext", "mj-preview":
					return true
				}
			}
		case "style":
			var clipped, collapsed bool
			for pair := range strings.SplitSeq(strings.ToLower(attr.Val), ";") {
				key, value, ok := strings.Cut(pair, ":")
				if !ok {
					continue
				}
				value, _, _ = strings.Cut(value, "!")
				value = strings.TrimSpace(value)
				switch strings.TrimSpace(key) {
				case "display":
					if value == "none" {
						return true
					}
				case "visibility":
					if value == "hidden" || value == "collapse" {
						return true
					}
				case "opacity":
					if value == "0" || value == "0.0" {
						return true
					}
				case "max-height":
					collapsed = value == "0" || value == "0px"
				case "overflow", "overflow-y":
					clipped = value == "hidden" || value == "clip"
				}
			}
			if clipped && collapsed {
				return true
			}
		}
	}
	return false
}

// Reconstruct the fragment from a small grammar. Only locally verified
// raster images get src. A remote candidate is always inert metadata.
func cleanRichBody(source string, images relatedImages, incoming bool) string {
	if source == "" || len(source) > richLimit {
		return ""
	}
	// A short message can still contain hundreds of thousands of tiny tags.
	// Bound DOM construction before parsing the full tree.
	tokens := html.NewTokenizer(strings.NewReader(source))
	for count := 0; tokens.Next() != html.ErrorToken; count++ {
		if count >= 32000 {
			return ""
		}
	}
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return ""
	}
	rules := readStyleRules(doc)
	targets := make(map[string]bool)
	for n := range doc.Descendants() {
		if n.Data == "a" && n.Namespace == "" {
			if name := linkFragment(readerHref(n)); name != "" {
				targets[name] = true
			}
		}
	}
	var out strings.Builder
	visible := false
	remaining, pixels, count, remoteLeft := inlineBytes, 12_000_000, 64, 32
	var visit func(*html.Node, string)
	visit = func(n *html.Node, cellPadding string) {
		if n.Namespace != "" || out.Len() > richLimit {
			return
		}
		if n.Type == html.TextNode {
			out.WriteString(html.EscapeString(n.Data))
			visible = visible || strings.TrimSpace(n.Data) != ""
			return
		}
		if n.Type != html.ElementNode && n.Type != html.DocumentNode {
			return
		}
		rule := rules.match(n)
		if rule.hidden || hiddenReaderNode(n) {
			return
		}
		tag := n.Data
		var href string
		switch tag {
		case "head", "title", "style", "script", "noscript", "template", "iframe", "frame", "object", "embed",
			"audio", "video", "canvas", "form", "button", "input", "textarea", "select", "svg", "math":
			return
		case "img":
			alt := html.EscapeString(imageAttr(n, "alt"))
			img, remote := images.readerSource(n, incoming)
			switch {
			case count > 0 && img.uri != "" && img.bytes <= remaining && img.pixels <= pixels:
				remaining -= img.bytes
				pixels -= img.pixels
				out.WriteString(`<img src="`)
				out.WriteString(img.uri)
			case count > 0 && remoteLeft > 0 && remote != "" && !tinyImage(n, rule.css):
				remoteLeft--
				out.WriteString(`<img data-reader-image="`)
				out.WriteString(html.EscapeString(remote))
			default:
				out.WriteString(alt)
				visible = visible || strings.TrimSpace(alt) != ""
				return
			}
			count--
			out.WriteString(`" alt="` + alt + `"`)
			if width, _ := strconv.Atoi(imageAttr(n, "width")); width > 0 && width <= 2000 {
				out.WriteString(` width="` + strconv.Itoa(width) + `"`)
			}
			writeReaderAnchor(&out, n, targets)
			writeRichAttributes(&out, n, rule.css, "")
			out.WriteByte('>')
			visible = true
			return
		case "br":
			out.WriteString("<br")
			writeReaderAnchor(&out, n, targets)
			out.WriteByte('>')
			return
		case "hr":
			out.WriteString("<hr")
			writeReaderAnchor(&out, n, targets)
			writeRichAttributes(&out, n, rule.css, "")
			out.WriteByte('>')
			return
		case "body":
			// html.Parse also synthesizes a body for every fragment. Only
			// wrap it when actual sender formatting needs to be inherited.
			var attrs strings.Builder
			writeReaderAnchor(&attrs, n, targets)
			writeRichAttributes(&attrs, n, rule.css, "")
			if attrs.Len() > 0 {
				out.WriteString("<div" + attrs.String() + ">")
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				visit(c, "")
			}
			if attrs.Len() > 0 {
				out.WriteString("</div>")
			}
			return
		case "p", "div", "span", "blockquote", "pre", "code", "b", "strong", "em", "i", "u", "s", "del", "small",
			"sub", "sup", "mark", "abbr", "kbd", "strike", "center", "h1", "h2", "h3", "h4", "h5", "h6", "ol", "ul", "li", "dl", "dt", "dd",
			"table", "caption", "colgroup", "col", "thead", "tbody", "tfoot", "tr", "td", "th", "figure", "figcaption":
		case "a":
			href = readerHref(n)
			if linkFragment(href) == "" && !IsWebLink(href) {
				tag, href = "span", ""
			}
		case "font":
			tag = "span"
		case "section", "article", "main", "header", "footer", "address":
			tag = "div"
		default:
			tag = "" // Unwrap unknown elements, preserving readable child text.
		}
		if tag != "" {
			out.WriteString("<" + tag)
			if href != "" {
				out.WriteString(` href="` + html.EscapeString(href) + `"`)
			}
			writeReaderAnchor(&out, n, targets)
			if n.Data == "table" {
				cellPadding = ""
				for _, a := range n.Attr {
					if a.Namespace == "" && a.Key == "cellpadding" {
						cellPadding = readerPixels(a.Val)
					}
				}
			}
			writeRichAttributes(&out, n, rule.css, cellPadding)
			out.WriteByte('>')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c, cellPadding)
		}
		if tag != "" && tag != "col" {
			out.WriteString("</" + tag + ">")
		}
	}
	visit(doc, "")
	if !visible || out.Len() > richLimit {
		return ""
	}
	return strings.TrimSpace(out.String())
}
