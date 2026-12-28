package compose

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type english bool

func (en english) choose(zh, english string) string {
	if en {
		return english
	}
	return zh
}

// Inspect the instruction, ignoring addresses and names in the salutation.
// An address-only clarification inherits the language of the draft so far.
func englishText(s string) bool {
	if i := strings.Index(s, "\n\n"); i > 0 && strings.Contains(s[:i], "，") {
		s = s[i:]
	}
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return false
		}
		if unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}

func englishTurn(text string, d Draft) english {
	s := strings.Trim(addressRE.ReplaceAllString(text, ""), trimMarks+"<>.")
	if s == "" {
		s = d.Body + " " + d.Subject
	}
	return english(englishText(s))
}

var (
	sendOnlyEN      = regexp.MustCompile(`(?i)^(?:(?:please|could you|can you) )*(?:send|send off)(?: it| this| (?:this |the )?(?:email|draft|message))?(?: now| please)?$`)
	startEN         = regexp.MustCompile(`(?i)^(?:please )?(?:(?:write|draft|compose|send) (?:to |(?:(?:a|an|another|new) )*(?:email|letter|message)\b)|(?:email|thank|invite|reply to)\s+)`)
	fromEN          = regexp.MustCompile(`(?i)\b(?:from|(?:change |set )?(?:the )?sender(?: to)?|use|using|via|switch to)(?:\s*:\s*|\s+)(?:my )?<?([^\s<>,;]+)>?(?: (?:email(?: (?:account|address))?|account|mailbox|address)\b)?`)
	subjectEN       = regexp.MustCompile(`(?i)\b(?:(?:with|set|change|update)\s+)?(?:the\s+)?subject\b(?: line)?(?:\s+(?:is|to|of))?\s*:?\s*(?:"([^"]+)"|“([^”]+)”|([^,;\r\n]+))`)
	bodyEN          = regexp.MustCompile(`(?i)\b(?:(?:change|set|replace|update) (?:the )?)?body(?:\s*(?:to|with|is)\b|\s*:)|\b(?:saying|that says)\b`)
	toEN            = regexp.MustCompile(`(?i)^(?:(?:please|can you|could you|help me|to)\s+)*(?:(?:write|compose|draft|send)(?:\s+(?:(?:a|an|another|new) )*(?:email|letter|message))?\s+(?:to\s+)?|(?:change |set )?(?:the )?recipient(?: to)?\s*:?\s*|(?:email|reply to|to|thank|invite|ask)\b\s*:?\s*)`)
	recipientTailEN = regexp.MustCompile(`(?i)\s+(?:to|about|regarding|for|asking|inviting|discussing|thanking|on)\s+|[,;\r\n]`)
	detailsEN       = regexp.MustCompile(`(?i)^(?:please )?(?:ask about|(?:ask|invite|thank) (?:her|him|them))\b`)
	emptyEN         = regexp.MustCompile(`(?i)^(?:please )?(?:(?:write|compose|draft)(?: (?:a|an|another|new))? )?(?:email|message|letter)(?: to)?$`)
	appendEN        = regexp.MustCompile(`(?i)^(?:please )?(?:add|append|include)(?: (?:a |one )?(?:sentence|line|note)(?: (?:saying|that says))?)?[: ,]+(.+)$`)
	replaceEN       = regexp.MustCompile(`(?i)^(?:please )?(?:replace|change) (.+?) (?:with|to) (.+)$`)
	toneEN          = regexp.MustCompile(`(?i)(more formal|professional|formal|polite|warmer|friendlier|friendly|casual|shorter|more concise|concise|brief|shorten)(?: it| the draft| the email)?$`)
)

func senderEN(accounts []Address, value string) string {
	if found := lookup(accounts, value); found != "" {
		return found
	}
	switch strings.ToLower(value) {
	case "work":
		value = "工作邮箱"
	case "personal":
		value = "个人邮箱"
	}
	if found := lookup(accounts, value); found != "" {
		return found
	}
	return value
}

func parseEnglish(req Request, d *Draft) edit {
	e := edit{name: contactName(req.Contacts, d.To)}
	s := req.Text
	// A reference address inside a sentence being appended or replaced
	// is never a request to switch accounts or recipients.
	if d.Body != "" && (appendEN.MatchString(s) || strings.HasPrefix(strings.ToLower(s), "replace ") && !bodyEN.MatchString(s)) {
		e.content = s
		return e
	}
	if m := bodyEN.FindStringIndex(s); m != nil {
		e.content = strings.Trim(strings.TrimSpace(s[m[1]:]), "“”\"")
		e.exact = e.content != ""
		s = s[:m[0]]
	}
	// Quoted subjects are literal, even when they include "from" and an
	// address. A trailing account instruction outside the quotes still works.
	if m := subjectEN.FindStringSubmatch(s); m != nil && m[3] == "" {
		e.subject = strings.TrimSpace(m[1] + m[2])
		s = strings.Replace(s, m[0], "", 1)
	}
	if matches := fromEN.FindAllStringSubmatch(s, 2); len(matches) > 0 {
		d.From = senderEN(req.Accounts, strings.TrimSuffix(matches[0][1], "."))
		if len(matches) > 1 && !strings.EqualFold(d.From, senderEN(req.Accounts, matches[1][1])) {
			d.From = ""
		}
		s = fromEN.ReplaceAllString(s, "")
	}
	if m := subjectEN.FindStringSubmatch(s); m != nil && e.subject == "" {
		e.subject = strings.TrimSpace(m[1] + m[2] + m[3])
		s = strings.Replace(s, m[0], "", 1)
	}
	if req.AddressBook != nil {
		if account := lookup(req.Accounts, d.From); account != "" {
			req.Contacts = req.AddressBook(account)
		}
	}
	s = strings.Trim(s, trimMarks+".")
	prefix := toEN.FindString(s)
	switch {
	case emptyEN.MatchString(s):
		s = ""
	case d.To != "" && detailsEN.MatchString(s):
		s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "please "), "Please "))
	case prefix == "" && lookup(req.Accounts, d.From) == "" && (validAddress(s) || lookup(req.Accounts, senderEN(req.Accounts, s)) != ""):
		d.From = senderEN(req.Accounts, s)
		s = ""
	case prefix != "" || strings.Contains(s, "@") || lookup(req.Contacts, s) != "":
		rest := strings.TrimSpace(strings.TrimPrefix(s, prefix))
		cut := len(rest)
		if m := recipientTailEN.FindStringIndex(rest); m != nil {
			cut = m[0]
		}
		candidate := strings.TrimSpace(rest[:cut])
		s = strings.Trim(rest[cut:], trimMarks)
		switch {
		case strings.Count(rest, "@") > 1 || strings.Contains(strings.ToLower(candidate), " and "):
			d.To = ""
			s = ""
		case validAddress(strings.Trim(candidate, "<>")):
			d.To = strings.Trim(candidate, "<>")
		default:
			d.To = lookup(req.Contacts, candidate)
		}
		action := strings.ToLower(strings.TrimSpace(prefix))
		switch {
		case strings.HasSuffix(action, "thank"):
			s = "thank you " + s
		case strings.HasSuffix(action, "invite"):
			s = "invite you " + s
		case strings.HasSuffix(action, "ask"):
			s = "ask " + s
		}
	}
	newName := contactName(req.Contacts, d.To)
	if e.name != newName && d.To != "" {
		for _, hello := range []string{"Hi", "Hello", "Dear", "Hey"} {
			if text, ok := strings.CutPrefix(d.Body, englishGreeting(hello, e.name)); ok {
				d.Body = englishGreeting(hello, newName) + text
				break
			}
		}
	}
	e.name = newName
	if !e.exact {
		e.content = strings.Trim(s, trimMarks+".")
	}
	return e
}

func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

func subjectLine(s string) string {
	s = capitalize(strings.Trim(s, trimMarks+"."))
	if r := []rune(s); len(r) > 72 {
		return string(r[:71]) + "…"
	}
	return s
}

func writeEnglish(d *Draft, e edit) {
	if e.subject != "" {
		d.Subject = e.subject
	}
	switch {
	case e.exact:
		d.Body = e.content
	case d.Body != "":
		d.Body = reviseEnglish(d.Body, e.name, e.content)
	default:
		if e.content == "" && d.Subject == "" {
			return
		}
		subject, text := englishMessage(d.Subject, e.content)
		if d.Subject == "" {
			d.Subject = subjectLine(subject)
		}
		d.Body = englishGreeting("Hi", e.name) + text + "\n\nThanks!"
	}
	if d.Subject == "" {
		d.Subject = subjectLine(strings.SplitN(d.Body, "\n", 2)[0])
	}
}

func englishGreeting(hello, name string) string {
	if name != "" && englishText(name) {
		hello += " " + name
	}
	return hello + ",\n\n"
}

func englishMessage(subject, content string) (string, string) {
	lower := strings.ToLower(content)
	for _, prefix := range []string{"to ", "asking ", "inviting ", "thanking "} {
		if strings.HasPrefix(lower, prefix) {
			content = map[string]string{"asking ": "ask ", "inviting ": "invite ", "thanking ": "thank "}[prefix] + content[len(prefix):]
			lower = strings.ToLower(content)
			break
		}
	}
	for _, prefix := range []string{"invite them to ", "invite him to ", "invite her to ", "invite you to "} {
		if strings.HasPrefix(lower, prefix) {
			return "Meeting invitation", "I'd like to invite you to " + content[len(prefix):] + ". Would that work for you?"
		}
	}
	for _, prefix := range []string{"thank you for ", "thank them for ", "thank her for ", "thank him for "} {
		if strings.HasPrefix(lower, prefix) {
			return "Thank you for " + content[len(prefix):], "Thank you for " + content[len(prefix):] + ". I really appreciate the time you took to help."
		}
	}
	for _, prefix := range []string{"ask about ", "ask them about ", "ask her about ", "ask him about ", "follow up on "} {
		if strings.HasPrefix(lower, prefix) {
			topic := content[len(prefix):]
			return topic, "Could you share an update on " + topic + "?"
		}
	}
	for _, prefix := range []string{"discuss ", "regarding ", "about "} {
		if strings.HasPrefix(lower, prefix) {
			topic := content[len(prefix):]
			return topic, "I'd like to discuss " + topic + ". When would be a good time to talk?"
		}
	}
	if content == "" {
		return subject, "I'm writing about " + subject + ". Could you share your thoughts when you have a moment?"
	}
	return content, capitalize(content) + "."
}

func reviseEnglish(body, name, instruction string) string {
	if instruction == "" {
		return body
	}
	for _, pattern := range []*regexp.Regexp{appendEN, appendRE} {
		if m := pattern.FindStringSubmatch(instruction); m != nil {
			addition := strings.Trim(m[1], "\"“” ")
			if addition == "" {
				return body
			}
			last, _ := utf8.DecodeLastRuneInString(addition)
			if !strings.ContainsRune(".!?。！？", last) {
				addition += "."
			}
			for _, end := range endingsEN {
				if text, ok := strings.CutSuffix(body, "\n\n"+end); ok {
					return text + "\n\n" + addition + "\n\n" + end
				}
			}
			return body + "\n\n" + addition
		}
	}
	for _, pattern := range []*regexp.Regexp{replaceEN, replaceRE} {
		if m := pattern.FindStringSubmatch(instruction); m != nil {
			return strings.ReplaceAll(body, strings.Trim(m[1], "「」“”\" "), strings.Trim(m[2], "「」“”\" "))
		}
	}
	tone := normalizeTone(instruction)
	if tone == "" {
		return body
	}
	for _, hello := range []string{"Hi", "Hello", "Dear", "Hey"} {
		body = strings.TrimPrefix(body, englishGreeting(hello, name))
	}
	for _, end := range endingsEN {
		body = strings.TrimSuffix(body, "\n\n"+end)
	}
	switch tone {
	case "简短":
		return body
	case "正式":
		return englishGreeting("Hello", name) + strings.NewReplacer("I'd", "I would", "I'm", "I am").Replace(body) + "\n\nThank you for your time and consideration."
	default:
		return englishGreeting("Hey", name) + body + "\n\nLooking forward to hearing from you!"
	}
}

var endingsEN = []string{"Thanks!", "Thank you for your time and consideration.", "Looking forward to hearing from you!"}

func normalizeTone(instruction string) string {
	switch tone := strings.ToLower(toneEN.FindString(strings.Trim(instruction, trimMarks+"."))); {
	case tone == "":
		zh := toneRE.FindString(instruction)
		if zh == "" {
			return ""
		}
		if strings.ContainsAny(zh, "短简") {
			return "简短"
		}
		if strings.Contains(zh, "正式") || strings.Contains(zh, "商务") || strings.Contains(zh, "客气") || strings.Contains(zh, "礼貌") || strings.Contains(zh, "委婉") {
			return "正式"
		}
	case strings.Contains(tone, "short") || strings.Contains(tone, "concise") || tone == "brief":
		return "简短"
	case strings.Contains(tone, "formal") || tone == "polite" || tone == "professional":
		return "正式"
	}
	return "自然"
}
