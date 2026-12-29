package notify

import (
	"context"
	"fmt"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

// Use Apple's real notification request objects but replace the center. These
// tests must never prompt for permission or deliver a notification.
func TestNativeNotification(t *testing.T) {
	if err := loadFramework(); err != nil {
		t.Fatal(err)
	}
	granted := false
	var cancelOnPrompt context.CancelFunc
	var requests int
	var fields [5]string
	class, err := objc.RegisterClass(fmt.Sprintf("OmniMailFakeCenter%p", t), objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("requestAuthorizationWithOptions:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, options uintptr, callback objc.Block) {
			if options != authorizeSoundAlert {
				t.Errorf("authorization options %d", options)
			}
			if cancelOnPrompt != nil {
				cancelOnPrompt()
			}
			callback.Invoke(granted, objc.ID(0))
		}},
		{Cmd: sel("addNotificationRequest:withCompletionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, req objc.ID, callback objc.Block) {
			requests++
			content := req.Send(sel("content"))
			value := func(id objc.ID, name string) string {
				return objc.Send[string](id.Send(sel(name)), sel("UTF8String"))
			}
			fields = [5]string{value(req, "identifier"), value(content, "title"), value(content, "subtitle"), value(content, "body"), value(content, "threadIdentifier")}
			callback.Invoke(objc.ID(0))
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	center := objc.ID(class).Send(sel("new"))
	defer center.Send(sel("release"))
	send := func(ctx context.Context) error {
		return request(ctx, center, "inbox-2", "两封新邮件", "lin@example.com", "Alice\n\"Meet\"\x00Friday")
	}
	if err := send(t.Context()); err != ErrDenied || requests != 0 {
		t.Fatalf("permission denial: %v, %d requests", err, requests)
	}
	granted = true
	if err := send(t.Context()); err != nil || requests != 1 {
		t.Fatalf("submission: %v, %d requests", err, requests)
	}
	want := [5]string{"inbox-2", "两封新邮件", "lin@example.com", "Alice\n\"Meet\" Friday", "lin@example.com"}
	if fields != want {
		t.Fatalf("unexpected request: %q", fields)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelOnPrompt = cancel
	if err := send(ctx); err != context.Canceled || requests != 1 {
		t.Fatalf("cancelled prompt: %v, %d requests", err, requests)
	}
}

func TestForegroundPresentation(t *testing.T) {
	if err := loadFramework(); err != nil {
		t.Fatal(err)
	}
	class, err := delegateClass()
	if err != nil {
		t.Fatal(err)
	}
	delegate := objc.ID(class).Send(sel("new"))
	defer delegate.Send(sel("release"))
	var options uintptr
	block := objc.NewBlock(func(_ objc.Block, value uintptr) { options = value })
	defer block.Release()
	delegate.Send(sel(onPresent), objc.ID(0), objc.ID(0), *(*unsafe.Pointer)(unsafe.Pointer(&block)))
	if options != presentSoundListBanner {
		t.Fatalf("unexpected presentation options %d", options)
	}
}

func TestNotificationResponse(t *testing.T) {
	// Simulate launch from an existing banner. No Show, permission prompt or
	// access to the real notification center should be needed.
	previousCenter := currentCenter
	previousOpen, _ := openRequest.Load().(func(string))
	t.Cleanup(func() {
		currentCenter = previousCenter
		openRequest.Store(previousOpen)
	})
	var delegate objc.ID
	currentCenter = func() (objc.ID, error) {
		class, err := delegateClass()
		if err != nil {
			return 0, err
		}
		delegate = objc.ID(class).Send(sel("new"))
		return 0, nil
	}
	var opened []string
	if err := Listen(func(id string) { opened = append(opened, id) }); err != nil {
		t.Fatal(err)
	}
	defer delegate.Send(sel("release"))
	open, err := actionIdentifier("UNNotificationDefaultActionIdentifier")
	if err != nil || open == 0 {
		t.Fatalf("default action: %v", err)
	}
	dismiss, err := actionIdentifier("UNNotificationDismissActionIdentifier")
	if err != nil || dismiss == 0 {
		t.Fatalf("dismiss action: %v", err)
	}
	var action, request objc.ID
	responseClass, err := objc.RegisterClass(fmt.Sprintf("OmniMailFakeResponse%p", t), objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("actionIdentifier"), Fn: func(objc.ID, objc.SEL) objc.ID { return action }},
		{Cmd: sel("notification"), Fn: func(self objc.ID, _ objc.SEL) objc.ID { return self }},
		{Cmd: sel("request"), Fn: func(objc.ID, objc.SEL) objc.ID { return request }},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := objc.ID(responseClass).Send(sel("new"))
	defer response.Send(sel("release"))
	completions := 0
	block := objc.NewBlock(func(_ objc.Block) { completions++ })
	defer block.Release()
	deliver := func() {
		before := completions
		delegate.Send(sel(onResponse), objc.ID(0), response, *(*unsafe.Pointer)(unsafe.Pointer(&block)))
		if completions != before+1 {
			t.Errorf("expected one completion per response, got %d", completions-before)
		}
	}
	withPool(func() {
		action = open
		deliver() // Missing notification request.
		content := objc.ID(objc.GetClass("UNMutableNotificationContent")).Send(sel("new"))
		defer content.Send(sel("release"))
		request = objc.ID(objc.GetClass("UNNotificationRequest")).Send(sel("requestWithIdentifier:content:trigger:"), ns("mail:account:inbox:23"), content, objc.ID(0))
		action = dismiss
		deliver()
		action = ns("custom")
		deliver()
		action = open
		deliver()
		openRequest.Store((func(string))(nil))
		deliver()
	})
	if len(opened) != 1 || opened[0] != "mail:account:inbox:23" {
		t.Fatalf("unexpected opened notifications: %q", opened)
	}
}
