package compose

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode"
)

func englishDraft(t *testing.T, req Request, ready bool) Draft {
	t.Helper()
	res, err := Compose(t.Context(), req, Config{})
	if err != nil || res.Draft == nil || res.Ready != ready || !res.English || res.Reply == "" || strings.ContainsFunc(res.Reply, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		t.Fatalf("%q: result %+v, draft %+v, error %v, want ready=%t", req.Text, res, res.Draft, err, ready)
	}
	return *res.Draft
}

func TestEnglishShortcuts(t *testing.T) {
	for _, test := range []struct{ input, to, subject, body string }{
		{"Write to siyuan@example.com to invite them to a meeting next Friday afternoon about the new design.", siyuan, "Meeting invitation", "invite you to a meeting next Friday afternoon about the new design."},
		{"Email xia@example.com to ask about project progress and next steps.", xia, "Project progress and next steps", "Could you share an update on project progress and next steps?"},
		{"Write to zhou@example.com to discuss a possible partnership.", "zhou@example.com", "A possible partnership", "I'd like to discuss a possible partnership."},
		{"Thank ran@example.com for the helpful feedback.", "ran@example.com", "Thank you for the helpful feedback", "Thank you for the helpful feedback."},
	} {
		t.Run(test.subject, func(t *testing.T) {
			d := englishDraft(t, request(test.input), true)
			if d.To != test.to || d.Subject != test.subject || !strings.Contains(d.Body, test.body) || !StartsLetter(test.input) {
				t.Fatalf("wrong draft or not a new conversation: %+v", d)
			}
		})
	}
}

func TestEnglishRouting(t *testing.T) {
	for _, text := range []string{
		"From: studio@example.com\nTo: xia@example.com\nSubject: Project update\nBody: Please contact tom@example.org.",
		"Please write an email to xia@example.com from studio@example.com with the subject Project update, saying Please contact tom@example.org.",
		"Use my work account to write to xia@example.com, subject: Project update, body: Please contact tom@example.org.",
		"Use my work email to write to xia@example.com, subject: Project update, body: Please contact tom@example.org.",
		"Email Alex from my work mailbox with subject \"Project update\" saying Please contact tom@example.org.",
	} {
		req := request(text)
		req.AddressBook = func(sender string) []Address {
			if sender != work {
				t.Fatalf("wrong contact book %q for %q", sender, text)
			}
			return []Address{{Name: "Alex", Email: xia}}
		}
		d := englishDraft(t, req, true)
		if d.From != work || d.To != xia || d.Subject != "Project update" || d.Body != "Please contact tom@example.org." {
			t.Fatalf("%q => %+v", text, d)
		}
	}
}

func TestEnglishClarification(t *testing.T) {
	req := request("Write to xia@example.com from missing@example.com about tomorrow's meeting")
	d := englishDraft(t, req, false)
	if d.From == personal || d.To != xia {
		t.Fatal(d)
	}
	req.Current, req.Text = &d, "studio@example.com"
	d = englishDraft(t, req, true)
	if d.From != work || d.To != xia || !strings.Contains(d.Body, "tomorrow's meeting") {
		t.Fatal(d)
	}
	req = request("Write to xia@example.com")
	d = englishDraft(t, req, false)
	if d.To != xia || d.Body != "" {
		t.Fatal(d)
	}
	req.Current, req.Text = &d, "Subject: Project timeline"
	d = englishDraft(t, req, true)
	if d.Subject != "Project timeline" || d.To != xia {
		t.Fatal(d)
	}
	req = request("Write an email")
	d = englishDraft(t, req, false)
	if d.Body != "" || d.Subject != "" {
		t.Fatalf("created a letter without content: %+v", d)
	}
	req.Current, req.Text = &d, "To: xia@example.com"
	d = englishDraft(t, req, false)
	req.Text = "Please ask about project progress"
	d = englishDraft(t, req, true)
	if d.To != xia || d.Subject != "Project progress" {
		t.Fatal(d)
	}
	d = englishDraft(t, request(`Write to xia@example.com with subject "Notes from studio@example.com"`), true)
	if d.From != personal || d.Subject != "Notes from studio@example.com" {
		t.Fatal(d)
	}
	for _, text := range []string{"Write to a@example.org and b@example.org about the plan", "Email Alex about the plan", "Email broken@ about tomorrow", "From: missing@example.org\nTo: user@example.com\nSubject: Meeting"} {
		req = request(text)
		req.Contacts = []Address{{"Alex", xia}, {"Alex", siyuan}}
		englishDraft(t, req, false)
	}
}

func TestEnglishEdits(t *testing.T) {
	req := request("Write to zhou@example.com to discuss a possible partnership.")
	d := englishDraft(t, req, true)
	req.Current = &d
	for _, step := range []struct{ instruction, subject, body string }{
		{"Make it more formal", "A possible partnership", "I would like"},
		{"Make it shorter", "A possible partnership", "I would like"},
		{"Add a sentence: Contact me at lee@example.org.", "A possible partnership", "Contact me at lee@example.org."},
		{"Change the subject to Partnership proposal", "Partnership proposal", "Contact me at lee@example.org."},
		{"Replace possible with potential", "Partnership proposal", "a potential partnership"},
		{"Change the body to I'll call tomorrow.", "Partnership proposal", "I'll call tomorrow."},
	} {
		req.Text = step.instruction
		d = englishDraft(t, req, true)
		if StartsLetter(req.Text) || d.Subject != step.subject || !strings.Contains(d.Body, step.body) || d.To != "zhou@example.com" || d.From != personal {
			t.Fatalf("%q: %+v", req.Text, d)
		}
	}
	req.Text = "Please send it now."
	if englishDraft(t, req, false) != d {
		t.Fatal("sending should not change the draft")
	}
}

func TestCrossLanguageTone(t *testing.T) {
	req := request("给林夏写封邮件，主题是项目进度")
	d := local(t, req, true)
	req.Current, req.Text = &d, "Make it more formal"
	d = englishDraft(t, req, true)
	if !strings.Contains(d.Body, "您好") || strings.Contains(d.Body, "Hello") {
		t.Fatal(d)
	}
	req = request("Write to xia@example.com about the project")
	d = englishDraft(t, req, true)
	req.Current, req.Text = &d, "语气更正式一些"
	d = local(t, req, true)
	if !strings.HasPrefix(d.Body, "Hello") || !strings.Contains(d.Body, "the project") {
		t.Fatal(d)
	}
}

func TestEnglishModel(t *testing.T) {
	cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), "in English") {
			t.Error("missing English model instruction")
		}
		content := `{"subject":"Invented","body":"Please confirm the project timeline.","to":"other@example.org"}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	})
	req := request("Write to xia@example.com from studio@example.com with subject Project timeline")
	r, err := Compose(t.Context(), req, cfg)
	if err != nil || !r.English || !r.Ready || r.Draft == nil || r.Draft.From != work || r.Draft.To != xia || r.Draft.Subject != "Project timeline" || !strings.Contains(r.Draft.Body, "Please confirm") {
		t.Fatalf("wrong model draft %+v, err %v", r.Draft, err)
	}
}
