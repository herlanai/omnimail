package main

import (
	"context"
	"crypto/rand"
	"html/template"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type readerImageFetcher func(context.Context, string) (string, error)

// A standalone reader owns one sanitized message. Keep the destinations and
// downloaded bytes in this process only, and put opaque actions in the form.
type readerImages struct {
	Nonce            string
	LoadKey, HideKey string
	Failed, Total    int
	source           template.HTML
	urls             []string
	uses             map[string]int
	cache            map[string]string
}

// The markup already has its links bound. Only replace inert image markers,
// keeping the original alt text when an image is hidden or unavailable.
func (p *readerImages) body() template.HTML {
	if !strings.Contains(string(p.source), "data-reader-image=") {
		return p.source
	}
	nodes, err := html.ParseFragment(strings.NewReader(string(p.source)), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return ""
	}
	doc := &html.Node{Type: html.DocumentNode}
	for _, n := range nodes {
		doc.AppendChild(n)
	}
	initial := p.uses == nil
	if initial {
		p.uses = make(map[string]int)
		p.cache = make(map[string]string)
	}
	for n := range doc.Descendants() {
		if n.DataAtom != atom.Img {
			continue
		}
		var raw, alt string
		var marker int
		var anchor []html.Attribute
		for i, a := range n.Attr {
			switch a.Key {
			case "data-reader-image":
				marker, raw = i, a.Val
			case "alt":
				alt = a.Val
			case "id":
				anchor = append(anchor, a)
			}
		}
		if raw == "" {
			continue
		}
		if initial {
			if p.uses[raw] == 0 {
				p.urls = append(p.urls, raw)
			}
			p.uses[raw]++
			p.Total++
		}
		if uri := p.cache[raw]; p.HideKey != "" && uri != "" {
			n.Attr[marker] = html.Attribute{Key: "src", Val: uri}
		} else {
			n.Data, n.DataAtom, n.Attr = "span", atom.Span, anchor
			n.AppendChild(&html.Node{Type: html.TextNode, Data: alt})
		}
	}
	if initial && len(p.urls) > 0 {
		p.LoadKey = rand.Text()
	}
	return renderReaderBody(doc)
}

// SafeHTML bounds the markup to 32 remote images. Charge every occurrence
// against the rendered data URI budget, even when URLs share one download.
func (p *readerImages) action(ctx context.Context, key string, fetch readerImageFetcher) bool {
	if key == "" {
		return false
	}
	if key == p.HideKey {
		p.Nonce = ""
		p.LoadKey, p.HideKey, p.Failed = rand.Text(), "", 0
		return true
	}
	if key != p.LoadKey {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	remaining := 12 << 20
	pending := make(chan string, len(p.urls))
	for _, raw := range p.urls {
		if data := p.cache[raw]; data != "" {
			remaining -= len(data) * p.uses[raw]
		} else {
			pending <- raw
		}
	}
	close(pending)
	var group sync.WaitGroup
	var mu sync.Mutex
	for range min(4, len(pending)) {
		group.Go(func() {
			for raw := range pending {
				if ctx.Err() != nil {
					return
				}
				data, err := fetch(ctx, raw)
				if err != nil || data == "" {
					continue
				}
				mu.Lock()
				if cost := len(data) * p.uses[raw]; cost <= remaining {
					p.cache[raw] = data
					remaining -= cost
				}
				mu.Unlock()
			}
		})
	}
	group.Wait()
	// The initial hide button may have been pressed while a slow host was
	// responding. Don't rotate its key until the user completes that action.
	if p.Nonce == "" {
		p.HideKey = rand.Text()
	}
	p.Nonce, p.LoadKey = "", ""
	p.Failed = p.Total
	for raw := range p.cache {
		p.Failed -= p.uses[raw]
	}
	if p.Failed > 0 {
		p.LoadKey = rand.Text()
	}
	return true
}
