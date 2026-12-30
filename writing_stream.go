package main

import (
	"context"
	"time"
	"unicode/utf8"

	"github.com/herlanai/omnigo/omniweb"
	"github.com/herlanai/omnimail/internal/compose"
)

// Keep the unary RPC for callers that only need the final result. Provisional
// mail text belongs to this request alone, never a broadcast event topic.
func bindWriting[I, O any](b *bindings, name string, fn func(context.Context, I) O) {
	bind(b, name, fn)
	err := omniweb.BindStream(b.streams, name, "", func(ctx context.Context, r I, ch *omniweb.Channel[string]) (O, error) {
		// Limit time waiting for a stalled WebView to acknowledge its window.
		ctx, cancel := context.WithTimeout(ctx, 105*time.Second)
		defer cancel()
		preview := compose.WithStream(ctx, func(delta string) {
			// A non-streaming model can deliver the whole answer in one chunk.
			// Leave room for sixfold JSON escaping under the 256 KiB frame limit.
			for len(delta) > 0 {
				n := min(len(delta), 32<<10)
				for n > 0 && n < len(delta) && !utf8.RuneStart(delta[n]) {
					n--
				}
				if n == 0 || ch.SendContext(ctx, delta[:n]) != nil {
					cancel()
					return
				}
				delta = delta[n:]
			}
		})
		return fn(preview, r), nil
	})
	if err != nil {
		panic(err)
	}
}
