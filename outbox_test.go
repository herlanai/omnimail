package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/herlanai/omnimail/internal/service"
)

func TestSendAndReceiptRPC(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := register(t.Context(), &service.Service{})
		defer b.events.Close()
		release := make(chan struct{})
		calls := 0
		b.outbox.send = func(ctx context.Context, in service.WriteInput) service.Receipt {
			calls++
			if !in.Confirm || in.Upload != "private-upload" {
				t.Error("wrong submission")
			}
			select {
			case <-ctx.Done():
				t.Error("closing the HTTP request canceled the submission")
			case <-release:
			}
			return service.Receipt{ID: "sent-id", Warning: "copy unavailable"}
		}
		call := func(method, input string) sendResult {
			t.Helper()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			raw, err := b.web.Call(ctx, method, []byte(input), nil)
			var got sendResult
			if err != nil || json.Unmarshal(raw, &got) != nil || strings.Contains(string(raw), "private-upload") {
				t.Fatalf("%s: %s, %v", method, raw, err)
			}
			return got
		}
		if r := call("mail.send", `{"upload":"private-upload"}`); r.Job != "" || r.Error == "" {
			t.Fatal("accepted an unconfirmed submission")
		}
		start := time.Now()
		pending := call("mail.send", `{"upload":"private-upload","confirm":true}`)
		if pending.Job == "" || pending != (sendResult{Job: pending.Job}) || !time.Now().Equal(start) {
			t.Fatalf("submission did not immediately return a job: %+v", pending)
		}
		query := `{"job":"` + pending.Job + `"}`
		if r := call("mail.receipt", query); r != pending || time.Since(start) != receiptWait {
			t.Fatalf("long poll should return the same pending job after %v: %+v", receiptWait, r)
		}
		close(release)
		for range 2 {
			r := call("mail.receipt", query)
			if r != (sendResult{ID: "sent-id", Warning: "copy unavailable"}) {
				t.Fatalf("missing receipt: %+v", r)
			}
		}
		time.Sleep(receiptTTL + time.Second)
		synctest.Wait()
		if r := call("mail.receipt", query); r != (sendResult{Error: sendUncertain}) || len(b.outbox.jobs) != 0 || calls != 1 {
			t.Fatalf("lost expiry or repeated submission: %+v, calls %d", r, calls)
		}
	})
}

func TestOutboxBoundedAndCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app, stop := context.WithCancel(t.Context())
		defer stop()
		o := newOutbox(app, func(ctx context.Context, _ service.WriteInput) service.Receipt {
			<-ctx.Done()
			return service.Receipt{Error: "interrupted"}
		})
		in := service.WriteInput{Confirm: true}
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if r := o.start(canceled, in); r.Job != "" || r.Error == "" {
			t.Fatal("accepted a canceled request")
		}
		seen := make(map[string]bool)
		for range maxSending {
			r := o.start(t.Context(), in)
			if r.Job == "" || seen[r.Job] {
				t.Fatal("missing or reused job ID")
			}
			seen[r.Job] = true
			if o.receipt(canceled, receiptQuery{Job: r.Job}) != r {
				t.Fatal("canceled poll lost a job")
			}
		}
		if r := o.start(t.Context(), in); r.Job != "" || r.Error == "" {
			t.Fatal("accepted more than the active limit")
		}
		stop()
		o.wait()
		if o.active != 0 || o.start(t.Context(), in).Job != "" {
			t.Fatal("accepted a send during shutdown or failed to release a slot")
		}
		for key := range seen {
			if got := o.receipt(t.Context(), receiptQuery{Job: key}); got.Error != sendUncertain {
				t.Fatalf("canceled submission: %+v", got)
			}
		}
	})
}

func TestOutboxReceipts(t *testing.T) {
	for _, tc := range []struct {
		name string
		want sendResult
	}{
		{"timeout", sendResult{Error: sendUncertain}},
		{"panic", sendResult{Error: sendUncertain}},
		{"rejected", sendResult{Error: "rejected"}},
		{"late acknowledgement", sendResult{ID: "accepted", Warning: "copy failed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				o := newOutbox(t.Context(), func(ctx context.Context, _ service.WriteInput) service.Receipt {
					switch tc.name {
					case "panic":
						panic("private content")
					case "rejected":
						return service.Receipt{Error: "rejected"}
					case "late acknowledgement":
						<-ctx.Done()
						return service.Receipt{ID: "accepted", Warning: "copy failed"}
					default:
						<-ctx.Done()
						return service.Receipt{Error: "deadline"}
					}
				})
				r := o.start(t.Context(), service.WriteInput{Confirm: true})
				if tc.name == "timeout" || tc.name == "late acknowledgement" {
					time.Sleep(sendTimeout)
				}
				synctest.Wait()
				if r.Job == "" || o.receipt(t.Context(), receiptQuery{Job: r.Job}) != tc.want {
					t.Fatalf("wrong result for %s", tc.name)
				}
			})
		})
	}
}
