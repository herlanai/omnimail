package compose

import (
	"regexp"
	"strings"
)

type edit struct {
	subject, content, name string
	exact                  bool
}

const (
	addressPrefix  = "[a-zA-Z0-9.!#$%&'*+/=?^_\x60{|}~-]+@"
	addressPattern = addressPrefix + "[a-zA-Z0-9-]+(?:\\.[a-zA-Z0-9-]+)+"
	trimMarks      = " \t\r\n,，。？！?!；;:：、"
)

var (
	addressRE       = regexp.MustCompile(addressPattern)
	addressPrefixRE = regexp.MustCompile("^" + addressPrefix)
	fromRE          = regexp.MustCompile(`(?i)(?:使用|用|从|通过|换用|改用|发件(?:人|账号|邮箱|地址|箱)|from\b)` +
		`\s*(?:是|为|用|改成|改为|换成|[:：])?\s*(?:我的?|这个)?\s*[<「“]?(` +
		addressPattern + `|[\p{Han}a-zA-Z0-9_-]{1,24}?(?:邮箱|账号|账户))` +
		`\s*[>」”]?\s*(?:这个|的)?(?:邮箱|账号|账户)?(?:来)?(?:发送|发出|发信|写信|写)?`)
	fromAfterRE   = regexp.MustCompile(`^(` + addressPattern + `)\s*(?:作为发件人|作为发件邮箱|(?:这个)?邮箱(?:来)?(?:写|发|给)|写给|发给|给)`)
	subjectRE     = regexp.MustCompile(`(?i)(?:邮件)?(?:主题|标题|subject\b)\s*(?:修改为|改成|改为|换成|写成|就写|写|定为|是|为|叫做|叫)?\s*[:：]?\s*(?:[「“《"]([^」”》"]+)[」”》"]|([^，,。；;\r\n]+))`)
	bodyRE        = regexp.MustCompile(`(?i)(?:邮件)?(?:正文|内容|body\b)(?:\s*(?:修改为|改成|改为|换成|写成|就写|写|是|为|[:：])|\s+)\s*[:：]?\s*`)
	unknownNameRE = regexp.MustCompile(`^(?:[\p{Han}a-zA-Z·]{1,24}?)(?:\s*(?:写|发|寄)(?:一?[封份个])?(?:邮件|信)|[,，。；;]|$)`)
	toRE          = regexp.MustCompile(`(?i)(?:收件人(?:邮箱|地址)?|收件地址|寄给|发至|发给|写给|给|to\b|回复|联系|通知|邀请|提醒|告诉)\s*(?:是|为|改成|改为|换成|[:：])?\s*`)
	translateRE   = regexp.MustCompile(`(?i)^(?:(?:please )?translate\b|(?:请|帮我|请帮我)?(?:把这封(?:邮件|信|草稿))?翻译)`)
	sendOnlyRE    = regexp.MustCompile(`^(?:请|帮我|请帮我)?(?:现在|直接|立即|确认|马上|就)?(?:把这封(?:邮件|信|草稿))?(?:发送|发出去|发出|寄出|发了)(?:邮件|这封信|这封邮件|这封草稿|给他|给她)?(?:吧)?$`)
	newLetterRE   = regexp.MustCompile(`^(?:请|帮我|请帮我|我想|我要)?(?:另外|再|重新|另外再)?(?:用[^，。]{1,64}?)?(?:给[^，。]{1,80}?(?:写|发(?:送)?|寄)(?:一?[封个份])?(?:邮件|信)|(?:写|发(?:送)?)(?:一?[封个份])?(?:邮件|信)给|写一封新的|另写)`)
)

// StartsLetter distinguishes a new request from revisions to an open draft.
func StartsLetter(text string) bool {
	text = strings.TrimSpace(text)
	if newLetterRE.MatchString(text) || startEN.MatchString(text) || sendLetterRE.MatchString(text) {
		return true
	}
	if route := fromEN.FindString(text); route != "" && strings.HasPrefix(text, route) {
		tail := strings.Trim(strings.TrimPrefix(text, route), trimMarks)
		return startEN.MatchString(strings.TrimPrefix(tail, "to "))
	}
	return false
}

// SendOnly asks to review an existing draft without regenerating it.
func SendOnly(text string) bool {
	text = strings.Trim(text, trimMarks+".")
	return sendOnlyRE.MatchString(text) || sendOnlyEN.MatchString(text)
}

// This is a navigation hint only. Match the user's opening request, never a
// quoted instruction in the body or a model-generated field.
var sendLetterRE = regexp.MustCompile(`(?i)^(?:(?:请|请帮我|我想|我要|帮我)?(?:用[^，。]{1,64}?)?(?:给[^，。]{1,80}?)?(?:发(?:送)?|寄)(?:一?[封个份])?(?:邮件|信)|(?:(?:please|could you|can you) )*send (?:to |(?:(?:a|an|another|new) )*(?:email|letter|message)\b))`)

func parse(req Request, d *Draft) edit {
	e := edit{name: contactName(req.Contacts, d.To)}
	s := req.Text
	if d.Body != "" && appendRE.MatchString(s) {
		// An appended sentence may include another person's email address.
		e.content = strings.Trim(s, trimMarks)
		return e
	}
	// Take literal body text out before looking for headers. Any email
	// addresses it contains belong to the prose, not the envelope.
	if m := bodyRE.FindStringIndex(s); m != nil {
		e.content = strings.TrimSpace(s[m[1]:])
		e.exact = e.content != ""
		s = s[:m[0]]
		// A final “，用 xx 邮箱来写” is a routing instruction. Keep
		// inline mentions or quoted addresses in the literal body.
		if i := strings.LastIndexAny(e.content, "，,；;"); i >= 0 {
			last := strings.Trim(e.content[i:], trimMarks)
			if last != "" && fromRE.FindString(last) == last && strings.ContainsAny(last, "写发") {
				e.content = strings.TrimSpace(e.content[:i])
				s += "，" + last
			}
		}
	}
	if matches := fromRE.FindAllStringSubmatch(s, 2); len(matches) > 0 {
		d.From = matches[0][1]
		if len(matches) > 1 && !strings.EqualFold(d.From, matches[1][1]) {
			d.From = ""
		}
		s = fromRE.ReplaceAllString(s, "")
	} else if m := fromAfterRE.FindStringSubmatch(s); m != nil {
		d.From = m[1]
		s = strings.TrimPrefix(s, m[0])
		if strings.HasSuffix(m[0], "给") {
			s = "给" + s
		}
	}
	if m := subjectRE.FindStringSubmatch(s); m != nil {
		e.subject = strings.TrimSpace(m[1] + m[2])
		s = strings.Replace(s, m[0], "", 1)
	}
	if req.AddressBook != nil {
		if email := lookup(req.Accounts, d.From); email != "" {
			req.Contacts = req.AddressBook(email)
		}
	}
	s = recipient(req, d, strings.Trim(s, trimMarks))
	newName := contactName(req.Contacts, d.To)
	if e.name != newName && d.To != "" {
		for _, hello := range []string{"你好！", "您好！", "嗨！"} {
			if text, ok := strings.CutPrefix(d.Body, greeting(e.name, hello)); ok {
				d.Body = greeting(newName, hello) + text
				break
			}
		}
	}
	e.name = newName
	if !e.exact {
		e.content = cleanInstruction(s)
	}
	return e
}

func contactName(contacts []Address, email string) string {
	for _, contact := range contacts {
		if email != "" && strings.EqualFold(contact.Email, email) {
			return contact.Name
		}
	}
	return ""
}

func recipient(req Request, d *Draft, s string) string {
	to := toRE.FindStringIndex(s)
	if to == nil && lookup(req.Accounts, d.From) == "" &&
		(lookup(req.Accounts, s) != "" || (d.To != "" && validAddress(s))) {
		// A bare reply to a sender clarification.
		d.From = s
		return ""
	}
	// Recognize names only at a recipient position. In “给小王写信，
	// 请联系 x@example.org”, the second address belongs in the prose.
	start := 0
	if to != nil {
		start = to[1]
	}
	name := ""
	for _, contact := range req.Contacts {
		if len(contact.Name) > len(name) && strings.HasPrefix(s[start:], contact.Name) {
			name = contact.Name
		}
	}
	// Even an incomplete address like “alex@” must not resolve to a
	// different contact named “alex”. Keep later addresses in prose alone.
	if name != "" && !addressPrefixRE.MatchString(s[start:]) {
		rest := strings.TrimSpace(s[start+len(name):])
		if strings.HasPrefix(rest, "和") || strings.HasPrefix(rest, "、") {
			d.To = ""
			return ""
		}
		d.To = lookup(req.Contacts, name)
		return s[:start] + rest
	}
	if strings.Contains(s, "@") {
		// An ambiguous or malformed address must never leave an old recipient
		// in place when editing.
		d.To = addressRE.FindString(s)
		if strings.Count(s, "@") > 1 || d.To == "" {
			d.To = ""
			return ""
		}
		return strings.Replace(s, d.To, "", 1)
	}
	if to != nil {
		label := s[to[0]:start]
		if strings.Contains(label, "给") || strings.Contains(label, "收件") {
			d.To = ""
			if unknown := unknownNameRE.FindString(s[start:]); unknown != "" {
				return s[:to[0]] + s[start+len(unknown):]
			}
		}
	}
	return s
}
