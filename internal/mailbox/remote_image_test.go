package mailbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRemoteImageURL(t *testing.T) {
	for _, raw := range []string{
		"https://cdn.example.org/path?a=1&b=2", "http://example.org:80/file",
		"https://例子.测试:443/photo", "https://[2606:4700:4700::1111]/", "https://8.8.8.8/",
	} {
		if !IsRemoteImageURL(raw) {
			t.Errorf("rejected %s", raw)
		}
	}
	for _, raw := range []string{
		"//example.org/", "file:///photo", "data:image/jpeg;base64,x", "https://user:pass@example.org/",
		"http://example.org:443/", "https://example.org:80/", "https://example.org:8080/",
		"http://localhost/", "https://sub.LOCALHOST./", "http://printer.local/", "https://router.home.arpa/",
		"http://intranet/", "http://127.1/", "http://2130706433/", "http://0177.0.0.1/",
		"http://127.0.0.1./", "http://127。0。0。1/", "http://[fe80::1%25en0]/",
		"https://cdn.example.org/\\path", "https://example.org/" + strings.Repeat("a", 8192),
	} {
		if IsRemoteImageURL(raw) {
			t.Errorf("accepted %.120s", raw)
		}
	}
}

func TestRemoteImageRejectsPrivateDestinationsAfterResolution(t *testing.T) {
	for _, host := range []string{
		"0.0.0.0", "10.0.0.1", "100.64.0.2", "127.0.0.1", "169.254.169.254", "172.31.2.3",
		"192.0.2.1", "192.168.1.2", "198.18.1.1", "198.51.100.1", "203.0.113.3", "224.0.0.1",
		"240.0.0.1", "[::1]", "[::ffff:127.0.0.1]", "[fc00::1]", "[fe80::1]", "[64:ff9b::a00:1]",
		"[2001:db8::1]", "[2002:7f00:1::1]", "[3fff::1]",
	} {
		if IsRemoteImageURL("https://"+host+"/") || checkImagePeer(t.Context(), "tcp", host+":443", nil) == nil {
			t.Errorf("accepted non-public address %s", host)
		}
	}
	if imageTransport.Proxy != nil || imageTransport.DialContext == nil {
		t.Fatal("image client must use the guarded dialer directly")
	}
}

type imageRoundTrip func(*http.Request) (*http.Response, error)

func (f imageRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func testImageResponse(status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status, Header: make(http.Header),
		Body: io.NopCloser(bytes.NewReader(body)), ContentLength: -1,
	}
}

func TestRemoteImageRedirectPrivacy(t *testing.T) {
	png, _ := base64.StdEncoding.DecodeString(strings.Split(pixelPNG, ",")[1])
	for _, dest := range []string{
		"https://cdn.example.org/photo", "http://user:pass@cdn.example.org/photo",
		"//127.0.0.1/photo", "https://cdn.example.org:9000/photo", "/loop",
	} {
		calls := 0
		transport := imageRoundTrip(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.Method != "GET" || req.Header.Get("Referer") != "" || req.Header.Get("Authorization") != "" ||
				req.Header.Get("Cookie") != "" || req.Header.Get("Proxy-Authorization") != "" {
				t.Fatal("request exposed client data")
			}
			if deadline, ok := req.Context().Deadline(); !ok || time.Until(deadline) > 15*time.Second {
				t.Fatal("missing deadline")
			}
			if req.URL.Path == "/photo" {
				return testImageResponse(200, png), nil
			}
			resp := testImageResponse(302, nil)
			resp.Header.Set("Location", dest)
			resp.Header.Set("Set-Cookie", "client=tracked; Domain=example.org")
			return resp, nil
		})
		got, err := fetchRemoteImage(t.Context(), "https://example.org/banner?token=private", transport)
		switch dest {
		case "https://cdn.example.org/photo":
			if calls != 2 || err != nil || got != pixelPNG {
				t.Fatalf("safe redirect failed: %v", err)
			}
		case "/loop":
			if calls != 4 || got != "" || err != errRemoteImage {
				t.Fatal("redirect limit was not enforced")
			}
		default:
			if calls != 1 || got != "" || err != errRemoteImage {
				t.Fatalf("followed blocked destination %s", dest)
			}
		}
	}
}

func TestRemoteImageBoundsAndErrors(t *testing.T) {
	png, _ := base64.StdEncoding.DecodeString(strings.Split(pixelPNG, ",")[1])
	// Valid IHDR for 4000 x 4000, above the reader's pixel budget.
	huge := bytes.Clone(png)
	binary.BigEndian.PutUint32(huge[16:20], 4000)
	binary.BigEndian.PutUint32(huge[20:24], 4000)
	binary.BigEndian.PutUint32(huge[29:33], crc32.ChecksumIEEE(huge[12:29]))
	oversize := testImageResponse(200, png)
	oversize.ContentLength = inlineBytes + 1
	for _, response := range []*http.Response{
		nil, testImageResponse(404, png), oversize, testImageResponse(200, huge),
		testImageResponse(200, append(bytes.Clone(png), make([]byte, inlineBytes)...)),
		testImageResponse(200, []byte("<svg></svg>")), testImageResponse(200, []byte("GIF89a")),
	} {
		transport := imageRoundTrip(func(req *http.Request) (*http.Response, error) {
			if response == nil {
				return nil, errors.New("private network detail")
			}
			response.Header.Set("Content-Type", "image/png")
			return response, nil
		})
		got, err := fetchRemoteImage(t.Context(), "https://example.org/banner?token=private", transport)
		if got != "" || err != errRemoteImage {
			t.Fatal("unsafe response accepted or upstream details exposed")
		}
	}
}

func TestRemoteImageCancellationWhileQueued(t *testing.T) {
	for range cap(imageSlots) {
		imageSlots <- struct{}{}
		defer func() { <-imageSlots }()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	called := false
	_, err := fetchRemoteImage(ctx, "https://example.org/", imageRoundTrip(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, errors.New("unexpected request")
	}))
	if called || err != errRemoteImage || ctx.Err() != context.DeadlineExceeded {
		t.Fatal("saturated image queue must respect the caller's deadline")
	}
}
