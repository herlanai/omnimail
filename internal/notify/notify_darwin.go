package notify

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	authorizeSoundAlert    = 1<<1 | 1<<2
	presentSoundListBanner = 1<<1 | 1<<3 | 1<<4
)

var sel = objc.RegisterName

func ns(s string) objc.ID {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", " ")
	return objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), s)
}

// Notification workers run outside OmniGo's main AppKit autorelease pool.
func withPool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	fn()
}

var loadFramework = sync.OnceValue(func() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/UserNotifications.framework/UserNotifications", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	return err
})

const onPresent = "userNotificationCenter:willPresentNotification:withCompletionHandler:"

var delegateClass = sync.OnceValues(func() (objc.Class, error) {
	// A dynamically loaded framework need not publish the protocol object.
	// Its optional delegate methods are still discoverable by selector.
	var protocols []*objc.Protocol
	if p := objc.GetProtocol("UNUserNotificationCenterDelegate"); p != nil {
		protocols = append(protocols, p)
	}
	return objc.RegisterClass("OmniMailNotificationDelegate", objc.GetClass("NSObject"), protocols, nil, []objc.MethodDef{
		{Cmd: sel(onPresent), Fn: present},
	})
})

var currentCenter = sync.OnceValues(func() (objc.ID, error) {
	bundle := objc.ID(objc.GetClass("NSBundle")).Send(sel("mainBundle"))
	identifier := bundle.Send(sel("bundleIdentifier"))
	// currentNotificationCenter raises an exception for unbundled executables.
	if !objc.Send[bool](identifier, sel("isEqualToString:"), ns("com.herlanai.omnimail")) {
		return 0, ErrUnsupported
	}
	center := objc.ID(objc.GetClass("UNUserNotificationCenter")).Send(sel("currentNotificationCenter"))
	if center == 0 {
		return 0, ErrUnsupported
	}
	class, err := delegateClass()
	if err != nil {
		return 0, err
	}
	// The center keeps a weak reference. Keep the delegate's +new retain for
	// the process lifetime and let macOS handle the default open-app action.
	center.Send(sel("setDelegate:"), objc.ID(class).Send(sel("new")))
	return center.Send(sel("retain")), nil
})

func present(_ objc.ID, _ objc.SEL, _, _ objc.ID, handler unsafe.Pointer) {
	// System-supplied block, invoked synchronously using Apple's block ABI.
	// objc.Block.Invoke supports only blocks constructed in Go.
	header := (*struct {
		isa             uintptr
		flags, reserved uint32
		invoke          uintptr
	})(handler)
	var complete func(unsafe.Pointer, uintptr)
	purego.RegisterFunc(&complete, header.invoke)
	complete(handler, presentSoundListBanner)
}

func show(ctx context.Context, id, title, subtitle, body string) error {
	if err := loadFramework(); err != nil {
		return ErrUnsupported
	}
	var center objc.ID
	var err error
	withPool(func() { center, err = currentCenter() })
	if err != nil {
		return err
	}
	return request(ctx, center, id, title, subtitle, body)
}

func request(ctx context.Context, center objc.ID, id, title, subtitle, body string) error {
	// Keep callbacks non-blocking when a worker stops during authorization.
	done := make(chan error, 1)
	withPool(func() {
		authorized := objc.NewBlock(func(_ objc.Block, granted bool, problem objc.ID) {
			if !granted && problem == 0 {
				done <- ErrDenied
			} else {
				done <- notificationError(problem)
			}
		})
		defer authorized.Release()
		center.Send(sel("requestAuthorizationWithOptions:completionHandler:"), uintptr(authorizeSoundAlert), authorized)
	})
	select {
	case err := <-done:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	// Do not submit stale mail if the account disappeared during the prompt.
	if err := ctx.Err(); err != nil {
		return err
	}
	withPool(func() {
		content := objc.ID(objc.GetClass("UNMutableNotificationContent")).Send(sel("new"))
		defer content.Send(sel("release"))
		content.Send(sel("setTitle:"), ns(title))
		content.Send(sel("setSubtitle:"), ns(subtitle))
		content.Send(sel("setBody:"), ns(body))
		content.Send(sel("setThreadIdentifier:"), ns(subtitle))
		content.Send(sel("setSound:"), objc.ID(objc.GetClass("UNNotificationSound")).Send(sel("defaultSound")))
		req := objc.ID(objc.GetClass("UNNotificationRequest")).Send(sel("requestWithIdentifier:content:trigger:"), ns(id), content, objc.ID(0))
		added := objc.NewBlock(func(_ objc.Block, problem objc.ID) { done <- notificationError(problem) })
		defer added.Release()
		center.Send(sel("addNotificationRequest:withCompletionHandler:"), req, added)
	})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func notificationError(problem objc.ID) error {
	if problem == 0 {
		return nil
	}
	// Do not expose the notification's contents in logs.
	return fmt.Errorf("macOS notification error %d", objc.Send[int64](problem, sel("code")))
}

func ChineseLocale() (zh bool) {
	withPool(func() {
		languages := objc.ID(objc.GetClass("NSLocale")).Send(sel("preferredLanguages"))
		zh = objc.Send[bool](languages.Send(sel("firstObject")), sel("hasPrefix:"), ns("zh"))
	})
	return
}
