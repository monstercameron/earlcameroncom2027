//go:build !js || !wasm

package ui

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/cards"
	"github.com/monstercameron/earlcameroncom2027/chat"
)

// The procedures in chatapi_more.go.

func init() {
	chatAction(ChatAnswer, func(_ context.Context, c *chat.Chat, in ChatAnswerIn) (struct{}, error) {
		return struct{}{}, c.Answer(in.Conv, in.Call, in.Value)
	})

	chatQuery(ChatLogins, func(ctx context.Context, _ *chat.Chat, _ struct{}) ([]ChatLogin, error) {
		l, err := blogBackend.store.Logins(ctx, sessionOf(ctx).token)
		out := []ChatLogin{}
		for _, v := range l {
			out = append(out, ChatLogin{ID: v.ID, Name: browserName(v.Agent), Since: v.Created.Unix(), Seen: v.Seen.Unix(), Mine: v.Mine})
		}
		return out, err
	})
	chatQuery(ChatTries, func(ctx context.Context, _ *chat.Chat, _ struct{}) ([]ChatTry, error) {
		l, err := blogBackend.store.Tries(ctx)
		out := []ChatTry{}
		for _, v := range l {
			out = append(out, ChatTry{At: v.At.Unix(), OK: v.OK, Name: browserName(v.Agent)})
		}
		return out, err
	})
	chatAction(ChatLogout, func(ctx context.Context, _ *chat.Chat, id string) (struct{}, error) {
		return struct{}{}, blogBackend.store.EndLogin(ctx, id, sessionOf(ctx).token)
	})

	mind := func(ctx context.Context, c *chat.Chat, project string) (ChatMemory, error) {
		d := c.Store.Digest(ctx, project)
		out := ChatMemory{Notes: d.Text, Owner: d.Owner, Facts: []ChatSnippet{}, Log: []ChatMemoryChange{}}
		if !d.At.IsZero() {
			out.At = d.At.Unix()
		}
		facts, err := c.Store.MemoriesIn(ctx, project)
		for _, m := range facts {
			out.Facts = append(out.Facts, ChatSnippet{Kind: "memory", ID: m.ID, Text: m.Text, Project: m.Project})
		}
		log, e := c.Store.MemoryLog(ctx)
		for _, m := range log {
			if m.Project == project {
				out.Log = append(out.Log, ChatMemoryChange{ID: m.ID, What: m.What, Was: m.Was, Text: m.Text, Mine: m.By == "owner", At: m.At.Unix()})
			}
		}
		return out, errors.Join(err, e)
	}
	chatQuery(ChatMind, mind)
	chatAction(ChatSaveMind, func(ctx context.Context, c *chat.Chat, in ChatMindIn) (ChatMemory, error) {
		if in.Write {
			if _, err := c.WriteDigest(ctx, in.Project); errors.Is(err, chat.ErrFewChats) {
				return ChatMemory{}, err
			} else if err != nil {
				c.Log.WarnContext(ctx, "chat notes", "err", err)
				return ChatMemory{}, rpc.Error(http.StatusBadGateway, "model", "Glimmer couldn't write its notes just now. Try again in a moment.")
			}
			return mind(ctx, c, in.Project)
		}
		if err := c.Store.SaveDigest(ctx, in.Project, chat.Digest{Text: clipText(strings.TrimSpace(in.Text), 12_000), At: time.Now(), Owner: true}); err != nil {
			return ChatMemory{}, err
		}
		return mind(ctx, c, in.Project)
	})
	chatAction(ChatLearn, func(ctx context.Context, c *chat.Chat, in ChatMindIn) (int, error) {
		return c.ImportMemories(ctx, clipText(in.Text, 400_000), in.Project)
	})
	chatAction(ChatRecap, func(ctx context.Context, c *chat.Chat, _ struct{}) (string, error) {
		now := time.Now()
		if loc, err := time.LoadLocation(c.Store.Setting(ctx, "tz")); err == nil {
			now = now.In(loc)
		}
		cv, err := c.Recap(ctx, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()))
		return cv.ID, err
	})

	chatQuery(ChatSides, func(ctx context.Context, c *chat.Chat, batch string) ([]ChatSide, error) {
		l, err := c.Store.Sides(ctx, batch)
		out := []ChatSide{}
		for _, s := range l {
			v := ChatSide{ID: s.Conv, Title: s.Title, Status: s.Status}
			if cv, err := c.Store.Conv(ctx, s.Conv); err == nil {
				if v.Title = cv.Title; openable(ctx, cv) != nil {
					continue
				}
			}
			if m, err := c.Store.Message(ctx, s.Msg); s.Msg != "" && err == nil {
				if v.Note = cutRunes(strings.Join(strings.Fields(chat.PlainText(m.Plain())), " "), 200); s.Status == "failed" && m.Error != "" {
					v.Note = m.Error
				}
			}
			out = append(out, v)
		}
		return out, err
	})
	chatAction(ChatStopSides, func(ctx context.Context, c *chat.Chat, batch string) (struct{}, error) {
		c.StopSides(ctx, batch)
		return struct{}{}, nil
	})
	chatQuery(ChatStudies, func(ctx context.Context, c *chat.Chat, _ struct{}) ([]ChatStudy, error) {
		get := c.Store.OpenStudies
		if unlocks.open(ctx) {
			get = c.Store.Studies
		}
		l, err := get(ctx)
		out := []ChatStudy{}
		for _, v := range l {
			out = append(out, toStudy(v))
		}
		return out, err
	})
	chatAction(ChatMarkCard, func(ctx context.Context, c *chat.Chat, in ChatMarkIn) (ChatStudy, error) {
		v, fresh, err := c.Learn(ctx, in.Title, in.Conv, in.Cards, in.Fronts, in.Knew)
		if err == nil && fresh {
			c.Tell(chat.Event{Kind: "shelf"})
		}
		if !unlocks.open(ctx) {
			v, _ = c.Store.OpenStudy(ctx, v)
		}
		out := toStudy(v)
		out.New = fresh
		return out, err
	})
	chatAction(ChatStudyFix, func(ctx context.Context, c *chat.Chat, in ChatStudyFixIn) (struct{}, error) {
		var err error
		switch {
		case in.To != nil:
			err = c.ChangeCard(ctx, in.Deck, in.Front, *in.To)
		case in.Front != "":
			err = c.ChangeCard(ctx, in.Deck, in.Front, cards.Flash{})
		default:
			err = c.DropStudy(ctx, in.Deck, unlocks.open(ctx))
			c.Tell(chat.Event{Kind: "shelf"})
		}
		if err != nil && !errors.Is(err, chat.ErrNotFound) {
			err = rpc.Error(http.StatusUnprocessableEntity, "card", err.Error())
		}
		return struct{}{}, err
	})
	chatQuery(ChatRuns, func(ctx context.Context, c *chat.Chat, task string) ([]ChatTaskRun, error) {
		rs, err := c.Store.TaskRuns(ctx, task)
		out, open := []ChatTaskRun{}, unlocks.open(ctx)
		for _, r := range rs {
			if r.Note != "" && !open && c.Store.Locked(ctx, r.Conv) {
				r.Note = "Its chat is locked."
			}
			out = append(out, ChatTaskRun{ID: r.ID, Conv: r.Conv, Msg: r.Msg, Status: r.Status, Note: r.Note, At: r.At.Unix()})
		}
		return out, err
	})

	chatAction(ChatConnect, func(ctx context.Context, c *chat.Chat, id string) (ChatConnected, error) {
		return lookOver(ctx, c, id), nil
	})
	chatAction(ChatSignIn, func(ctx context.Context, c *chat.Chat, in ChatSignInIn) (string, error) {
		u, err := url.Parse(in.Origin)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
			return "", chat.ErrNotFound
		}
		page, err := c.SignInConnector(ctx, in.ID, u.Scheme+"://"+u.Host+"/chat/oauth")
		if p, e := url.Parse(page); err == nil && page != "" && (e != nil || p.Scheme != "https" && p.Scheme != "http") {
			return "", rpc.Error(http.StatusBadGateway, "connector", "This connector's sign-in page has an address that can't be opened.")
		}
		return page, err
	})
	chatAction(ChatInterpret, func(ctx context.Context, c *chat.Chat, in ChatInterpretIn) (string, error) {
		return c.Interpret(ctx, cutRunes(in.Text, 4000), cutRunes(in.From, 40), cutRunes(in.To, 40))
	})
	chatAction(ChatComplete, func(ctx context.Context, c *chat.Chat, in ChatTyped) (string, error) {
		if in.Conv != "" {
			cv, err := c.Store.Conv(ctx, in.Conv)
			if err == nil {
				err = openable(ctx, cv)
			}
			if err != nil {
				return "", err
			}
		}
		return c.Complete(ctx, in.Conv, cutRunes(in.Text, 1000))
	})
	chatAction(ChatConnPrompt, func(ctx context.Context, c *chat.Chat, in ChatConnAsk) (string, error) {
		return c.ConnectorPrompt(ctx, in.ID, in.Name, in.Args)
	})
	chatAction(ChatFollow, func(ctx context.Context, c *chat.Chat, in ChatFollowIn) (struct{}, error) {
		if len(in.URI) > 2000 {
			return struct{}{}, rpc.Error(http.StatusUnprocessableEntity, "long", "That address is too long.")
		}
		return struct{}{}, c.Follow(ctx, in.Task, in.Conn, in.URI, in.Name)
	})
	chatQuery(ChatConnItems, func(ctx context.Context, c *chat.Chat, id string) ([]ChatConnItem, error) {
		l, err := c.ConnectorItems(ctx, id)
		out := []ChatConnItem{}
		for _, v := range l {
			out = append(out, ChatConnItem{URI: v.URI, Name: v.Name, About: v.About, Size: v.Size})
		}
		return out, err
	})
	chatAction(ChatTakeSkill, func(ctx context.Context, c *chat.Chat, in ChatSkillAsk) (ChatSkillSeen, error) {
		v, id, err := c.ConnectorSkill(ctx, in.Conn, in.URI, in.Mark)
		return ChatSkillSeen{Name: v.Name, Text: clipText(v.Text, 200_000), Files: v.Paths, Size: v.Size, Mark: v.Mark, ID: id}, err
	})
	chatAction(ChatConnFile, func(ctx context.Context, c *chat.Chat, in ChatConnAsk) (ChatFile, error) {
		f, err := c.ConnectorFile(ctx, in.ID, in.URI, in.Name)
		return ChatFile{ID: f.ID, Name: f.Name, Image: f.Image, Size: f.Size}, err
	})

	chatQuery(ChatStored, func(ctx context.Context, c *chat.Chat, in ChatStoredIn) (ChatStoredList, error) {
		l, more, err := c.Store.Library(ctx, in.Q, in.After)
		out := ChatStoredList{Items: []ChatStoredFile{}, More: more}
		out.Files, out.Bytes, out.DB = c.Store.Storage(ctx)
		for _, f := range l {
			v := ChatStoredFile{ChatFile: ChatFile{ID: f.ID, Name: f.Name, Image: f.Image, Size: f.Size}, At: f.Created.Unix()}
			for _, u := range f.Uses {
				v.Uses = append(v.Uses, ChatFileUse(u))
			}
			out.Items = append(out.Items, v)
		}
		return out, err
	})
	chatAction(ChatKeepSource, func(ctx context.Context, c *chat.Chat, in ChatSourceIn) (ChatFile, error) {
		if in.URL != "" || in.Again != "" {
			var f chat.File
			var err error
			switch {
			case in.Again != "":
				f, err = c.Refresh(ctx, in.Project, in.Again)
			case in.Repo:
				f, err = c.AddRepo(ctx, in.Project, in.URL)
			default:
				f, err = c.SaveLink(ctx, in.Project, in.URL)
			}
			return ChatFile{ID: f.ID, Name: f.Name, Size: f.Size, From: f.Origin}, plainly(err)
		}
		if err := need("Write or paste some text first.", in.Text); err != nil {
			return ChatFile{}, err
		}
		f, err := c.SaveAsSource(ctx, in.Project, in.Name, clipText(in.Text, 2_000_000))
		return ChatFile{ID: f.ID, Name: f.Name, Size: f.Size}, err
	})
	rpc.HandleUpload(API, ChatSkillsFrom, func(ctx context.Context, f rpc.UploadedFile) ([]string, error) {
		defer f.Body.Close()
		return chatDo(ctx, "importSkills", f, func(ctx context.Context, c *chat.Chat, f rpc.UploadedFile) ([]string, error) {
			data, err := io.ReadAll(io.LimitReader(f.Body, 50<<20))
			if err != nil {
				return nil, err
			}
			return c.ImportSkills(ctx, data)
		})
	})
	chatQuery(ChatCited, func(ctx context.Context, c *chat.Chat, in ChatPlaceIn) (ChatPlaced, error) {
		f, err := c.Store.File(ctx, in.File)
		if err != nil {
			return ChatPlaced{}, err
		}
		return ChatPlaced(chat.PlaceIn(f, in.Page, clipText(in.Said, 1000))), nil
	})
	chatQuery(ChatLink, func(ctx context.Context, c *chat.Chat, link string) (ChatLinked, error) {
		return linked.look(ctx, c, link)
	})
}

func toConnector(v chat.Connector) ChatConnector {
	out := ChatConnector{ID: v.ID, Name: v.Name, URL: v.URL, On: v.Enabled, HasAuth: v.Auth != "", Data: v.Data, Signed: v.SignIn != nil && v.SignIn.Token != nil}
	if v.SignIn != nil {
		out.Client = v.SignIn.ClientID
	}
	for k := range v.Headers { // what they hold stays on the server
		if out.Headers == nil {
			out.Headers = map[string]string{}
		}
		out.Headers[k] = ""
	}
	for _, t := range v.Tools {
		out.Tools = append(out.Tools, ChatConnTool{Name: t.Name, Title: t.Title, About: t.About, Reads: t.Reads, Rule: v.Rule(t.Name, t.Reads)})
	}
	for _, p := range v.Prompts {
		out.Prompts = append(out.Prompts, ChatConnPromptInfo(p))
	}
	return out
}

func saveConnector(ctx context.Context, c *chat.Chat, in ChatConnector) (ChatConnected, error) {
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.TrimSpace(in.Name) == "" {
		return ChatConnected{}, rpc.Error(http.StatusUnprocessableEntity, "bad_url", "A connector needs a name and a web address, such as https://example.com/mcp.")
	}
	v := chat.Connector{ID: in.ID}
	if in.ID != "" {
		if v, err = c.Store.Connector(ctx, in.ID); err != nil {
			return ChatConnected{}, err
		}
	}
	if v.URL != "" && v.URL != u.String() { // what was given to one server isn't for another
		v.Auth, v.ConnOpts = "", chat.ConnOpts{}
	}
	v.Name, v.URL, v.Enabled = clipText(strings.TrimSpace(in.Name), 40), u.String(), in.On
	if a := strings.TrimSpace(in.Auth); a != "" {
		if !strings.Contains(a, " ") {
			a = "Bearer " + a
		}
		v.Auth = a
	}
	was := v.Headers
	v.Headers = nil
	for k, val := range in.Headers {
		k = textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(k))
		if val = strings.TrimSpace(val); val == "" {
			val = was[k]
		}
		if k == "" || strings.ContainsAny(k, " :\r\n") || val == "" || strings.ContainsAny(val, "\r\n") || slices.Contains([]string{"Host", "Content-Length", "Transfer-Encoding", "Connection"}, k) {
			return ChatConnected{}, rpc.Error(http.StatusUnprocessableEntity, "bad_header", "Write each header on its own line, as Name: value.")
		}
		if v.Headers == nil {
			v.Headers = map[string]string{}
		}
		v.Headers[k] = val
	}
	if id := strings.TrimSpace(in.Client); id != "" && (v.SignIn == nil || v.SignIn.ClientID != id || in.Secret != "") {
		v.SignIn = &chat.SignIn{ClientID: id, Secret: strings.TrimSpace(in.Secret)}
	}
	id, err := c.Store.SaveConnector(ctx, v)
	if err != nil || !in.On {
		return ChatConnected{ID: id}, err
	}
	return lookOver(ctx, c, id), nil
}

func lookOver(ctx context.Context, c *chat.Chat, id string) ChatConnected {
	v, err := c.CheckConnector(ctx, id)
	out := ChatConnected{ID: id}
	switch {
	case errors.Is(err, chat.ErrSignIn):
		out.SignIn = true
	case err != nil:
		s := strings.TrimPrefix(err.Error(), "chat: ")
		out.Problem = strings.ToUpper(s[:1]) + s[1:] + "."
	}
	for _, t := range v.Tools {
		out.Tools = append(out.Tools, t.Title)
	}
	return out
}

// linked remembers what links lead to for a while.
var linked = &linkCache{have: map[string]linkLook{}}

type linkLook struct {
	ChatLinked
	at time.Time
}

type linkCache struct {
	mu   sync.Mutex
	have map[string]linkLook
}

func (l *linkCache) look(ctx context.Context, c *chat.Chat, link string) (ChatLinked, error) {
	l.mu.Lock()
	v, ok := l.have[link]
	l.mu.Unlock()
	if c.Lockdown(ctx) {
		return ChatLinked{Site: chat.Host(link), Text: "Lockdown is on, so this page isn't looked at from here."}, nil
	}
	if ok && time.Since(v.at) < time.Hour {
		return v.ChatLinked, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	v = linkLook{ChatLinked{Site: chat.Host(link)}, time.Now()}
	if !c.Familiar(ctx, link) { // looking would tell its site something
		v.Text = "Nothing in this chat has opened this page yet."
		return v.ChatLinked, nil
	}
	if p, err := c.Web.Read(ctx, link); err != nil {
		v.Text = "This page couldn't be looked at from here."
	} else {
		v.Title = clipText(p.Title, 140)
		v.Text = clipText(cmp.Or(gist(p.Text), "There's no text to show from this page."), 240)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.have) > 300 {
		clear(l.have)
	}
	l.have[link] = v
	return v.ChatLinked, nil
}

// gist is the first real paragraph of a page.
func gist(md string) string {
	for _, p := range strings.Split(md, "\n\n") {
		p = strings.Join(strings.Fields(chat.PlainText(p)), " ")
		if len(p) > 80 {
			return p
		}
	}
	return ""
}

// browserName is a browser as a person would say it, from what it calls
// itself.
func browserName(agent string) string {
	pick := func(l ...[2]string) string {
		for _, v := range l {
			if strings.Contains(agent, v[0]) {
				return v[1]
			}
		}
		return ""
	}
	b := pick([2]string{"Edg", "Edge"}, [2]string{"OPR/", "Opera"}, [2]string{"SamsungBrowser", "Samsung Internet"}, [2]string{"Firefox", "Firefox"}, [2]string{"FxiOS", "Firefox"}, [2]string{"CriOS", "Chrome"}, [2]string{"Chrome", "Chrome"}, [2]string{"Safari", "Safari"})
	on := pick([2]string{"iPhone", "an iPhone"}, [2]string{"iPad", "an iPad"}, [2]string{"Android", "Android"}, [2]string{"Windows", "Windows"}, [2]string{"CrOS", "ChromeOS"}, [2]string{"Mac OS", "a Mac"}, [2]string{"Linux", "Linux"})
	b = cmp.Or(b, "A browser")
	if on == "" {
		return b
	}
	return b + " on " + on
}

const sharedDraft = "shared"

// withShared adds what was shared from another app to a new chat's draft.
func withShared(ctx context.Context, s *chat.Store) error {
	got := s.Draft(ctx, sharedDraft)
	if got.Text == "" && len(got.Files) == 0 {
		return nil
	}
	d := s.Draft(ctx, "new")
	d.Text = strings.TrimSpace(d.Text + "\n" + got.Text)
	d.Files = append(d.Files, got.Files...)
	if err := s.SaveDraft(ctx, "new", d); err != nil {
		return err
	}
	return s.SaveDraft(ctx, sharedDraft, chat.Draft{})
}

// takeShared keeps what was shared from another app as a message that isn't
// sent yet, and opens the chat page on it. A page elsewhere can't do this:
// the session cookie isn't sent along with its forms.
func takeShared(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Not allowed", http.StatusForbidden)
		return
	}
	if s := r.Header.Get("Sec-Fetch-Site"); s == "cross-site" || s == "same-site" {
		http.Error(w, "Not allowed", http.StatusForbidden)
		return
	} else if s == "" {
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || !strings.EqualFold(u.Host, r.Host) {
				http.Error(w, "Not allowed", http.StatusForbidden)
				return
			}
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4*chat.MaxFile)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "That is too much to share at once.", http.StatusRequestEntityTooLarge)
		return
	}
	defer r.MultipartForm.RemoveAll()
	ctx, s := r.Context(), chatBackend.Store
	// Not under "new": the page that is left behind may still save what is in
	// its message box there. ChatDraft puts the two together.
	d := s.Draft(ctx, sharedDraft)
	parts := []string{}
	for _, k := range []string{"title", "text", "url"} {
		if v := strings.TrimSpace(r.FormValue(k)); v != "" && !slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(p, v) }) {
			parts = append(parts, clipText(v, 100_000))
		}
	}
	d.Text = strings.TrimSpace(d.Text + "\n" + strings.Join(parts, "\n"))
	for _, h := range r.MultipartForm.File["files"][:min(20, len(r.MultipartForm.File["files"]))] {
		f, err := h.Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, chat.MaxFile+1))
		f.Close()
		if err != nil || len(data) > chat.MaxFile {
			continue
		}
		v, err := chatBackend.Attach(ctx, h.Filename, data)
		if err != nil {
			d.Text = strings.TrimSpace(d.Text + "\n(" + h.Filename + " couldn't be read.)")
			continue
		}
		d.Files = append(d.Files, v.ID)
	}
	if err := s.SaveDraft(ctx, sharedDraft, d); err != nil {
		chatBackend.Log.ErrorContext(ctx, "chat share", "err", err)
		http.Error(w, "It couldn't be kept just now.", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/chat", http.StatusSeeOther)
}

func toStudy(v chat.Study) ChatStudy {
	out := ChatStudy{ID: v.ID, Title: v.Title, Conv: v.Conv, Cards: []ChatStudyCard{}}
	for _, k := range v.Cards {
		out.Cards = append(out.Cards, ChatStudyCard{Flash: cards.Flash{Front: k.Front, Back: k.Back}, Due: k.Due, Firm: k.Gap >= 7, Missed: k.Missed})
	}
	return out
}
