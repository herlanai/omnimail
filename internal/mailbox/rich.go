package mailbox

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

const richLimit = 2 << 20

// SafeHTML produces a read-only fragment for a local draft or sent message.
// Remote mail uses the same policy with its own bounded MIME image map.
func SafeHTML(source string) string {
	return cleanRichBody(source, relatedImages{})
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

// Reconstruct the fragment from a small grammar. No raw tokens, namespaced
// nodes, arbitrary CSS or URL-bearing attributes are copied from the sender.
func cleanRichBody(source string, images relatedImages) string {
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
	var out strings.Builder
	visible := false
	remaining, pixels, count := inlineBytes, 12_000_000, 64
	var visit func(*html.Node)
	visit = func(n *html.Node) {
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
		if hiddenReaderNode(n) {
			return
		}
		tag := n.Data
		switch tag {
		case "head", "title", "style", "script", "noscript", "template", "iframe", "frame", "object", "embed",
			"audio", "video", "canvas", "form", "button", "input", "textarea", "select", "svg", "math":
			return
		case "img":
			var src, alt string
			var width int
			for _, a := range n.Attr {
				switch a.Key {
				case "src":
					src = a.Val
				case "alt":
					alt = html.EscapeString(a.Val)
				case "width":
					width, _ = strconv.Atoi(a.Val)
				}
			}
			img := images.lookup(src)
			if img.uri == "" || img.bytes > remaining || img.pixels > pixels || count == 0 {
				out.WriteString(alt)
				visible = visible || strings.TrimSpace(alt) != ""
				return
			}
			remaining -= img.bytes
			pixels -= img.pixels
			count--
			out.WriteString(`<img src="`)
			out.WriteString(img.uri)
			out.WriteString(`" alt="` + alt + `"`)
			if width > 0 && width <= 2000 {
				out.WriteString(` width="` + strconv.Itoa(width) + `"`)
			}
			out.WriteByte('>')
			visible = true
			return
		case "br", "hr":
			out.WriteString("<" + tag + ">")
			return
		case "p", "div", "span", "blockquote", "pre", "code", "b", "strong", "em", "i", "u", "s", "del", "small",
			"sub", "sup", "mark", "abbr", "kbd", "strike", "center", "h1", "h2", "h3", "h4", "h5", "h6", "ol", "ul", "li", "dl", "dt", "dd",
			"table", "caption", "thead", "tbody", "tfoot", "tr", "td", "th", "figure", "figcaption":
		case "font", "a":
			tag = "span"
		case "section", "article", "main", "header", "footer", "address":
			tag = "div"
		default:
			tag = "" // Unwrap unknown elements, preserving readable child text.
		}
		if tag != "" {
			out.WriteString("<" + tag)
			writeRichAttributes(&out, n)
			out.WriteByte('>')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
		if tag != "" {
			out.WriteString("</" + tag + ">")
		}
	}
	visit(doc)
	if !visible || out.Len() > richLimit {
		return ""
	}
	return strings.TrimSpace(out.String())
}

func writeRichAttributes(out *strings.Builder, n *html.Node) {
	var style strings.Builder
	addStyle := func(key, value string) {
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.ToLower(strings.TrimSpace(value))
		if key == "background" {
			key = "background-color"
		}
		if allowed := readerStyles[key]; allowed != nil && allowed.MatchString(value) {
			style.WriteString(key + ":" + value + ";")
		}
	}
	for _, attr := range n.Attr {
		if attr.Namespace != "" || len(attr.Val) > 2048 {
			continue
		}
		switch attr.Key {
		case "role":
			if n.Data == "table" {
				switch strings.ToLower(strings.TrimSpace(attr.Val)) {
				case "presentation", "none":
					out.WriteString(` role="presentation"`)
				case "table":
					out.WriteString(` role="table"`)
				}
			}
		case "style":
			for pair := range strings.SplitSeq(attr.Val, ";") {
				if key, value, ok := strings.Cut(pair, ":"); ok {
					addStyle(key, value)
				}
			}
		case "align":
			addStyle("text-align", attr.Val)
		case "valign":
			addStyle("vertical-align", attr.Val)
		case "bgcolor":
			addStyle("background-color", attr.Val)
		case "color":
			addStyle("color", attr.Val)
		case "dir":
			if attr.Val == "rtl" || attr.Val == "ltr" || attr.Val == "auto" {
				out.WriteString(` dir="` + attr.Val + `"`)
			}
		case "colspan", "rowspan":
			span, err := strconv.Atoi(attr.Val)
			if err == nil && span > 0 && span <= 64 && (n.Data == "th" || n.Data == "td") {
				out.WriteString(" " + attr.Key + `="` + strconv.Itoa(span) + `"`)
			}
		}
	}
	if style.Len() != 0 {
		out.WriteString(` style="` + html.EscapeString(style.String()) + `"`)
	}
}

// Full-value patterns exclude url(), CSS escapes, comments, custom properties,
// hidden/positioned content and external font loading.
var (
	readerColor  = regexp.MustCompile(`^(?:#[a-f0-9]{3,4}|#[a-f0-9]{6}|#[a-f0-9]{8}|rgba?\([0-9., %]{5,32}\)|black|white|gray|red|green|blue|navy|teal|orange|purple|transparent)$`)
	readerSpace  = regexp.MustCompile(`^(?:0|[1-9][0-9]?px)(?: (?:0|[1-9][0-9]?px)){0,3}$`)
	readerStyles = map[string]*regexp.Regexp{
		"color":            readerColor,
		"background-color": readerColor,
		"font-size":        regexp.MustCompile(`^(?:(?:[1-3][0-9]|4[0-8])px|(?:[89]|1[0-9]|2[0-9])pt)$`),
		"font-style":       regexp.MustCompile(`^(?:normal|italic|oblique)$`),
		"font-weight":      regexp.MustCompile(`^(?:[1-9]00|normal|bold|bolder|lighter)$`),
		"font-family":      regexp.MustCompile(`^(?:sans-serif|serif|monospace)$`),
		"line-height":      regexp.MustCompile(`^(?:[12](?:\.[0-9]{1,2})?|[1-4][0-9]px)$`),
		"text-decoration":  regexp.MustCompile(`^(?:none|underline|line-through)$`),
		"text-align":       regexp.MustCompile(`^(?:left|center|right|justify|start|end)$`),
		"vertical-align":   regexp.MustCompile(`^(?:top|middle|bottom|baseline|sub|super)$`),
		"white-space":      regexp.MustCompile(`^(?:normal|pre|pre-wrap|pre-line)$`),
		"padding":          readerSpace,
		"margin":           readerSpace,
		"border-radius":    readerSpace,
		"border-collapse":  regexp.MustCompile(`^(?:collapse|separate)$`),
		"border":           regexp.MustCompile(`^(?:0|[1-4]px (?:solid|dashed|dotted) #(?:[a-f0-9]{3}|[a-f0-9]{6}))$`),
	}
)
