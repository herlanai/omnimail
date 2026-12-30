package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/herlanai/omnimail/internal/mailbox"
)

// Folder IDs are local view keys, never names or paths sent to an IMAP server.
type MailFolder struct {
	ID     string     `json:"id"`
	Name   string     `json:"name"`
	After  string     `json:"after,omitempty"` // System folder key; empty defaults to trash.
	Unread int        `json:"unread"`
	Rules  []MoveRule `json:"rules,omitempty"`
}

type MoveRule struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type FolderInput struct {
	Email  string `json:"email"`
	Action string `json:"action"`
	Folder string `json:"folder,omitempty"`
	After  string `json:"after,omitempty"`
	Name   string `json:"name,omitempty"`
	Rule   string `json:"rule,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Value  string `json:"value,omitempty"`
}

type FolderResult struct {
	ID    string `json:"id,omitempty"`
	Error string `json:"error"`
}

type MoveInput struct {
	Email       string `json:"email"`
	Folder      string `json:"folder"`
	ID          string `json:"id"`
	Destination string `json:"destination"`
	Kind        string `json:"kind"`
	Value       string `json:"value,omitempty"`
	Automatic   bool   `json:"automatic,omitempty"`
	Preview     bool   `json:"preview,omitempty"`
	Token       string `json:"token,omitempty"`
}

type MoveResult struct {
	Count    int      `json:"count"`
	Examples []string `json:"examples,omitempty"`
	Value    string   `json:"value,omitempty"`
	Token    string   `json:"token,omitempty"`
	MovedIDs []string `json:"movedIds,omitempty"`
	Error    string   `json:"error"`
}

func (d store) folderIndex(email, folder string) int {
	return slices.IndexFunc(d.Folders[email], func(f MailFolder) bool { return f.ID == folder })
}

// Keep custom folders in sidebar order so the first matching rule wins.
// Storing only the system anchor lets a neighboring folder move or disappear
// without dragging its former siblings along.
var systemFolderOrder = []string{"inbox", "starred", "drafts", "sent", "subscriptions", "promotions", "social", "updates", "junk", "trash"}

func (d store) folderInsertion(email, after string) (anchor string, index int) {
	folders := d.Folders[email]
	if i := d.folderIndex(email, after); i >= 0 {
		return cmp.Or(folders[i].After, "trash"), i + 1
	}
	rank := slices.Index(systemFolderOrder, after)
	if rank < 0 || d.systemFolder(email, after) == "" {
		return "", -1
	}
	// Immediately after a system row means before any custom rows in its group.
	for i, folder := range folders {
		if slices.Index(systemFolderOrder, cmp.Or(folder.After, "trash")) >= rank {
			return after, i
		}
	}
	return after, len(folders)
}

func (d store) systemFolder(email, view string) string {
	if (view == "social" || view == "updates") && !d.gmailCategories(email) {
		return ""
	}
	return physicalFolder(view)
}

func (d store) sourceFolder(email, view string) string {
	if strings.HasPrefix(view, "custom-") && d.folderIndex(email, view) >= 0 {
		return "inbox"
	}
	return d.systemFolder(email, view)
}

func validLabel(text string, limit int) bool {
	return text != "" && utf8.RuneCountInString(text) <= limit && strings.IndexFunc(text, unicode.IsControl) < 0
}

func (s *Service) Folder(ctx context.Context, r FolderInput) FolderResult {
	s.write.Lock()
	defer s.write.Unlock()
	if ctx.Err() != nil {
		return FolderResult{Error: actionCanceled}
	}
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return FolderResult{Error: missingAccount}
	}
	owner := a.Email
	folders := d.Folders[owner]
	i := d.folderIndex(owner, r.Folder)
	if r.Action != "create" && i < 0 {
		return FolderResult{Error: "文件夹不存在，请刷新后重试"}
	}
	var position int
	var rule MoveRule
	ruleIndex := -1
	switch r.Action {
	case "create", "rename":
		r.Name = strings.TrimSpace(r.Name)
		if !validLabel(r.Name, 48) {
			return FolderResult{Error: "文件夹名称应为 1 至 48 个字符"}
		}
		if r.Action == "create" {
			r.Folder = "custom-" + id()
		}
		for _, f := range folders {
			if f.ID != r.Folder && strings.EqualFold(f.Name, r.Name) {
				return FolderResult{Error: "该文件夹名称已存在"}
			}
		}
		switch strings.ToLower(r.Name) {
		case "推广", "社交", "动态", "social", "updates":
			if d.gmailCategories(owner) {
				return FolderResult{Error: "该文件夹名称已存在"}
			}
		case "收件箱", "星标邮件", "草稿箱", "已发送", "订阅", "广告邮件", "垃圾邮件", "已删除",
			"inbox", "starred", "drafts", "sent", "subscriptions", "promotions", "spam", "trash":
			return FolderResult{Error: "该文件夹名称已存在"}
		}
	case "reorder":
		if r.After == "" || r.After == r.Folder {
			return FolderResult{Error: invalidAction}
		}
		r.After, position = d.folderInsertion(owner, r.After)
		if position < 0 {
			return FolderResult{Error: invalidAction}
		}
		if i < position {
			position-- // The dragged row is removed before insertion.
		}
	case "delete":
	case "saveRule", "removeRule":
		if r.Rule != "" || r.Action == "removeRule" {
			ruleIndex = slices.IndexFunc(folders[i].Rules, func(v MoveRule) bool { return v.ID == r.Rule })
			if ruleIndex < 0 {
				return FolderResult{Error: "移动规则不存在，请刷新后重试"}
			}
		}
		if r.Action == "removeRule" {
			break
		}
		rule = MoveRule{ID: r.Rule, Kind: r.Kind, Value: r.Value}
		if problem := rule.normalize(); problem != "" {
			return FolderResult{Error: problem}
		}
		if existing := rule.duplicateFolder(folders); existing >= 0 {
			if existing == i {
				return FolderResult{Error: "该移动规则已存在"}
			}
			return FolderResult{Error: "该规则已保存在其他文件夹"}
		}
		if ruleIndex < 0 {
			rule.ID = id()
		}
	default:
		return FolderResult{Error: invalidAction}
	}

	err := s.update(func(next *store) {
		if next.Folders == nil {
			next.Folders = make(map[string][]MailFolder)
		}
		list := next.Folders[owner]
		switch r.Action {
		case "create":
			next.Folders[owner] = append(list, MailFolder{ID: r.Folder, Name: r.Name})
		case "rename":
			list[i].Name = r.Name
		case "reorder":
			moved := list[i]
			moved.After = r.After
			list = slices.Delete(list, i, i+1)
			next.Folders[owner] = slices.Insert(list, position, moved)
		case "delete":
			next.Folders[owner] = slices.Delete(list, i, i+1)
			for key, view := range next.Categories[owner] {
				if view == r.Folder {
					next.classify(owner, key, "inbox")
				}
			}
		case "saveRule":
			// Only future deliveries use the new rule. Existing assignments stand.
			if ruleIndex < 0 {
				list[i].Rules = append(list[i].Rules, rule)
			} else {
				list[i].Rules[ruleIndex] = rule
			}
		case "removeRule":
			list[i].Rules = slices.Delete(list[i].Rules, ruleIndex, ruleIndex+1)
		}
	})
	if err != nil {
		return FolderResult{Error: diskError}
	}
	return FolderResult{ID: r.Folder}
}

var replyPrefixes = regexp.MustCompile(`(?i)^(?:(?:re|fwd?|回复|答复|转发)\s*[:：]\s*)+`)

func ruleSubject(subject string) string {
	return strings.TrimSpace(replyPrefixes.ReplaceAllString(strings.TrimSpace(subject), ""))
}

func ruleSender(from string) string {
	addr, err := mail.ParseAddress(from)
	if err != nil {
		return ""
	}
	return addr.Address
}

// Folder edits and rules created from a message use the same stored values.
func (rule *MoveRule) normalize() string {
	value := strings.TrimSpace(rule.Value)
	var normalized string
	switch rule.Kind {
	case "sender":
		if validLabel(value, 320) {
			normalized = ruleSender(value)
		}
		if normalized == "" {
			return "请输入有效的发件人邮箱地址（最多 320 个字符）"
		}
	case "subject":
		if validLabel(value, 420) {
			normalized = ruleSubject(value)
		}
		if normalized == "" {
			return "请输入 1 至 420 个字符的邮件主题"
		}
	case "keyword":
		if !validLabel(value, 120) {
			return "请输入 1 至 120 个字符的关键词"
		}
		normalized = value
	default:
		return invalidAction
	}
	rule.Value = normalized
	return ""
}

func (rule MoveRule) duplicateFolder(folders []MailFolder) int {
	for i, f := range folders {
		for _, other := range f.Rules {
			if other.ID != rule.ID && other.Kind == rule.Kind && strings.EqualFold(other.Value, rule.Value) {
				return i
			}
		}
	}
	return -1
}

// The index always contains subject and preview, even before a full message
// is downloaded. Never fetch bodies or remote images to evaluate a rule.
func (rule MoveRule) matches(m mailbox.Message) bool {
	switch rule.Kind {
	case "sender":
		return strings.EqualFold(ruleSender(m.From), rule.Value)
	case "subject":
		return strings.EqualFold(ruleSubject(m.Subject), rule.Value)
	case "keyword":
		keyword := strings.ToLower(rule.Value)
		return strings.Contains(strings.ToLower(m.Subject), keyword) || strings.Contains(strings.ToLower(m.Preview), keyword)
	}
	return false
}

// Manual decisions have priority. If multiple rules match, the first folder
// in sidebar order wins, independent of map iteration order.
func (d store) arrivalFolder(email string, m mailbox.Message) string {
	if m.Folder != "inbox" || d.Categories[email][m.ID] != "" {
		return ""
	}
	for _, folder := range d.Folders[email] {
		for _, rule := range folder.Rules {
			if rule.matches(m) {
				return folder.ID
			}
		}
	}
	return ""
}

// Apply rules once at delivery. Flag changes and body fills are not arrivals,
// and removing a rule must not undo the assignments it already made.
func (d store) routeArrivals(email string, put []mailbox.Message) map[string]string {
	if len(d.Folders[email]) == 0 {
		return nil
	}
	var routed map[string]string
	for _, m := range put {
		if folder := d.arrivalFolder(email, m); folder != "" {
			if routed == nil {
				routed = make(map[string]string)
			}
			routed[m.ID] = folder
		}
	}
	if len(routed) > 0 {
		for _, old := range d.Messages[email] {
			delete(routed, old.ID)
		}
	}
	return routed
}

const staleSelection = "匹配结果已变化，请重新预览"

// Bind the preview to the source, destination, condition and exact selection.
// The optional "also move future messages" switch does not change the selection.
func moveToken(r MoveInput, value string, ids []string) string {
	return selectionToken(ids, r.Email, r.Folder, r.ID, r.Destination, r.Kind, value)
}

func selectionToken(ids []string, fields ...string) string {
	// Flag updates can reorder equal-date rows without changing the selection.
	ordered := slices.Clone(ids)
	slices.Sort(ordered)
	h := sha256.New()
	enc := json.NewEncoder(h)
	_ = enc.Encode(fields)
	_ = enc.Encode(ordered)
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) Move(ctx context.Context, r MoveInput) MoveResult {
	// Previews only need a snapshot. Applying a preview rechecks the matching
	// IDs under the writer lock before publishing all decisions in one update.
	if !r.Preview {
		s.write.Lock()
		defer s.write.Unlock()
	}
	if ctx.Err() != nil {
		return MoveResult{Error: actionCanceled}
	}
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return MoveResult{Error: missingAccount}
	}
	email := a.Email
	if d.cacheFailed[email] {
		return MoveResult{Error: cacheError}
	}
	dest := d.folderIndex(email, r.Destination)
	if r.Folder == r.Destination || d.sourceFolder(email, r.Folder) != "inbox" || d.sourceFolder(email, r.Destination) != "inbox" ||
		r.Automatic && (dest < 0 || r.Kind == "single") {
		return MoveResult{Error: invalidAction}
	}
	index := d.localIndex(email, r.Folder, r.ID)
	if index < 0 {
		return MoveResult{Error: staleMessage}
	}
	var ids []string
	var result MoveResult
	rule := MoveRule{Kind: r.Kind, Value: r.Value}
	if r.Kind == "single" {
		ids = []string{r.ID}
	} else {
		anchor := d.Messages[email][index]
		switch r.Kind {
		case "sender":
			rule.Value = anchor.From
		case "subject":
			rule.Value = anchor.Subject
		}
		if problem := rule.normalize(); problem != "" {
			if r.Kind == "sender" || r.Kind == "subject" {
				problem = "这封邮件缺少有效的发件人或主题"
			}
			return MoveResult{Error: problem}
		}
		result.Value = rule.Value
		for _, m := range d.Messages[email] {
			if !d.inView(email, r.Folder, m) || !rule.matches(m) {
				continue
			}
			ids = append(ids, m.ID)
			if r.Preview && len(result.Examples) < 3 {
				result.Examples = append(result.Examples, shorten(m.Subject, 120))
			}
		}
		result.Token = moveToken(r, rule.Value, ids)
	}
	result.Count = len(ids)
	if r.Preview {
		return result
	}
	if r.Kind != "single" && r.Token != result.Token {
		return MoveResult{Error: staleSelection}
	}
	if len(ids) == 0 && !r.Automatic {
		return MoveResult{Error: "未找到匹配邮件"}
	}
	addRule := r.Automatic
	if addRule {
		existing := rule.duplicateFolder(d.Folders[email])
		if existing >= 0 && existing != dest {
			return MoveResult{Error: "该规则已保存在其他文件夹"}
		}
		addRule = existing < 0
	}
	if ctx.Err() != nil {
		return MoveResult{Error: actionCanceled}
	}
	err := s.update(func(next *store) {
		for _, key := range ids {
			next.classify(email, key, r.Destination)
		}
		if addRule {
			rule.ID = id()
			folder := &next.Folders[email][dest]
			folder.Rules = append(folder.Rules, rule)
		}
	})
	if err != nil {
		return MoveResult{Error: diskError}
	}
	if len(ids) <= 200 {
		result.MovedIDs = ids
	}
	return result
}
