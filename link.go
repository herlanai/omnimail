package main

import (
	"context"
	"time"

	"github.com/herlanai/omnigo/omniwindow/system"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/service"
)

type LinkInput struct {
	URL string `json:"url"`
}

func openMailLink(ctx context.Context, r LinkInput) service.Status {
	return openMailLinkWith(ctx, r.URL, system.OpenURL)
}

// Both windows validate again at the native boundary. Never pass an opener
// error back to the page: it can include a private URL or OS command output.
func openMailLinkWith(ctx context.Context, raw string, open func(context.Context, string) error) service.Status {
	if !mailbox.IsWebLink(raw) {
		return service.Status{Error: "此链接无效或不受支持"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if ctx.Err() != nil || open(ctx, raw) != nil {
		return service.Status{Error: "无法打开链接，请检查默认浏览器"}
	}
	return service.Status{}
}
