//go:build !js || !wasm

package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/web/push"

	"github.com/monstercameron/earlcameroncom2027/blog"
	"github.com/monstercameron/earlcameroncom2027/chat"
)

var chatBackend *chat.Chat

// UseChat connects the chat page to the model. Without it the page says it
// isn't set up.
func UseChat(c *chat.Chat) { chatBackend = c }

// chats checks the session and returns the chat.
func chats(ctx context.Context) (*chat.Chat, error) {
	if !sessionOf(ctx).ok {
		return nil, signedOut(ctx)
	}
	if chatBackend == nil {
		return nil, rpc.Error(http.StatusServiceUnavailable, "chat_off", "Chat isn't set up on this server. Set GLIMMER_URL and GLIMMER_KEY_FILE.")
	}
	return chatBackend, nil
}

func chatErr(ctx context.Context, what string, err error) error {
	if statusOf(err) != 0 {
		return err
	}
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return rpc.Error(http.StatusNotFound, "not_found", "That isn't there any more.")
	case errors.Is(err, chat.ErrBusy):
		return rpc.Error(http.StatusConflict, "busy", "A reply is still being written. Stop it first, or wait for it.")
	case errors.Is(err, chat.ErrFileKind):
		return rpc.Error(http.StatusUnprocessableEntity, "bad_file", "This kind of file can't be read. Pictures (iPhone ones too), PDF, Word, Excel, PowerPoint, EPUB, RTF, 3D parts (STL, 3MF, OBJ) and text files can.")
	case errors.Is(err, chat.ErrNotSkill):
		return rpc.Error(http.StatusUnprocessableEntity, "bad_skill", "That isn't a skill. Choose a SKILL.md file, or a zip with one inside.")
	case errors.Is(err, chat.ErrNotAsking):
		return rpc.Error(http.StatusConflict, "answered", "That question has been answered already, or the reply was stopped.")
	case errors.Is(err, chat.ErrSignIn):
		return rpc.Error(http.StatusConflict, "sign_in", "Sign in to this connector first, under Settings.")
	case errors.Is(err, chat.ErrNotExport):
		return rpc.Error(http.StatusUnprocessableEntity, "bad_export", "That isn't a ChatGPT, Claude or Glimmer export. Use the zip they email you, or the conversations.json inside it.")
	case strings.HasPrefix(err.Error(), "chat: "):
		return rpc.Error(http.StatusUnprocessableEntity, "refused", strings.ToUpper(err.Error()[6:7])+err.Error()[7:]+".")
	}
	chatBackend.Log.ErrorContext(ctx, "chat", "op", what, "err", err)
	return rpc.Error(http.StatusInternalServerError, "internal", "Something went wrong on the server. Try again.")
}

// plainly lets the owner read why something from outside didn't work.
func plainly(err error) error {
	if err == nil || strings.HasPrefix(err.Error(), "chat: ") {
		return err
	}
	return fmt.Errorf("chat: %w", err)
}

func toItem(c *chat.Chat, v chat.Conv) ChatItem {
	return ChatItem{ID: v.ID, Title: v.Title, Pinned: v.Pinned, Archived: v.Archived, Unread: v.Unread, Project: v.ProjectID, Locked: v.Locked, Running: c.Running(v.ID) != nil, At: v.Updated.Unix()}
}

func toFiles(fs []chat.File) []ChatFile {
	var out []ChatFile
	for _, f := range fs {
		out = append(out, ChatFile{ID: f.ID, Name: f.Name, Image: f.Image, Size: f.Size, From: f.Origin})
	}
	return out
}

func toDocRef(a chat.Canvas, n int) ChatDocRef {
	if n == 0 {
		n = a.Versions
	}
	return ChatDocRef{ID: a.ID, Conv: a.ConvID, Title: a.Title, Kind: a.Kind, Access: a.Access, N: n, At: a.Updated.Unix(), Made: a.Made, Edited: a.Edited, In: a.EditedIn, Pinned: a.Pinned, Project: a.Project}
}

// ids splits a list of IDs with commas between.
func ids(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' })
}

func toTool(ctx context.Context, c *chat.Chat, t *chat.Call) *ChatTool {
	out := &ChatTool{ID: t.ID, Name: t.Name, Label: t.Label, Status: t.Status, Data: t.Data, Out: clipText(t.Result, 6000), View: t.View, Files: toFiles(c.Store.Files(ctx, t.Files))}
	if t.Data != "" {
		return out
	}
	var args map[string]any
	if json.Unmarshal([]byte(t.Args), &args) == nil {
		if code, ok := args["code"].(string); ok {
			out.In = code
		} else if t.Name != "write_document" && t.Name != "edit_document" && t.Name != "show_app" {
			b, _ := json.MarshalIndent(args, "", "  ")
			out.In = clipText(string(b), 4000)
		}
	}
	for _, s := range t.Sources {
		out.Sources = append(out.Sources, ChatSource{N: s.N, URL: s.URL, Title: s.Title, Site: s.Site(), Text: s.Snippet, Date: s.Date})
	}
	for _, src := range t.Charts {
		ch := blog.ParseChart(src)
		out.Charts = append(out.Charts, toChart(&ch))
	}
	if t.Doc != "" {
		if a, err := c.Store.Canvas(ctx, t.Doc); err == nil {
			r := toDocRef(a, t.Version)
			r.Inline = t.Inline
			out.Doc = &r
		}
	}
	return out
}

func clipText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// citable are the sources a reply can point to: its own and those of the
// replies before it on the branch.
func citable(path []chat.Message, m chat.Message) []chat.Source {
	var out []chat.Source
	for _, p := range append(slices.Clone(path), m) {
		for _, s := range p.Steps {
			if s.Tool != nil {
				out = append(out, s.Tool.Sources...)
			}
		}
	}
	return out
}

func toStep(ctx context.Context, c *chat.Chat, s chat.Step, src []chat.Source) ChatStep {
	out := ChatStep{Kind: s.Kind, MS: s.MS}
	switch s.Kind {
	case "said":
		out.Text, out.Files = s.Text, toFiles(c.Store.Files(ctx, s.Files))
	case "think", "note":
		out.Text = s.Text
	case "text":
		out.Blocks = chat.Blocks(s.Text, src)
	case "tool":
		out.Tool = toTool(ctx, c, s.Tool)
	}
	return out
}

func toTurn(ctx context.Context, c *chat.Chat, all, before []chat.Message, m chat.Message) ChatTurn {
	t := ChatTurn{ID: m.ID, Parent: m.Parent, Mine: m.Role == "user", Note: m.Note, Text: m.Plain(), Quote: m.Quote, ChatWay: ChatWay(m.Way), Files: toFiles(c.Store.Files(ctx, m.Files)),
		Status: m.Status, Error: m.Error, Cut: m.Cut, Spent: m.Spent, Rating: m.Rating, Tokens: m.Tokens, MS: m.MS, N: 1, Of: 1, At: m.Created.Unix(), Ideas: m.Next, Used: toUsed(m.Used)}
	if !t.Mine {
		src := citable(before, m)
		if chat.CitesFiles(m.Text) || slices.ContainsFunc(m.Steps, func(s chat.Step) bool { return s.Kind == "text" && chat.CitesFiles(s.Text) }) {
			src = append(src, c.FilesFor(ctx, m.ConvID, before, m)...)
		}
		for _, s := range m.AllSteps() {
			t.Steps = append(t.Steps, toStep(ctx, c, s, src))
		}
	}
	placeTurn(&t, all, m)
	return t
}

// timesIn counts a word in a message as the page shows it, without the marks
// of its Markdown.
func timesIn(m chat.Message, word string) (n int) {
	if word == "" {
		return 0
	}
	if m.Role == "user" {
		return strings.Count(strings.ToLower(m.Text), word)
	}
	for _, s := range m.AllSteps() {
		if s.Kind == "text" {
			n += strings.Count(strings.ToLower(html.UnescapeString(tagRE.ReplaceAllString(strings.Join(chat.Blocks(s.Text, nil), ""), ""))), word)
		}
	}
	return n
}

func toUsed(u *chat.Used) *ChatUsed {
	if u == nil {
		return nil
	}
	out := &ChatUsed{About: u.About, Memories: u.Memories, Digest: u.Digest, Brief: u.Brief, Full: u.Full, Style: u.Style, Project: u.Project, Skills: u.Skills, Files: u.Files}
	for _, f := range u.Facts {
		out.Facts = append(out.Facts, ChatUsedFact(f))
	}
	return out
}

// placeTurn says which version of its turn a message is.
func placeTurn(t *ChatTurn, all []chat.Message, m chat.Message) {
	sib := chat.Siblings(all, m)
	i := slices.Index(sib, m.ID)
	t.N, t.Of = max(i, 0)+1, max(len(sib), 1)
	if i > 0 {
		t.Prev = sib[i-1]
	}
	if i >= 0 && i < len(sib)-1 {
		t.Next = sib[i+1]
	}
}

// sentWhole is how many messages a chat opens with. The page asks for older
// ones, sent as stubs, when they come near the screen.
const sentWhole = 12

func openThread(ctx context.Context, c *chat.Chat, id string) (ChatThread, error) {
	cv, err := c.Store.Conv(ctx, id)
	if err != nil {
		return ChatThread{}, chatErr(ctx, "open", err)
	}
	if err := openable(ctx, cv); err != nil {
		return ChatThread{}, err
	}
	all, err := c.Store.Messages(ctx, id)
	if err != nil {
		return ChatThread{}, chatErr(ctx, "messages", err)
	}
	if cv.Unread {
		_ = c.Store.MarkRead(ctx, id)
		cv.Unread = false
		c.Tell(chat.Event{Kind: "list"})
	}
	th := ChatThread{ChatItem: toItem(c, cv), Effort: cv.Effort, Skill: strings.Join(cv.Skills, ","), Style: cv.Style, Off: cv.OffTools, Temp: cv.Temporary, Turns: []ChatTurn{}}
	path := chat.Path(all, cv.Leaf)
	for i, m := range path {
		if i < len(path)-sentWhole {
			t := ChatTurn{ID: m.ID, Parent: m.Parent, Mine: m.Role == "user", Note: m.Note, Status: m.Status, Stub: max(1, len(m.Plain()))}
			placeTurn(&t, all, m)
			th.Turns = append(th.Turns, t)
			continue
		}
		if run := c.Running(id); run != nil && m.Status == "running" {
			m, _, _, _ = run.State() // newer than the last save
		}
		th.Turns = append(th.Turns, toTurn(ctx, c, all, path[:i], m))
	}
	if as, err := c.Store.Canvases(ctx, id); err == nil {
		for _, a := range as {
			th.Docs = append(th.Docs, toDocRef(a, 0))
		}
	}
	th.Canvas, _ = c.Store.OpenCanvas(ctx, id)
	qs, err := c.Store.Queue(ctx, id)
	for _, q := range qs {
		th.Queue = append(th.Queue, ChatWaiting{ID: q.ID, Note: q.Note, Text: q.Text, Quote: q.Quote, ChatWay: ChatWay(q.Way), Files: toFiles(c.Store.Files(ctx, q.Files))})
	}
	th.Draft = toUnsent(ctx, c, id)
	if s, ok := c.Store.SideOf(ctx, id); ok {
		if p, e := c.Store.Conv(ctx, s.Parent); e == nil {
			th.By = &ChatSide{ID: p.ID, Title: p.Title}
		}
	}
	return th, err
}

func toUnsent(ctx context.Context, c *chat.Chat, key string) ChatUnsent {
	d := c.Store.Draft(ctx, key)
	return ChatUnsent{Key: key, Text: d.Text, Quote: d.Quote, ChatWay: ChatWay(d.Way), Files: toFiles(c.Store.Files(ctx, d.Files))}
}

func validEffort(s string) string {
	if slices.Contains(chat.Efforts, s) {
		return s
	}
	return "medium"
}

// chatQuery and chatAction register a procedure behind the session check.
func chatQuery[In, Out any](q *rpc.QueryDef[In, Out], fn func(context.Context, *chat.Chat, In) (Out, error)) {
	rpc.Handle(API, q, func(ctx context.Context, in In) (Out, error) { return chatDo(ctx, q.Name(), in, fn) })
}

func chatAction[In, Out any](a *rpc.ActionDef[In, Out], fn func(context.Context, *chat.Chat, In) (Out, error)) {
	rpc.Handle(API, a, func(ctx context.Context, in In) (Out, error) { return chatDo(ctx, a.Name(), in, fn) })
}

func chatDo[In, Out any](ctx context.Context, name string, in In, fn func(context.Context, *chat.Chat, In) (Out, error)) (Out, error) {
	var zero Out
	c, err := chats(ctx)
	if err != nil {
		return zero, err
	}
	out, err := fn(ctx, c, in)
	if err != nil {
		return zero, chatErr(ctx, name, err)
	}
	for _, kind := range strings.Fields(touches[strings.TrimPrefix(name, "chat.")]) {
		c.Tell(chat.Event{Kind: kind})
	}
	return out, nil
}

// touches is what each action changes, for the other open pages.
var touches = map[string]string{
	"follow": "shelf", "send": "list", "retry": "list", "branch": "list shelf", "name": "list", "cut": "list shelf", "import": "list", "edit": "list shelf",
	"saveProject": "shelf", "saveSkill": "shelf", "saveSnippet": "shelf", "savePrefs": "shelf", "saveTask": "list shelf", "saveConnector": "shelf", "saveGoogle": "shelf", "googleOut": "shelf", "fixPaper": "shelf", "saveEntry": "shelf", "bookDo": "shelf", "addPeople": "shelf",
	"saveHouse": "shelf", "saveMind": "shelf", "learn": "shelf", "recap": "list", "connect": "shelf", "keepSource": "shelf", "takeSkill": "shelf", "importSkills": "shelf",
	"saveDoc": "shelf", "newDoc": "shelf", "note": "shelf", "share": "shelf", "unshare": "shelf", "bulk": "list shelf", "unlock": "list shelf",
}

var quietHours = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d-([01]\d|2[0-3]):[0-5]\d$`)

func need(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return rpc.Error(http.StatusUnprocessableEntity, "empty", field)
	}
	return nil
}

func init() {
	chatQuery(ChatList, func(ctx context.Context, c *chat.Chat, in ChatListIn) (ChatListed, error) {
		if in.Locked && !unlocks.open(ctx) {
			return ChatListed{}, errLocked
		}
		vs, more, err := c.Store.Convs(ctx, chat.Filter{Query: in.Q, Project: in.Project, Archived: in.Archived, Locked: in.Locked, Loose: in.Loose, Placed: in.Placed}, in.After, min(max(in.Limit, listPage), 5000))
		out := ChatListed{Items: []ChatItem{}, More: more}
		for _, v := range vs {
			out.Items = append(out.Items, toItem(c, v))
		}
		return out, err
	})
	chatQuery(ChatTurns, func(ctx context.Context, c *chat.Chat, in ChatTurnsIn) ([]ChatTurn, error) {
		cv, err := c.Store.Conv(ctx, in.Conv)
		if err == nil {
			err = openable(ctx, cv)
		}
		if err != nil {
			return nil, err
		}
		all, err := c.Store.Messages(ctx, in.Conv)
		out := []ChatTurn{}
		path := chat.Path(all, cv.Leaf)
		for i, m := range path {
			if slices.Contains(in.IDs, m.ID) && len(out) < 100 {
				out = append(out, toTurn(ctx, c, all, path[:i], m))
			}
		}
		return out, err
	})
	chatQuery(ChatOpen, func(ctx context.Context, c *chat.Chat, id string) (ChatThread, error) { return openThread(ctx, c, id) })
	chatQuery(ChatUp, func(ctx context.Context, c *chat.Chat, _ struct{}) (string, error) {
		if err := c.Model.Healthy(ctx); err != nil {
			return "Glimmer can't be reached. Check that the PC is on and the model is running.", nil
		}
		return "", nil
	})
	chatQuery(ChatShelf, shelf)
	chatQuery(ChatDoc, func(ctx context.Context, c *chat.Chat, in ChatDocIn) (ChatDocument, error) {
		a, err := c.Store.Canvas(ctx, in.ID)
		if err != nil {
			return ChatDocument{}, err
		}
		if err := openable(ctx, chat.Conv{Locked: a.Hidden}); err != nil {
			return ChatDocument{}, err
		}
		text, n, err := c.Store.CanvasContent(ctx, a.ID, in.N)
		if err != nil {
			return ChatDocument{}, err
		}
		d := ChatDocument{ChatDocRef: toDocRef(a, n), Of: a.Versions, Lang: a.Lang, Content: text, Carries: c.Carries(ctx, text), By: c.Store.LastEditor(a.ID), Sites: a.Sites}
		notes, err := c.Store.Comments(ctx, a.ID)
		if err != nil {
			return d, err
		}
		for _, n := range notes {
			d.Notes = append(d.Notes, ChatRemark{ID: n.ID, Mine: n.By == "owner", Quote: n.Quote, Text: n.Text, Done: n.Done, At: n.Created.Unix()})
		}
		if a.Kind == "html" {
			if data, err := chat.CanvasDataOf(text); err == nil && data != nil {
				d.Data, d.Anyone = true, data.Anyone()
			}
		}
		switch a.Kind {
		case "markdown":
			var src []chat.Source
			if all, err := c.Store.Messages(ctx, a.ConvID); err == nil {
				src = citable(all, chat.Message{})
				if chat.CitesFiles(text) {
					src = append(src, c.FilesFor(ctx, a.ConvID, all, chat.Message{})...)
				}
			}
			kept, _ := c.Store.CanvasSources(ctx, a.ID)
			src = append(kept, src...)
			d.Blocks = chat.Blocks(text, src)
			if p := chat.Parts(text); len(p) == len(d.Blocks) {
				d.Parts = p
			}
		case "code":
			d.Blocks = []string{chat.CodeHTML(a.Lang, text)}
		}
		return d, nil
	})

	chatAction(ChatSend, func(ctx context.Context, c *chat.Chat, in ChatSendIn) (string, error) {
		in.Text = strings.TrimSpace(in.Text)
		if len(in.Files) == 0 {
			if err := need("Write a message first.", in.Text); err != nil {
				return "", err
			}
		}
		cv := chat.Conv{ProjectID: in.Project, Temporary: in.Temp, Personal: in.Temp && in.Personal}
		if in.Conv != "" {
			var err error
			if cv, err = c.Store.Conv(ctx, in.Conv); err != nil {
				return "", err
			}
			if err = openable(ctx, cv); err != nil {
				return "", err
			}
		}
		if _, err := time.LoadLocation(in.TZ); err == nil && in.TZ != "" && in.TZ != c.Store.Setting(ctx, "tz") {
			_ = c.Store.SetSetting(ctx, "tz", in.TZ)
		}
		cv.Effort, cv.Style, cv.OffTools, cv.Skills = validEffort(in.Effort), in.Style, in.Off, ids(in.Skill)
		way := chat.Way(in.ChatWay)
		if way.Sites = chat.CleanSites(way.Sites); len(in.Sites) > 0 && len(way.Sites) == 0 {
			return "", rpc.Error(http.StatusUnprocessableEntity, "sites", "Write sites as they are in an address, such as nature.com.")
		}
		cv, err := c.Send(ctx, chat.Ask{Conv: cv, Parent: in.Parent, Hint: in.Hint, Text: in.Text, Quote: in.Quote, Files: in.Files, Way: way, Queue: in.Queue})
		return cv.ID, err
	})
	chatAction(ChatRetry, func(ctx context.Context, c *chat.Chat, in ChatRetryIn) (string, error) {
		if m, err := c.Store.Message(ctx, in.Reply); err != nil {
			return "", err
		} else if err := mayUse(ctx, c, m.ConvID); err != nil {
			return "", err
		}
		cv, err := c.Retry(ctx, in.Reply, chat.Conv{Effort: validEffort(in.Effort), Style: in.Style, OffTools: in.Off, Skills: ids(in.Skill)}, in.Hint)
		return cv.ID, err
	})
	chatQuery(ChatDraft, func(ctx context.Context, c *chat.Chat, key string) (ChatUnsent, error) {
		if key == "new" {
			if err := withShared(ctx, c.Store); err != nil {
				return ChatUnsent{}, err
			}
		}
		if err := mayUse(ctx, c, key); err != nil && !errors.Is(err, chat.ErrNotFound) { // or it hasn't begun
			return ChatUnsent{}, err
		}
		return toUnsent(ctx, c, key), nil
	})
	chatAction(ChatSaveDraft, func(ctx context.Context, c *chat.Chat, in ChatUnsent) (struct{}, error) {
		if len(in.Key) > 80 {
			return struct{}{}, chat.ErrNotFound
		}
		if err := mayUse(ctx, c, in.Key); err != nil && !errors.Is(err, chat.ErrNotFound) {
			return struct{}{}, err
		}
		d := chat.Draft{Text: clipText(in.Text, 200_000), Quote: in.Quote, Way: chat.Way(in.ChatWay)}
		for _, f := range in.Files {
			d.Files = append(d.Files, f.ID)
		}
		return struct{}{}, c.Store.SaveDraft(ctx, in.Key, d)
	})
	chatQuery(ChatPushKey, func(ctx context.Context, c *chat.Chat, _ struct{}) (string, error) { return c.PushKey(ctx) })
	chatAction(ChatPush, func(ctx context.Context, c *chat.Chat, in ChatPushIn) (struct{}, error) {
		if in.Off {
			return struct{}{}, c.Store.DeletePush(ctx, in.Endpoint)
		}
		if u, err := url.Parse(in.Endpoint); err != nil || u.Scheme != "https" {
			return struct{}{}, rpc.Error(http.StatusUnprocessableEntity, "bad_push", "This browser gave no address to send notifications to.")
		}
		b, _ := json.Marshal(push.PushSubscription{Endpoint: in.Endpoint, P256DH: in.P256DH, Auth: in.Auth})
		return struct{}{}, c.Store.AddPush(ctx, in.Endpoint, string(b))
	})
	chatAction(ChatBranch, func(ctx context.Context, c *chat.Chat, msg string) (string, error) {
		if m, err := c.Store.Message(ctx, msg); err != nil {
			return "", err
		} else if err := mayUse(ctx, c, m.ConvID); err != nil {
			return "", err
		}
		cv, err := c.Branch(ctx, msg)
		return cv.ID, err
	})
	chatAction(ChatNoted, func(ctx context.Context, c *chat.Chat, conv string) (int, error) {
		if err := mayUse(ctx, c, conv); err != nil {
			return 0, err
		}
		return c.Store.NotesFrom(ctx, conv), nil
	})
	chatAction(ChatName, func(ctx context.Context, c *chat.Chat, id string) (string, error) {
		if err := mayUse(ctx, c, id); err != nil {
			return "", err
		}
		t, err := c.NewName(ctx, id)
		if errors.Is(err, chat.ErrNothingToName) {
			return "", rpc.Error(http.StatusConflict, "empty", "There's nothing in this chat to name yet.")
		}
		if err != nil && !errors.Is(err, chat.ErrNotFound) {
			c.Log.WarnContext(ctx, "chat name", "err", err)
			return "", rpc.Error(http.StatusBadGateway, "model", "Glimmer couldn't think of a name just now. Try again in a moment.")
		}
		return t, err
	})
	chatAction(ChatPlace, func(ctx context.Context, c *chat.Chat, in ChatSpot) (string, error) {
		return c.Web.Town(ctx, in.Lat, in.Lon)
	})
	chatAction(ChatStop, func(_ context.Context, c *chat.Chat, id string) (struct{}, error) {
		c.Stop(id)
		return struct{}{}, nil
	})
	chatAction(ChatShow, func(ctx context.Context, c *chat.Chat, msg string) (ChatThread, error) {
		m, err := c.Store.Message(ctx, msg)
		if err != nil {
			return ChatThread{}, err
		}
		if err := mayUse(ctx, c, m.ConvID); err != nil {
			return ChatThread{}, err
		}
		if c.Running(m.ConvID) != nil {
			return ChatThread{}, chat.ErrBusy
		}
		all, err := c.Store.Messages(ctx, m.ConvID)
		if err != nil {
			return ChatThread{}, err
		}
		if err := c.Store.SetLeaf(ctx, m.ConvID, chat.Deepest(all, msg)); err != nil {
			return ChatThread{}, err
		}
		return openThread(ctx, c, m.ConvID)
	})
	chatQuery(ChatCutting, func(ctx context.Context, c *chat.Chat, in ChatCutIn) (ChatCutInfo, error) {
		if err := mayUse(ctx, c, in.Conv); err != nil {
			return ChatCutInfo{}, err
		}
		v, err := c.Store.Cutting(ctx, in.Conv, in.IDs)
		out := ChatCutInfo{Messages: v.Messages, Versions: v.Versions, Links: v.Links}
		for _, a := range v.Canvases {
			out.Canvases = append(out.Canvases, toDocRef(a, 0))
		}
		return out, err
	})
	chatAction(ChatCut, func(ctx context.Context, c *chat.Chat, in ChatCutIn) (ChatThread, error) {
		if err := mayUse(ctx, c, in.Conv); err != nil {
			return ChatThread{}, err
		}
		if len(in.IDs) > 0 {
			if err := c.CutMessages(ctx, in.Conv, in.IDs, in.Canvases); err != nil {
				return ChatThread{}, err
			}
			return openThread(ctx, c, in.Conv)
		}
		fate := chat.KeepCanvases
		if in.Canvases {
			fate = chat.DropCanvases
		}
		return ChatThread{Turns: []ChatTurn{}}, c.Delete(ctx, in.Conv, fate)
	})
	chatAction(ChatEdit, chatEdit)
	chatQuery(ChatIdeas, func(ctx context.Context, c *chat.Chat, _ struct{}) ([]string, error) { return c.Ideas(ctx), nil })
	chatQuery(ChatParts, func(ctx context.Context, c *chat.Chat, id string) ([]ChatPart, error) {
		out := []ChatPart{}
		cv, err := c.Store.Conv(ctx, id)
		if err == nil {
			err = openable(ctx, cv)
		}
		if err != nil {
			return out, err
		}
		all, err := c.Store.Messages(ctx, id)
		for _, m := range chat.Path(all, cv.Leaf) {
			if m.Role == "user" {
				out = append(out, ChatPart{ID: m.ID, Text: clipText(strings.Join(strings.Fields(m.Text), " "), 90)})
			}
		}
		return out, err
	})
	chatAction(ChatJoinPhotos, func(ctx context.Context, c *chat.Chat, ids []string) (ChatFile, error) {
		f, err := c.JoinPhotos(ctx, ids)
		if err != nil {
			return ChatFile{}, plainly(err)
		}
		return toFiles([]chat.File{f})[0], nil
	})
	chatAction(ChatUseCanvas, func(ctx context.Context, c *chat.Chat, id string) (ChatFile, error) {
		if err := mayShow(ctx, c, id); err != nil {
			return ChatFile{}, err
		}
		f, err := c.CanvasFile(ctx, id)
		return ChatFile{ID: f.ID, Name: f.Name, Size: f.Size}, err
	})
	chatAction(ChatUseChat, func(ctx context.Context, c *chat.Chat, id string) (ChatFile, error) {
		cv, err := c.Store.Conv(ctx, id)
		if err == nil {
			err = openable(ctx, cv)
		}
		if err != nil {
			return ChatFile{}, err
		}
		f, err := c.ChatFile(ctx, id)
		return ChatFile{ID: f.ID, Name: f.Name, Size: f.Size}, err
	})
	chatQuery(ChatWords, func(ctx context.Context, c *chat.Chat, in ChatWordIn) ([]ChatWordHit, error) {
		out := []ChatWordHit{}
		cv, err := c.Store.Conv(ctx, in.Conv)
		if err == nil {
			err = openable(ctx, cv)
		}
		if err != nil {
			return out, err
		}
		all, err := c.Store.Messages(ctx, in.Conv)
		for _, m := range chat.Path(all, cv.Leaf) {
			if n := timesIn(m, strings.ToLower(clipText(strings.TrimSpace(in.Text), 200))); n > 0 {
				out = append(out, ChatWordHit{ID: m.ID, N: n})
			}
		}
		return out, err
	})
	chatQuery(ChatFind, findAll)
	chatAction(ChatBulk, func(ctx context.Context, c *chat.Chat, in ChatBulkIn) (struct{}, error) {
		for _, id := range in.IDs {
			if err := mayUse(ctx, c, id); err != nil {
				if errors.Is(err, chat.ErrNotFound) {
					continue
				}
				return struct{}{}, err
			}
			var err error
			switch in.Do {
			case "delete":
				err = c.Delete(ctx, id, chat.KeepCanvases)
			case "archive", "unarchive":
				err = c.Store.Archive(ctx, id, in.Do == "archive")
			case "pin", "unpin":
				err = c.Store.Pin(ctx, id, in.Do == "pin")
			case "move":
				err = c.Store.Move(ctx, id, in.Value)
			case "read":
				err = c.Store.MarkRead(ctx, id)
			default:
				err = chat.ErrNotFound
			}
			if err != nil && !errors.Is(err, chat.ErrNotFound) {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	chatAction(ChatUnlock, func(ctx context.Context, c *chat.Chat, password string) (struct{}, error) {
		if password == "" {
			unlocks.set(ctx, false)
			return struct{}{}, nil
		}
		if err := blogBackend.store.Confirm(ctx, blogBackend.throttle, password); errors.Is(err, blog.ErrThrottled) {
			return struct{}{}, rpc.Error(http.StatusTooManyRequests, "throttled", "Too many wrong passwords. Wait a few minutes, then try again.")
		} else if err != nil {
			return struct{}{}, rpc.Error(http.StatusUnprocessableEntity, "wrong", "That isn't the password.")
		}
		unlocks.set(ctx, true)
		return struct{}{}, nil
	})
	chatAction(ChatStyleFrom, func(ctx context.Context, c *chat.Chat, sample string) (string, error) {
		if err := need("Paste some of the writing first.", sample); err != nil {
			return "", err
		}
		s, err := c.StyleFrom(ctx, sample)
		if err != nil || s == "" {
			return "", rpc.Error(http.StatusBadGateway, "model", "Glimmer couldn't describe it just now. Try again in a moment.")
		}
		return s, nil
	})
	shared := func(ctx context.Context, c *chat.Chat, s chat.Share, err error) (ChatShared, error) {
		if errors.Is(err, chat.ErrNotFound) {
			return ChatShared{}, nil
		} else if err != nil {
			return ChatShared{}, err
		}
		cv, err := c.Store.Conv(ctx, s.Ref)
		return ChatShared{Token: s.Token, Title: s.Title, At: s.Created.Unix(), Old: cv.Updated.After(s.Created)}, err
	}
	chatQuery(ChatShareOf, func(ctx context.Context, c *chat.Chat, id string) (ChatShared, error) {
		if err := mayUse(ctx, c, id); err != nil {
			return ChatShared{}, err
		}
		s, err := c.Store.ShareOf(ctx, id)
		return shared(ctx, c, s, err)
	})
	chatAction(ChatShare, func(ctx context.Context, c *chat.Chat, id string) (ChatShared, error) {
		if c.Store.Locked(ctx, id) {
			return ChatShared{}, rpc.Error(http.StatusConflict, "locked", "This chat is locked. Unlock it for good before you share it.")
		}
		s, err := c.ShareChat(ctx, id)
		return shared(ctx, c, s, err)
	})
	chatAction(ChatUnshare, func(ctx context.Context, c *chat.Chat, id string) (struct{}, error) {
		return struct{}{}, c.Store.StopSharing(ctx, id)
	})

	chatAction(ChatSaveProject, func(ctx context.Context, c *chat.Chat, in ChatProject) (string, error) {
		if err := need("A project needs a name.", in.Name); err != nil {
			return "", err
		}
		return c.Store.SaveProject(ctx, chat.Project{ID: in.ID, Name: clipText(strings.TrimSpace(in.Name), 80), Instructions: in.Instructions, About: clipText(in.About, 400), Icon: clipText(in.Icon, 4), Hue: clipText(in.Hue, 10), Alone: in.Alone})
	})
	chatAction(ChatSaveSkill, func(ctx context.Context, c *chat.Chat, in ChatSkill) (string, error) {
		if err := need("A skill needs a name.", in.Name); err != nil {
			return "", err
		}
		return c.Store.SaveSkill(ctx, chat.Skill{ID: in.ID, Name: clipText(strings.TrimSpace(in.Name), 80), About: in.About, Instructions: in.Instructions, Starters: in.Starters, Effort: in.Effort, OffTools: in.Off, Off: in.Asked})
	})
	chatAction(ChatSaveSnippet, func(ctx context.Context, c *chat.Chat, in ChatSnippet) (string, error) {
		if err := need("Write something first.", in.Text); err != nil {
			return "", err
		}
		if in.Kind == "memory" {
			return c.Store.SaveMemory(ctx, chat.Memory{ID: in.ID, Text: clipText(in.Text, 600), Project: in.Project}, "owner")
		}
		if err := need("It needs a name.", in.Name); err != nil {
			return "", err
		}
		v := chat.Snippet{ID: in.ID, Name: clipText(strings.TrimSpace(in.Name), 60), Text: in.Text}
		if in.Kind == "style" {
			return c.Store.SaveStyle(ctx, v)
		}
		return c.Store.SavePrompt(ctx, v)
	})
	chatAction(ChatSavePrefs, func(ctx context.Context, c *chat.Chat, e ChatPrefsEdit) (struct{}, error) {
		return struct{}{}, c.ChangePrefs(ctx, func(p *chat.Prefs) error {
			in := toPrefs(*p).with()
			in.take(e.Was, e.Now)
			v, err := fromPrefs(in)
			if err == nil {
				*p = v
			}
			return err
		})
	})
	chatAction(ChatSaveHouse, func(ctx context.Context, c *chat.Chat, in ChatHouse) (struct{}, error) {
		v := chat.House{Name: in.Name, Accent: in.Accent, Paper: in.Paper, Ink: in.Ink, Head: in.Head, Body: in.Body, Rules: in.Rules}
		if in.Logo != nil {
			v.Logo = in.Logo.ID
		}
		if in.Deck != nil {
			v.Deck = in.Deck.ID
		}
		if err := c.SetHouse(ctx, v); err != nil {
			return struct{}{}, rpc.Error(http.StatusUnprocessableEntity, "house", err.Error())
		}
		return struct{}{}, nil
	})
	chatAction(ChatSaveTask, func(ctx context.Context, c *chat.Chat, in ChatTask) (string, error) {
		if err := errors.Join(need("A task needs a name.", in.Title), need("Say what Glimmer should do.", in.Prompt)); err != nil {
			return "", rpc.Error(http.StatusUnprocessableEntity, "empty", "A task needs a name and something to do.")
		}
		s := chat.Schedule{ID: in.ID, Title: clipText(in.Title, 80), Prompt: in.Prompt, Every: in.Every, Minute: in.Minute, Weekday: in.Weekday, TZ: in.TZ, Enabled: in.On, ConvID: in.Conv, TaskOpts: chat.TaskOpts(in.ChatTaskOpts)}
		if old, err := c.Store.Schedule(ctx, in.ID); err == nil {
			s.Last, s.ConvID, s.Hook, s.Open = old.Last, old.ConvID, old.Hook, old.Open
			s.Conn, s.Thing, s.ThingName = old.Conn, old.Thing, old.ThingName
		}
		s, err := c.SetTask(ctx, s)
		if err == nil && in.Now {
			_, err = c.RunTask(ctx, s)
		}
		return s.ID, err
	})
	chatAction(ChatSaveConnector, saveConnector)
	chatAction(ChatSaveDoc, func(ctx context.Context, c *chat.Chat, in ChatSaveDocIn) (int, error) {
		a, err := c.Store.Canvas(ctx, in.ID)
		if err != nil {
			return 0, err
		}
		if err := openable(ctx, chat.Conv{Locked: a.Hidden}); err != nil {
			return 0, err
		}
		e := chat.CanvasEdit{ID: clipText(in.Once, 40), By: clipText(in.Edit, 40), Amend: in.Amend, Change: func(string) (string, error) { return in.Content, nil }}
		if in.N > 0 {
			e.Base = &in.Base
		}
		d, err := c.Store.EditCanvas(ctx, a, e)
		return d.N, err
	})
	chatAction(ChatNewDoc, func(ctx context.Context, c *chat.Chat, in ChatNewDocIn) (string, error) {
		if in.Conv != "" {
			if err := mayUse(ctx, c, in.Conv); err != nil {
				return "", err
			}
		}
		if in.From != "" {
			a, err := c.Store.Canvas(ctx, in.From)
			if err != nil {
				return "", err
			}
			if err := openable(ctx, chat.Conv{Locked: a.Hidden}); err != nil {
				return "", err
			}
			if in.Content, _, err = c.Store.CanvasContent(ctx, a.ID, 0); err != nil {
				return "", err
			}
			in.Title, in.Kind, in.Lang, in.Conv = a.Title+" (copy)", a.Kind, a.Lang, a.ConvID
		}
		if in.File != "" {
			f, err := c.Store.File(ctx, in.File)
			if err != nil {
				return "", err
			}
			o, err := c.Open(ctx, f)
			if err != nil {
				return "", err
			}
			in.Title, in.Kind, in.Lang, in.Content = strings.TrimSuffix(f.Name, path.Ext(f.Name)), o.Kind, o.Lang, o.Content
			if o.Before != "" || len(o.Remarks) > 0 {
				a, err := c.Store.OwnCanvas(ctx, in.Conv, in.Title, in.Kind, in.Lang, cmp.Or(o.Before, o.Content))
				if err == nil && o.Before != "" {
					_, _, err = c.Store.PutCanvas(ctx, a, o.Content, "")
				}
				for _, r := range o.Remarks {
					_, _ = c.Store.AddComment(ctx, a.ID, r)
				}
				return a.ID, err
			}
		}
		a, err := c.Store.OwnCanvas(ctx, in.Conv, in.Title, in.Kind, in.Lang, in.Content)
		return a.ID, err
	})
	chatAction(ChatNote, func(ctx context.Context, c *chat.Chat, in ChatNoteIn) (struct{}, error) {
		var err error
		switch in.Do {
		case "add":
			if err = mayShow(ctx, c, in.Canvas); err == nil {
				if err = need("Write the note first.", in.Text); err == nil {
					_, err = c.Store.AddComment(ctx, in.Canvas, chat.Comment{By: "owner", Quote: clipText(in.Quote, 500), Text: clipText(in.Text, 4000)})
				}
			}
		case "done", "open":
			err = c.Store.SettleComment(ctx, in.ID, in.Do == "done")
		default:
			err = c.Store.DeleteComment(ctx, in.ID)
		}
		return struct{}{}, err
	})
	chatAction(ChatRewrite, func(ctx context.Context, c *chat.Chat, in ChatRewriteIn) (struct{}, error) {
		if m, err := c.Store.Message(ctx, in.ID); err != nil {
			return struct{}{}, err
		} else if err := mayUse(ctx, c, m.ConvID); err != nil {
			return struct{}{}, err
		}
		err := c.Rewrite(ctx, in.ID, in.Old, in.New)
		if errors.Is(err, chat.ErrNotFound) {
			err = rpc.Error(http.StatusConflict, "changed", "That passage isn't in the reply any more, so nothing was changed.")
		}
		return struct{}{}, err
	})
	chatAction(ChatPreview, func(ctx context.Context, c *chat.Chat, in ChatNewDocIn) (string, error) {
		if len(in.Content) > 2<<20 {
			return "", rpc.Error(http.StatusRequestEntityTooLarge, "too_big", "That is too long to run here.")
		}
		return CanvasPath + "run/" + previews.add(in) + "/page", nil
	})
	chatQuery(ChatPeek, func(ctx context.Context, c *chat.Chat, id string) (ChatPeeked, error) {
		f, err := c.Store.File(ctx, id)
		if err != nil {
			return ChatPeeked{}, err
		}
		p, err := c.Peek(ctx, f)
		return ChatPeeked{Blocks: p.Blocks, Pages: p.Pages}, err
	})

	rpc.HandleUpload(API, ChatAttach, func(ctx context.Context, f rpc.UploadedFile) (ChatFile, error) {
		defer f.Body.Close()
		return chatDo(ctx, "attach", f, func(ctx context.Context, c *chat.Chat, f rpc.UploadedFile) (ChatFile, error) {
			data, err := io.ReadAll(io.LimitReader(f.Body, chat.MaxFile+1))
			if err != nil || len(data) > chat.MaxFile {
				return ChatFile{}, rpc.Error(http.StatusRequestEntityTooLarge, "too_big", "Files can be up to 50 MB.")
			}
			v, err := c.Attach(ctx, f.Filename, data)
			if err != nil {
				return ChatFile{}, err
			}
			// A file for a project or a skill goes on its shelf.
			if id := f.Fields["project"]; id != "" {
				err = c.Store.ProjectFile(ctx, id, v.ID, true)
			} else if id := f.Fields["skill"]; id != "" {
				err = c.Store.SkillFile(ctx, id, v.ID, true)
			}
			return ChatFile{ID: v.ID, Name: v.Name, Image: v.Image, Size: v.Size}, err
		})
	})
	rpc.HandleUpload(API, ChatImport, func(ctx context.Context, f rpc.UploadedFile) (int, error) {
		defer f.Body.Close()
		return chatDo(ctx, "import", f, func(ctx context.Context, c *chat.Chat, f rpc.UploadedFile) (int, error) {
			data, err := io.ReadAll(io.LimitReader(f.Body, 1<<30))
			if err != nil {
				return 0, err
			}
			return c.Import(ctx, data)
		})
	})
	rpc.HandleStream(API, ChatWatch, watchReply)
	rpc.HandleStream(API, ChatEvents, sendEvents)
}

// beat is how often a quiet stream sends something: Werks 1.19 cuts one over
// HTTP/2 that is silent for 15 seconds.
const beat = 6 * time.Second

func toEvent(v chat.Event) ChatEvent {
	return ChatEvent{Kind: v.Kind, Conv: v.Conv, Title: v.Title, Text: v.Text, Status: v.Status, Quiet: v.Quiet, Entry: v.Entry, Book: v.Book}
}

func sendEvents(ctx context.Context, _ struct{}, w *rpc.StreamWriter[ChatEvent]) error {
	c, err := chats(ctx)
	if err != nil {
		return err
	}
	events, stop := c.Listen()
	defer stop()
	for {
		e := ChatEvent{}
		select {
		case v := <-events:
			e = toEvent(v)
		case <-time.After(beat):
			if !stillIn(ctx) {
				return signedOut(ctx)
			}
		case <-ctx.Done():
			return ctx.Err()
		}
		if err := w.Send(e); err != nil {
			return err
		}
	}
}

func chatEdit(ctx context.Context, c *chat.Chat, in ChatEditIn) (struct{}, error) {
	var err error
	switch in.Do {
	case "unqueue":
		err = c.EditQueued(ctx, in.ID, "")
	case "requeue":
		if in.Value = strings.TrimSpace(in.Value); in.Value == "" {
			return struct{}{}, need("Write a message first.", "")
		}
		err = c.EditQueued(ctx, in.ID, in.Value)
	case "sendnow":
		err = c.SendNow(ctx, in.ID)
	case "steer":
		err = c.Steer(ctx, in.ID)
	case "hook":
		err = c.SetHook(ctx, in.ID, in.On)
	case "hookopen":
		err = c.SetHookOpen(ctx, in.ID, in.On)
	case "hurry":
		if err = mayUse(ctx, c, in.ID); err == nil {
			c.Hurry(in.ID)
		}
	case "rename":
		if err = mayUse(ctx, c, in.ID); err == nil {
			t := clipText(strings.Join(strings.Fields(in.Value), " "), 120)
			if err = need("A chat needs a name.", t); err == nil {
				err = c.Store.NameByOwner(ctx, in.ID, t)
			}
		}
	case "pin":
		if err = mayUse(ctx, c, in.ID); err == nil {
			err = c.Store.Pin(ctx, in.ID, in.On)
		}
	case "archive":
		if err = mayUse(ctx, c, in.ID); err == nil {
			err = c.Store.Archive(ctx, in.ID, in.On)
		}
	case "read":
		if err = mayUse(ctx, c, in.ID); err == nil {
			err = c.Store.MarkRead(ctx, in.ID)
		}
	case "keep": // a temporary chat
		if err = mayUse(ctx, c, in.ID); err == nil {
			err = c.Store.Keep(ctx, in.ID)
		}
	case "lock":
		if !in.On && !unlocks.open(ctx) {
			return struct{}{}, errLocked
		}
		if in.On {
			unlocks.set(ctx, false) // it closes now, not in ten minutes
		}
		err = c.Store.Lock(ctx, in.ID, in.On)
	case "unnote": // those of a chat go
		if err = mayUse(ctx, c, in.ID); err == nil {
			err = c.Store.DropNotes(ctx, in.ID)
		}
	case "note": // a passage, for the owner's notes
		if err = mayUse(ctx, c, in.ID); err == nil {
			_, err = c.Store.KeepNote(ctx, in.ID, in.Value)
		}
	case "pincanvas":
		if err = mayShow(ctx, c, in.ID); err == nil {
			err = c.Store.PinCanvas(ctx, in.ID, in.On)
		}
	case "pinproject":
		err = c.Store.ProjectFlag(ctx, in.ID, "pinned", in.On)
	case "archiveproject":
		err = c.Store.ProjectFlag(ctx, in.ID, "archived", in.On)
	case "move":
		if err = mayUse(ctx, c, in.ID); err == nil {
			err = c.Store.Move(ctx, in.ID, in.Value)
		}
	case "place": // among the pinned, in a project, or a project among the others
		err = c.Store.Place(ctx, in.ID, in.Value, in.By)
	case "unplace":
		err = c.Store.Unplace(ctx, in.ID)
	case "canvas": // what the chat has open beside it
		if err = mayUse(ctx, c, in.ID); err == nil {
			err = c.Store.SetOpenCanvas(ctx, in.ID, in.Value)
		}
	case "retitle":
		if err = mayShow(ctx, c, in.ID); err == nil {
			t := clipText(strings.Join(strings.Fields(in.Value), " "), 120)
			if err = need("A canvas needs a title.", t); err == nil {
				err = c.Store.RetitleCanvas(ctx, in.ID, t)
			}
		}
	case "access":
		if err = mayShow(ctx, c, in.ID); err == nil {
			err = c.Store.SetCanvasAccess(ctx, in.ID, in.Value)
		}
	case "sites": // that can show a canvas
		if err = mayShow(ctx, c, in.ID); err != nil {
			break
		}
		err = plainly(c.Store.SetCanvasSites(ctx, in.ID, in.Value))
	case "recall": // a memory as it was before a change
		n, _ := strconv.ParseInt(in.ID, 10, 64)
		err = plainly(c.Store.PutBackMemory(ctx, n))
	case "clear": // what the page in a canvas saved
		if err = mayShow(ctx, c, in.ID); err == nil {
			err = c.Store.ClearCanvas(ctx, in.ID)
		}
	case "rate":
		var m chat.Message
		if m, err = c.Store.Message(ctx, in.ID); err == nil && m.Status != "running" {
			if err = mayUse(ctx, c, m.ConvID); err == nil {
				m.Rating = map[string]int{"good": 1, "bad": -1}[in.Value]
				err = c.Store.Save(ctx, m)
			}
		}
	case "put": // a stored file, in a project or a skill
		if kind, of, _ := strings.Cut(in.Value, ":"); kind == "project" {
			err = c.Store.ProjectFile(ctx, of, in.ID, true)
		} else {
			err = c.Store.SkillFile(ctx, of, in.ID, true)
		}
	case "skill":
		var s chat.Skill
		if s, err = c.Store.Skill(ctx, in.ID); err == nil {
			s.Off = !in.On
			_, err = c.Store.SaveSkill(ctx, s)
		}
	case "rule": // the tool, a space, and what to do about it
		tool, rule, _ := strings.Cut(in.Value, " ")
		if !slices.Contains([]string{"", "allow", "ask", "never"}, rule) {
			return struct{}{}, chat.ErrNotFound
		}
		err = c.Store.SetRule(ctx, in.ID, tool, rule)
	case "remove":
		s := c.Store
		switch kind, of, _ := strings.Cut(in.Value, ":"); kind {
		case "project":
			err = s.DeleteProject(ctx, in.ID)
		case "skill":
			err = s.DeleteSkill(ctx, in.ID)
		case "style":
			err = s.DeleteStyle(ctx, in.ID)
		case "prompt":
			err = s.DeletePrompt(ctx, in.ID)
		case "memory":
			err = s.DeleteMemory(ctx, in.ID, "owner")
		case "task":
			err = s.DeleteSchedule(ctx, in.ID)
		case "connector":
			err = s.DeleteConnector(ctx, in.ID)
		case "share":
			err = s.DeleteShare(ctx, in.ID)
		case "canvas":
			if err = mayShow(ctx, c, in.ID); err == nil {
				err = s.DeleteCanvas(ctx, in.ID)
			}
		case "file":
			err = s.DeleteFile(ctx, in.ID)
		case "projectfile":
			err = s.ProjectFile(ctx, of, in.ID, false)
		case "skillfile":
			err = s.SkillFile(ctx, of, in.ID, false)
		default:
			err = chat.ErrNotFound
		}
	default:
		err = chat.ErrNotFound
	}
	return struct{}{}, err
}

func toPrefs(p chat.Prefs) ChatPrefs {
	return ChatPrefs{About: p.About, Respond: p.Respond, Memory: p.Memory, Nick: p.Nick, Work: p.Work, Tone: p.Tone, Warm: p.Warm, Eager: p.Eager, Lists: p.Lists, Emoji: p.Emoji, NoIdeas: p.NoIdeas, NoNotes: p.NoDigest, NoRecap: p.NoRecap, Shut: p.Lockdown, Quiet: p.Quiet, Place: p.Place, Look: p.Look}
}

func fromPrefs(in ChatPrefs) (chat.Prefs, error) {
	if in.Quiet != "" && !quietHours.MatchString(in.Quiet) {
		return chat.Prefs{}, rpc.Error(http.StatusUnprocessableEntity, "bad_time", "Write both times as hours and minutes, such as 22:00 and 07:00.")
	}
	side := func(n int) int { return min(max(n, -1), 1) }
	look := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(in.Look)) {
		v, most := in.Look[k], 4000
		if k == "sites" { // one for every site that Glimmer may always open
			most = 100_000
		}
		if len(v) >= most {
			return chat.Prefs{}, rpc.Error(http.StatusUnprocessableEntity, "too_long", "That is too much to save.")
		}
		if v != "" && len(k) < 20 && len(look) < 60 {
			look[k] = v
		}
	}
	return chat.Prefs{NoDigest: in.NoNotes, NoRecap: in.NoRecap, Lockdown: in.Shut, Quiet: in.Quiet, About: clipText(in.About, 8000), Respond: clipText(in.Respond, 8000), Memory: in.Memory,
		Nick: clipText(in.Nick, 60), Work: clipText(in.Work, 200), Tone: in.Tone, Warm: side(in.Warm), Eager: side(in.Eager), Lists: side(in.Lists), Emoji: side(in.Emoji), NoIdeas: in.NoIdeas, Place: clipText(strings.Join(strings.Fields(in.Place), " "), 120), Look: look}, nil
}

func shelf(ctx context.Context, c *chat.Chat, _ struct{}) (ChatLibrary, error) {
	l := ChatLibrary{Projects: []ChatProject{}, Skills: []ChatSkill{}, Styles: []ChatSnippet{}, Prompts: []ChatSnippet{}, Memories: []ChatSnippet{}, Tasks: []ChatTask{},
		Connectors: []ChatConnector{}, Docs: []ChatDocRef{}, Shares: []ChatShared{}, Tools: []ChatToolInfo{}, Days: []ChatDay{},
		Prefs:  toPrefs(c.Prefs(ctx)),
		Search: c.Web.BraveKey != "", Model: c.Model.Model, Locked: c.Store.LockedCount(ctx), Unlocked: unlocks.open(ctx)}
	if c.Speech != nil {
		st := c.Speech.State()
		l.Speech = ChatSpeech{Has: true, On: st.On, Voices: st.Voices, Langs: st.Langs}
	}
	g := c.GoogleState(ctx)
	l.Google, l.Papers = ChatGoogle(g), c.Library != nil
	s := c.Store
	l.Decks, _ = c.StudyDue(ctx)
	l.Book = c.Store.BookState(ctx)
	if v, ok := chat.HouseStyle(); ok {
		l.House = ChatHouse{Name: v.Name, Accent: "#" + strings.ToLower(v.Accent), Paper: "#" + strings.ToLower(v.Paper), Ink: "#" + strings.ToLower(v.Ink), Head: v.Head, Body: v.Body, Rules: v.Rules}
		if f, err := s.File(ctx, v.Logo); err == nil && v.Logo != "" {
			l.House.Logo = &toFiles([]chat.File{f})[0]
		}
		if f, err := s.File(ctx, v.Deck); err == nil && v.Deck != "" {
			l.House.Deck = &toFiles([]chat.File{f})[0]
		}
	}
	ps, err := s.Projects(ctx)
	for _, v := range ps {
		full, _ := s.Project(ctx, v.ID)
		l.Projects = append(l.Projects, ChatProject{ID: v.ID, Name: v.Name, Instructions: v.Instructions, Chats: v.Chats, Files: toFiles(full.Files), About: v.About, Icon: v.Icon, Hue: v.Hue, Pinned: v.Pinned, Archived: v.Archived, Alone: v.Alone})
	}
	sk, e := s.Skills(ctx)
	err = errors.Join(err, e)
	for _, v := range sk {
		full, _ := s.Skill(ctx, v.ID)
		l.Skills = append(l.Skills, ChatSkill{ID: v.ID, Name: v.Name, About: v.About, Instructions: v.Instructions, Starters: v.Starters, Files: toFiles(full.Files), Effort: v.Effort, Off: v.OffTools, Asked: v.Off})
	}
	st, e := s.Styles(ctx)
	err = errors.Join(err, e)
	for _, v := range st {
		l.Styles = append(l.Styles, ChatSnippet{Kind: "style", ID: v.ID, Name: v.Name, Text: v.Text})
	}
	pr, e := s.Prompts(ctx)
	err = errors.Join(err, e)
	for _, v := range pr {
		l.Prompts = append(l.Prompts, ChatSnippet{Kind: "prompt", ID: v.ID, Name: v.Name, Text: v.Text})
	}
	me, e := s.Memories(ctx)
	err = errors.Join(err, e)
	for _, v := range me {
		l.Memories = append(l.Memories, ChatSnippet{Kind: "memory", ID: v.ID, Text: v.Text, Project: v.Project})
	}
	ta, e := s.Schedules(ctx)
	err = errors.Join(err, e)
	for _, v := range ta {
		if !l.Unlocked && s.Locked(ctx, v.ConvID) {
			continue
		}
		l.Tasks = append(l.Tasks, ChatTask{ID: v.ID, Title: v.Title, Prompt: v.Prompt, Every: v.Every, Minute: v.Minute, Weekday: v.Weekday, TZ: v.TZ, On: v.Enabled, Conv: v.ConvID, Next: max(v.Next.Unix(), 0), When: v.When(), Trouble: c.Following(ctx, v), ChatTaskOpts: ChatTaskOpts(v.TaskOpts)})
	}
	co, e := s.Connectors(ctx)
	err = errors.Join(err, e)
	for _, v := range co {
		k := toConnector(v)
		for _, o := range v.Skills {
			it := ChatConnSkill{Name: o.Name, About: o.About, URI: o.URI}
			for _, have := range sk {
				if have.From.Conn == v.ID && have.From.URI == o.URI {
					if it.Have = "yes"; have.From.Mark != o.Mark {
						it.Have = "old"
					}
				}
			}
			k.Skills = append(k.Skills, it)
		}
		l.Connectors = append(l.Connectors, k)
	}
	do, e := s.Canvases(ctx, "")
	err = errors.Join(err, e)
	for _, v := range do {
		if !v.Hidden || l.Unlocked {
			l.Docs = append(l.Docs, toDocRef(v, 0))
		}
	}
	sh, e := s.Shares(ctx)
	err = errors.Join(err, e)
	for _, v := range sh {
		l.Shares = append(l.Shares, ChatShared{Token: v.Token, Title: v.Title, At: v.Created.Unix()})
	}
	da, e := s.Days(ctx)
	err = errors.Join(err, e)
	for _, v := range da {
		l.Days = append(l.Days, ChatDay{Day: v.Day, Runs: v.Runs, Read: v.Prompt, Wrote: v.Output, Millis: v.MS})
	}
	for _, t := range chat.ToolNames {
		if (t.Name != "web_search" || l.Search) && (t.Name != "library" || l.Papers) {
			l.Tools = append(l.Tools, ChatToolInfo{Name: t.Name, Label: t.Label, About: t.About})
		}
	}
	for _, v := range l.Connectors {
		if v.On {
			l.Tools = append(l.Tools, ChatToolInfo{Name: "mcp:" + v.Name, Label: v.Name, About: "A connector you added"})
		}
	}
	return l, err
}

// watchReply sends a running reply's changes, and the finished turn last.
func watchReply(ctx context.Context, id string, w *rpc.StreamWriter[ChatPatch]) error {
	c, err := chats(ctx)
	if err != nil {
		return err
	}
	run := c.Running(id)
	if run == nil || c.Store.Locked(ctx, id) && !unlocks.open(ctx) {
		return nil
	}
	defer run.Watched()()
	events, stop := c.Listen()
	defer stop()
	all, err := c.Store.Messages(ctx, id)
	if err != nil {
		return err
	}
	first, _, _, _ := run.State()
	before := chat.Path(all, first.Parent)
	type sent struct {
		blocks []string
		think  int
		files  bool
		tool   *chat.Call
		draft  string      // the text of a call being written
		about  ChatWriting // and what it is
	}
	var have []sent
	var reach []chat.Source // the files it can cite, as they were at a step
	reached := -1
	wait := func(change <-chan struct{}) error {
		for {
			select {
			case <-change:
				return nil
			case v := <-events:
				e := toEvent(v)
				if err := w.Send(ChatPatch{Step: -1, Event: &e}); err != nil {
					return err
				}
			case <-time.After(beat):
				if !stillIn(ctx) {
					return signedOut(ctx)
				}
				if err := w.Send(ChatPatch{Step: -1}); err != nil {
					return err
				}
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	for {
		m, title, change, done := run.State()
		if done || m.Status != "running" {
			if all, err = c.Store.Messages(ctx, id); err != nil {
				return err
			}
			t := toTurn(ctx, c, all, before, m)
			if err := w.Send(ChatPatch{Done: &t, Title: title}); err != nil || done {
				return err
			}
			if err := wait(change); err != nil { // the title is still being thought of
				return err
			}
			continue
		}
		src := citable(before, m)
		// Every step before the last one sent is finished.
		for i := max(0, len(have)-1); i < len(m.Steps); i++ {
			if i == len(have) {
				have = append(have, sent{})
			}
			s, h := m.Steps[i], &have[i]
			p := ChatPatch{Step: i, Kind: s.Kind, MS: s.MS}
			switch s.Kind {
			case "think":
				p.Think, h.think = s.Text[h.think:], len(s.Text)
				if p.Think == "" {
					continue
				}
			case "text":
				// Only the blocks that changed are sent; the ones above stay.
				if chat.CitesFiles(s.Text) {
					if reached != len(m.Steps) {
						reach, reached = c.FilesFor(ctx, id, before, m), len(m.Steps)
					}
					src = append(slices.Clip(src), reach...)
				}
				blocks := chat.Blocks(s.Text, src)
				for p.From < len(h.blocks) && p.From < len(blocks) && h.blocks[p.From] == blocks[p.From] {
					p.From++
				}
				if p.From == len(blocks) && len(blocks) == len(h.blocks) {
					continue
				}
				p.Blocks, h.blocks = blocks[p.From:], blocks
			case "note", "said":
				if p.Think, h.think = s.Text[h.think:], len(s.Text); p.Think == "" && (len(s.Files) == 0 || h.files) {
					continue
				}
				if !h.files {
					p.Files, h.files = toFiles(c.Store.Files(ctx, s.Files)), true
				}
			case "tool":
				if h.tool == s.Tool {
					continue
				}
				if s.Tool.Status == "writing" {
					about, text := writing(s.Tool)
					if h.tool != nil && about == h.about && strings.HasPrefix(text, h.draft) {
						p.Add = text[len(h.draft):]
					} else {
						p.Draft, p.Add = &about, text
					}
					h.tool, h.about, h.draft = s.Tool, about, text
					break
				}
				h.tool, p.Tool = s.Tool, toTool(ctx, c, s.Tool)
			}
			if err := w.Send(p); err != nil {
				return err
			}
		}
		// Tokens arrive faster than a screen can use them.
		select {
		case <-time.After(60 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
		if err := wait(change); err != nil {
			return err
		}
	}
}

var inlineArg = regexp.MustCompile(`"inline"\s*:\s*true`)

// writing is what there is of a tool call that the model is still writing:
// the document or the code in it, and what it is.
func writing(t *chat.Call) (about ChatWriting, text string) {
	args := chat.Partial(t.Args)
	switch t.Name {
	case "write_document":
		if args["kind"] == "" || args["content"] == "" {
			return ChatWriting{Title: args["title"]}, "" // its kind comes before its content
		}
		return ChatWriting{Title: args["title"], Kind: args["kind"], Inline: inlineArg.MatchString(t.Args)}, args["content"]
	case "show_app":
		return ChatWriting{Title: args["title"], Kind: "html", Inline: true}, args["html"]
	case "run_code":
		return ChatWriting{Kind: "run"}, args["code"]
	}
	return ChatWriting{}, ""
}
