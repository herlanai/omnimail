package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/herlanai/omnigo/omniweb"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/service"
)

func TestMailEventOnlyPublishesAccountCountAndMessageID(t *testing.T) {
	b := register(t.Context(), &service.Service{})
	defer b.events.Close()
	h, err := omniweb.NewHTTP(b.web, omniweb.HTTPOptions{Host: "local.test", Origins: []string{"http://local.test"}, Events: b.events})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+omniweb.Prefix+"events", strings.NewReader(`{"v":1,"topics":["mail.updated"]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "local.test"
	req.Header.Set("Origin", "http://local.test")
	req.Header.Set("Content-Type", "application/json")
	response, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	stream := json.NewDecoder(response.Body)
	var frame struct {
		Kind, Topic string
		Data        map[string]any
	}
	if err := stream.Decode(&frame); err != nil || frame.Kind != "ready" {
		t.Fatal(frame, err)
	}
	update := service.MailUpdate{
		Email: "a@example.invalid", NewCount: 2, LatestID: "pop-42", NotificationID: "private",
		Latest: mailbox.Message{ID: "pop-42", From: "private", Subject: "private"},
		Prefs:  service.Prefs{Email: "other@example.invalid"},
	}
	if d, err := b.publish(update); err != nil || d.Delivered != 1 {
		t.Fatal(d, err)
	}
	if err := stream.Decode(&frame); err != nil || frame.Kind != "event" || frame.Topic != "mail.updated" || len(frame.Data) != 3 || frame.Data["email"] != update.Email || frame.Data["newCount"] != float64(2) || frame.Data["latestId"] != update.LatestID {
		t.Fatal("unexpected event fields", frame, err)
	}
	if _, err := b.publish(service.MailUpdate{Email: update.Email}); err != nil {
		t.Fatal(err)
	}
	frame.Data = nil
	if err := stream.Decode(&frame); err != nil || len(frame.Data) != 2 || frame.Data["newCount"] != float64(0) {
		t.Fatal("a read flag refresh must not reopen an alert", frame, err)
	}
}
