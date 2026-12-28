package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/herlanai/omnimail/internal/compose"
	"github.com/herlanai/omnimail/internal/mailbox"
)

var demoContacts = []compose.Address{
	{Name: "陈思远", Email: "siyuan@example.com"},
	{Name: "林夏", Email: "xia@example.com"},
	{Name: "苏然", Email: "ran@example.com"},
	{Name: "周屿", Email: "zhou@example.com"},
	{Name: "许宁", Email: "ning@example.com"},
	{Name: "陆川", Email: "chuan@example.com"},
}

func example(now time.Time) store {
	const home = "lin@example.com"
	const work = "studio@example.com"
	d := store{Accounts: []Account{{Name: "个人邮箱", Email: home, Local: true}, {Name: "工作邮箱", Email: work, Local: true}},
		Servers: map[string]mailbox.Account{}, Messages: map[string][]mailbox.Message{},
		Prefs: Prefs{Email: home, Glaze: "ivory"}}
	for i, p := range []struct{ subject, body string }{
		{"新版首页设计反馈", "你好，\n\n新版的首页我看过了，整体感觉非常好。关于导航和移动端布局，我有几个小建议，明天下午方便一起过一遍吗？"},
		{"周五的产品评审会", "周五下午三点的会议室已经预订好了，记得带上最新的交互原型。到时见！"},
		{"冬季影展邀请函", "想邀请你参加这个周末的摄影展。展览从周六上午十点开始，下午还有一场创作者分享会，期待见到你！"},
		{"下周的工作安排", "想和你确认一下下周的排期。周二讨论第一版方案，周四进行内部评审，这样安排可以吗？"},
		{"字体授权确认", "你咨询的字体授权范围已确认，包含桌面端和移动端的应用内展示。如有其他问题，欢迎继续联系。"},
		{"读书会 · 一月选书", "一月读书会的书单新鲜出炉啦！欢迎把想读的书发给我，这周末一起投票。"},
		{"新项目启动时间", "客户已确认下周启动，方便今天同步一下项目分工和工作节奏吗？"},
	} {
		email := home
		if i == 6 {
			email = work
		}
		c := demoContacts[i%len(demoContacts)]
		d.Messages[email] = append(d.Messages[email], mailbox.Message{ID: fmt.Sprintf("in-%d", i), Folder: "inbox", From: c.Email, FromName: c.Name, To: email, Subject: p.subject, Body: p.body, Preview: p.body, Date: now.Add(-time.Duration(1+i*i) * time.Hour), Unread: i < 5 || i == 6, Starred: i == 0 || i == 2})
	}
	for i, t := range []struct{ title, request, body string }{
		{"确认下周的项目排期", "帮我给陈思远写封邮件，确认下周的项目排期。", "思远，你好！\n\n想和你确认一下下周的项目排期。各阶段的交付时间是否有调整？如果有需要协调的地方，我们可以提前安排。\n\n期待你的回复！"},
		{"设计方案反馈", "给林夏写封邮件，感谢她的设计方案，建议再试试暖色。", "林夏，你好！\n\n谢谢你发来的设计方案，整体布局很清晰。配色上能否再试一个偏暖的版本？我们可以对比一下两种方案的效果。\n\n辛苦了！"},
		{"回复影展邀请", "帮我回复苏然，我周六会去看展。", "苏然，你好！\n\n谢谢邀请，周六我会去看展。很期待这次展览，到时候见！"},
		{"商务合作初步沟通", "用工作邮箱给周屿写封邮件，约时间聊一下合作。", "周屿，你好！\n\n希望能约个时间和你聊聊接下来的合作方向。你下周什么时候方便？\n\n期待交流。"},
	} {
		c := demoContacts[i]
		email := home
		if i == 3 {
			email = work
		}
		subject := t.title
		letter := compose.Draft{From: email, To: c.Email, Subject: subject, Body: t.body}
		key := fmt.Sprintf("example-%d", i)
		d.Messages[email] = append(d.Messages[email], mailbox.Message{ID: key, Folder: "drafts", From: email, To: c.Email, Subject: subject, Body: t.body, Preview: strings.ReplaceAll(t.body, "\n", " "), Date: now.Add(-time.Duration(i+2) * time.Hour)})
		d.Chats = append(d.Chats, Chat{ID: key, Title: t.title, Email: email, Turns: []Turn{{User: t.request, Reply: "写好了，已保存到草稿箱。"}}, Draft: &letter, MessageID: key, Saved: true})
	}
	d.Messages[home] = append(d.Messages[home], mailbox.Message{ID: "sent-1", Folder: "sent", From: home, To: demoContacts[2].Email, Subject: "本月读书会", Body: "苏然，你好！\n\n这个月的读书会我也参加，周末见。", Preview: "这个月的读书会我也参加，周末见。", Date: now.Add(-48 * time.Hour)})
	return d
}
