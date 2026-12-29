package mailbox

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Map legacy email presentation hints to the same grammar as inline CSS.
// Presentational hints come first. Style rules and then inline declarations
// can override them independently of the order of HTML attributes.
func writeRichAttributes(out *strings.Builder, n *html.Node, rules, cellPadding string) {
	var style strings.Builder
	if cellPadding != "" && (n.Data == "th" || n.Data == "td") {
		addReaderStyle(&style, "padding", cellPadding)
	}
	var inline string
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
			inline = attr.Val
		case "align":
			if n.Data == "table" && strings.EqualFold(attr.Val, "center") {
				addReaderStyle(&style, "margin-left", "auto")
				addReaderStyle(&style, "margin-right", "auto")
			} else {
				addReaderStyle(&style, "text-align", attr.Val)
			}
		case "valign":
			addReaderStyle(&style, "vertical-align", attr.Val)
		case "bgcolor":
			addReaderStyle(&style, "background-color", attr.Val)
		case "color":
			addReaderStyle(&style, "color", attr.Val)
		case "text":
			if n.Data == "body" {
				addReaderStyle(&style, "color", attr.Val)
			}
		case "face":
			if n.Data == "font" {
				addReaderStyle(&style, "font-family", attr.Val)
			}
		case "width", "height":
			value := readerPixels(attr.Val)
			// The existing numeric img width attribute is already preserved.
			if value != attr.Val && n.Data == "img" && attr.Key == "width" {
				continue
			}
			addReaderStyle(&style, attr.Key, value)
		case "border":
			if n.Data == "table" && attr.Val == "0" {
				addReaderStyle(&style, "border", "0")
			}
		case "cellspacing":
			if n.Data == "table" {
				addReaderStyle(&style, "border-spacing", readerPixels(attr.Val))
			}
		case "dir":
			if attr.Val == "rtl" || attr.Val == "ltr" || attr.Val == "auto" {
				out.WriteString(` dir="` + attr.Val + `"`)
			}
		case "span":
			if span, err := strconv.Atoi(attr.Val); err == nil && span > 1 && span <= 64 && (n.Data == "col" || n.Data == "colgroup") {
				out.WriteString(` span="` + strconv.Itoa(span) + `"`)
			}
		case "colspan", "rowspan":
			span, err := strconv.Atoi(attr.Val)
			if err == nil && span > 0 && span <= 64 && (n.Data == "th" || n.Data == "td") {
				out.WriteString(" " + attr.Key + `="` + strconv.Itoa(span) + `"`)
			}
		}
	}
	if style.Len()+len(rules)+len(inline) <= 2048 {
		style.WriteString(rules)
	}
	addReaderDeclarations(&style, inline)
	if style.Len() != 0 {
		out.WriteString(` style="` + html.EscapeString(style.String()) + `"`)
	}
}

func readerPixels(value string) string {
	if pixels, err := strconv.Atoi(value); err == nil && pixels >= 0 && pixels <= 2000 {
		return strconv.Itoa(pixels) + "px"
	}
	return value
}

func addReaderDeclarations(style *strings.Builder, source string) {
	for pair := range strings.SplitSeq(source, ";") {
		if key, value, ok := strings.Cut(pair, ":"); ok {
			addReaderStyle(style, key, value)
		}
	}
}

func addReaderStyle(style *strings.Builder, key, value string) {
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "background" {
		key = "background-color"
	}
	allowed := readerStyles[key]
	if allowed == nil || len(value) > 256 {
		return
	}
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimSpace(strings.TrimSuffix(value, "!important"))
	if key == "font-family" {
		var fonts []string
		for name := range strings.SplitSeq(value, ",") {
			name = strings.Trim(strings.TrimSpace(name), `"'`)
			if allowed.MatchString(name) {
				fonts = append(fonts, name)
			}
		}
		value = strings.Join(fonts, ",")
		if value == "" {
			return
		}
	} else if !allowed.MatchString(value) {
		return
	}
	if style.Len()+len(key)+len(value)+2 <= 2048 {
		style.WriteString(key + ":" + value + ";")
	}
}

// Full-value patterns exclude URLs, CSS escapes, comments, custom properties,
// hidden/positioned content and external font loading.
const readerColorValue = `(?:#[a-f0-9]{3,4}|#[a-f0-9]{6}|#[a-f0-9]{8}|rgba?\([0-9., %/]{5,40}\)|black|white|gray|grey|red|green|blue|navy|teal|orange|purple|transparent)`
const readerGap = `(?:0|[0-9]{1,2}(?:\.[0-9]{1,2})?px)`
const readerRadius = `(?:0|[0-9]{1,4}px|(?:[0-9]{1,2}|100)%)`

var (
	readerColor   = regexp.MustCompile("^" + readerColorValue + "$")
	readerSpace   = regexp.MustCompile("^" + readerGap + "(?: " + readerGap + "){0,3}$")
	readerSize    = regexp.MustCompile(`^(?:auto|0|(?:[0-9]{1,3}|1[0-9]{3}|2000)px|(?:[0-9]{1,2}(?:\.[0-9]{1,3})?|100)%)$`)
	readerBorder  = regexp.MustCompile(`^(?:none|0(?:px)?|[1-8]px (?:solid|dashed|dotted) ` + readerColorValue + `)$`)
	readerMargins = regexp.MustCompile(`^(?:auto|` + readerGap + `)(?: (?:auto|` + readerGap + `)){0,3}$`)
	readerStyles  = map[string]*regexp.Regexp{
		"color":            readerColor,
		"display":          regexp.MustCompile(`^(?:inline-block|inline|block)$`),
		"background-color": readerColor,
		"font-size":        regexp.MustCompile(`^(?:(?:[89]|[1-5][0-9]|6[0-4])(?:\.[0-9]{1,2})?px|(?:[89]|1[0-9]|2[0-9])pt)$`),
		"font-style":       regexp.MustCompile(`^(?:normal|italic|oblique)$`),
		"font-weight":      regexp.MustCompile(`^(?:[1-9][0-9]{2}|normal|bold|bolder|lighter)$`),
		"font-family":      regexp.MustCompile(`^(?:arial|helvetica|helvetica neue|verdana|georgia|tahoma|times new roman|courier new|roboto|segoe ui|calibri|pingfang sc|microsoft yahei|sans-serif|serif|monospace|system-ui|-apple-system)$`),
		"line-height":      regexp.MustCompile(`^(?:normal|[12](?:\.[0-9]{1,2})?(?:em)?|[1-6][0-9](?:\.[0-9]{1,2})?px|[12][0-9]{2}%)$`),
		"letter-spacing":   regexp.MustCompile(`^(?:normal|0|-?[0-3](?:\.[0-9]{1,2})?px)$`),
		"text-decoration":  regexp.MustCompile(`^(?:none|underline|line-through)$`),
		"text-align":       regexp.MustCompile(`^(?:left|center|right|justify|start|end)$`),
		"vertical-align":   regexp.MustCompile(`^(?:top|middle|bottom|baseline|sub|super)$`),
		"white-space":      regexp.MustCompile(`^(?:normal|pre|pre-wrap|pre-line)$`),
		"width":            readerSize, "height": readerSize, "max-width": readerSize,
		"min-width": readerSize, "max-height": readerSize, "min-height": readerSize,
		"padding": readerSpace, "padding-left": readerSpace, "padding-top": readerSpace,
		"padding-bottom": readerSpace, "padding-right": readerSpace,
		"margin": readerMargins, "margin-left": readerMargins, "margin-right": readerMargins,
		"margin-top": readerMargins, "margin-bottom": readerMargins,
		"border": readerBorder, "border-top": readerBorder, "border-bottom": readerBorder,
		"border-left": readerBorder, "border-right": readerBorder,
		"border-radius":   regexp.MustCompile("^" + readerRadius + "(?: " + readerRadius + "){0,3}$"),
		"border-collapse": regexp.MustCompile(`^(?:collapse|separate)$`),
		"border-spacing":  regexp.MustCompile("^" + readerGap + "(?: " + readerGap + ")?$"),
		"table-layout":    regexp.MustCompile(`^(?:auto|fixed)$`),
	}
)

// Many HTML newsletters place the base palette and typography in a short
// stylesheet. Only flat, single-name selectors can contribute to a fragment.
// The browser never receives a stylesheet, a selector or a class name.
type readerRule struct {
	order  int
	css    string
	hidden bool
}

type readerRules map[string][]readerRule

var readerSelector = regexp.MustCompile(`^[.#]?[a-zA-Z_][a-zA-Z0-9_-]{0,63}$`)
var readerComments = regexp.MustCompile(`(?s)/\*.*?\*/`)

func readStyleRules(doc *html.Node) readerRules {
	const limit = 256
	var rules readerRules
	budget, order := 64<<10, 0
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.Namespace != "" || n.Data != "style" || n.FirstChild == nil {
			continue
		}
		if slices.ContainsFunc(n.Attr, func(a html.Attribute) bool {
			return a.Key == "media" && a.Val != "all" && a.Val != "screen"
		}) {
			continue
		}
		raw := n.FirstChild.Data
		budget -= len(raw)
		if budget < 0 {
			break
		}
		css := readerComments.ReplaceAllString(raw, "")
		// Skip nested blocks, in particular mobile-only @media rules.
		start, open, depth, nested := 0, 0, 0, false
		for i, c := range css {
			switch c {
			case '{':
				if depth == 0 {
					open = i
				} else {
					nested = true
				}
				depth++
			case '}':
				if depth == 0 {
					return rules
				}
				depth--
				if depth != 0 {
					continue
				}
				names, body := css[start:open], css[open+1:i]
				start = i + 1
				if nested || len(body) > 2048 {
					nested = false
					continue
				}
				var style strings.Builder
				addReaderDeclarations(&style, body)
				hidden := hiddenReaderNode(&html.Node{Attr: []html.Attribute{{Key: "style", Val: body}}})
				if style.Len() == 0 && !hidden {
					continue
				}
				for name := range strings.SplitSeq(names, ",") {
					name = strings.TrimSpace(name)
					if !readerSelector.MatchString(name) {
						continue
					}
					priority := order
					switch name[0] {
					case '.':
						priority += limit
					case '#':
						priority += 2 * limit
					default:
						name = strings.ToLower(name)
					}
					if rules == nil {
						rules = make(readerRules)
					}
					rules[name] = append(rules[name], readerRule{priority, style.String(), hidden})
					order++
					if order >= limit {
						return rules
					}
				}
			}
		}
	}
	return rules
}

func (rules readerRules) match(n *html.Node) readerRule {
	if len(rules) == 0 {
		return readerRule{}
	}
	matches := slices.Clone(rules[n.Data])
	for _, a := range n.Attr {
		if len(matches) >= 32 {
			break
		}
		if a.Namespace != "" || len(a.Val) > 512 {
			continue
		}
		switch a.Key {
		case "id":
			matches = append(matches, rules["#"+a.Val]...)
		case "class":
			for name := range strings.FieldsSeq(a.Val) {
				if len(matches) >= 32 {
					break
				}
				matches = append(matches, rules["."+name]...)
			}
		}
	}
	if len(matches) == 0 {
		return readerRule{}
	}
	if len(matches) == 1 {
		return matches[0]
	}
	slices.SortFunc(matches, func(a, b readerRule) int { return cmp.Compare(a.order, b.order) })
	var style strings.Builder
	for _, m := range slices.Compact(matches) {
		if m.hidden {
			return m
		}
		if style.Len()+len(m.css) <= 2048 {
			style.WriteString(m.css)
		}
	}
	return readerRule{css: style.String()}
}
