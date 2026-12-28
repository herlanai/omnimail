package compose

import (
	"regexp"
	"strings"
)

var (
	envelopeRE = regexp.MustCompile(`(?i)^(?:请帮我|请你|请给|帮我|麻烦你|麻烦|我想要|我想|我要|拟好|草拟|起草|新建|生成|准备|` +
		`收件人(?:邮箱|地址)?(?:是|为|改成|改为|换成)?|收件地址|发至|发给|发到|寄给|写给|再给|另外给|给|回复|to\b|` +
		`(?:发送|[写发寄])?(?:一?[封份个]|电子邮件|邮件草稿|邮件|草稿|信|$)|告诉[他她]们?|跟[他她]说|说一下|说|关于)`)
	genreRE   = regexp.MustCompile(`^(会议邀请(?:邮件)?|感谢邮件|邀请邮件|感谢信|邀请函|跟进邮件)(?:[，,。；; ]+|$)`)
	personRE  = regexp.MustCompile(`^(约|邀请|问问|问|提醒|请|感谢)[他她]`)
	appendRE  = regexp.MustCompile(`^(?:在)?(?:正文|结尾|末尾|最后)?(?:再)?(?:补充|添加|增加|加上|加|附上|补)(?:一句话?|一点|一段话?|上)?[：:，, ]*(.+)$`)
	replaceRE = regexp.MustCompile(`^(?:把|将)?(.+?)(?:替换为|改为|改成|换成)(.+)$`)
	toneRE    = regexp.MustCompile(`(?:语气|措辞|写得|写的|要)?(?:更|再)?(?:正式|商务|礼貌|客气|委婉|亲切|自然|轻松|随意|友好|口语化|简短|精简|简洁|简练|短|简明|简化|润色)(?:一些|一点|点|些|一下|点儿)?$`)
)

func cleanInstruction(s string) string {
	for {
		s = strings.Trim(s, trimMarks+"<>「」“”")
		prefix := envelopeRE.FindString(s)
		if prefix == "" {
			break
		}
		s = strings.TrimPrefix(s, prefix)
	}
	for _, ending := range []string{"的电子邮件", "的邮件", "的信"} {
		s = strings.TrimSuffix(s, ending)
	}
	return strings.Trim(s, trimMarks)
}

func writeLocal(d *Draft, change edit) {
	if change.subject != "" {
		d.Subject = change.subject
	}
	content := change.content
	if change.exact {
		d.Body = content
	} else if d.Body != "" {
		d.Body = revise(d.Body, change.name, content)
	} else {
		if genre := genreRE.FindStringSubmatch(content); genre != nil {
			content = strings.TrimPrefix(content, genre[0])
			if d.Subject == "" {
				d.Subject = genre[1]
				if strings.HasPrefix(content, "感谢") {
					d.Subject = headline(sentence(content))
				}
			}
		}
		tone := toneRE.FindString(content)
		content = strings.Trim(strings.TrimSuffix(content, tone), trimMarks)
		if content == "" {
			if d.Subject == "" {
				return
			}
			content = topicSentence(d.Subject)
		}
		if d.Subject == "" {
			d.Subject = headline(personRE.ReplaceAllString(content, ""))
		}
		d.Body = greeting(change.name, "你好！") + sentence(content) + "\n\n谢谢！"
		d.Body = revise(d.Body, change.name, tone)
	}
	if d.Subject == "" {
		d.Subject = headline(d.Body)
	}
}

func headline(s string) string {
	if idx := strings.IndexAny(s, "。！？\n；?!"); idx > 0 {
		s = s[:idx]
	}
	if r := []rune(s); len(r) > 32 {
		s = string(r[:31]) + "…"
	}
	return strings.Trim(s, trimMarks)
}

func greeting(name, hello string) string {
	if name != "" {
		return name + "，" + hello + "\n\n"
	}
	return hello + "\n\n"
}

func sentence(s string) string {
	s = strings.Trim(s, "，,：: 「」“”\"")
	if m := personRE.FindStringSubmatch(s); m != nil {
		rest := strings.TrimPrefix(s, m[0])
		switch m[1] {
		case "约", "邀请":
			return "想" + m[1] + "你" + rest + "。你看这个时间方便吗？"
		case "问", "问问":
			return "想问一下，你" + rest + "？"
		default:
			s = m[1] + "你" + rest
		}
	}
	if strings.HasSuffix(s, "吗") || strings.HasSuffix(s, "呢") {
		return s + "？"
	}
	if strings.HasSuffix(s, "。") || strings.HasSuffix(s, "？") || strings.HasSuffix(s, "！") {
		return s
	}
	return s + "。"
}

// For subject-only requests, avoid inventing dates, commitments or attachments.
func topicSentence(topic string) string {
	switch {
	case strings.Contains(topic, "感谢"):
		return "想专门写封信向你道谢。谢谢你花时间提供帮助，这份支持对我很重要。"
	case strings.Contains(topic, "进展") || strings.Contains(topic, "进度"):
		return "想和你确认一下" + topic + "。方便时，能否简单同步一下目前的情况和下一步计划？"
	case strings.Contains(topic, "反馈") || strings.Contains(topic, "评审"):
		return "关于" + topic + "，想听听你的看法。如果有需要调整的地方，也请直接告诉我。"
	case strings.Contains(topic, "会") || strings.Contains(topic, "邀请"):
		return "想和你确认一下「" + topic + "」的安排。你方便参加吗？如果有时间冲突，也请告诉我。"
	default:
		return "关于「" + topic + "」，想和你聊聊。方便时请告诉我你的想法，我们再一起商量下一步。"
	}
}

func revise(body, name, instruction string) string {
	if instruction == "" {
		return body
	}
	if m := appendEN.FindStringSubmatch(instruction); m != nil {
		instruction = "加一句" + m[1]
	} else if m := replaceEN.FindStringSubmatch(instruction); m != nil {
		instruction = "把" + m[1] + "改成" + m[2]
	}
	if m := appendRE.FindStringSubmatch(instruction); m != nil {
		addition := sentence(m[1])
		for _, ending := range closings {
			if text, ok := strings.CutSuffix(body, "\n\n"+ending); ok {
				return text + "\n\n" + addition + "\n\n" + ending
			}
		}
		return body + "\n\n" + addition
	}
	if m := replaceRE.FindStringSubmatch(instruction); m != nil {
		return strings.ReplaceAll(body, strings.Trim(m[1], "「」“”\" "), strings.Trim(m[2], "「」“”\" "))
	}
	tone := normalizeTone(instruction)
	if tone == "" {
		return body
	}
	// Preserve the substantive paragraphs when changing register or length.
	for _, hello := range []string{"你好！", "您好！", "嗨！"} {
		body = strings.TrimPrefix(body, greeting(name, hello))
	}
	for _, ending := range closings {
		body = strings.TrimSuffix(body, "\n\n"+ending)
	}
	switch tone {
	case "简短":
		return body
	case "正式":
		return greeting(name, "您好！") + strings.ReplaceAll(body, "你", "您") + "\n\n感谢您的时间，期待您的回复。"
	default:
		return greeting(name, "嗨！") + strings.ReplaceAll(body, "您", "你") + "\n\n期待你的回复！"
	}
}

var closings = []string{"谢谢！", "感谢您的时间，期待您的回复。", "期待你的回复！"}
