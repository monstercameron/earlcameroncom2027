//go:build !js || !wasm

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/monstercameron/GoWebFrameWerks/web/push"
	"golang.org/x/oauth2"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Connectors are remote MCP servers the owner added. Their tools join the
// built-in ones for the length of a reply.

// Connector is a remote MCP server. Auth is an Authorization header value.
type Connector struct {
	ID, Name, URL, Auth string
	Enabled             bool
	ConnOpts
}

// ConnOpts is what else is known about a connector.
type ConnOpts struct {
	Headers map[string]string `json:"headers,omitempty"`
	Rules   map[string]string `json:"rules,omitempty"` // by tool: allow, ask or never
	Tools   []ConnTool        `json:"tools,omitempty"` // as they were when it was last checked
	Prompts []ConnPrompt      `json:"prompts,omitempty"`
	Data    bool              `json:"data,omitempty"` // it has resources to read
	Skills  []ConnSkill       `json:"skills,omitempty"`
	SignIn  *SignIn           `json:"signIn,omitempty"`
}

// ConnTool is a connector's tool. Reads is true if it says that it changes
// nothing.
type ConnTool struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	About string `json:"about,omitempty"`
	Reads bool   `json:"reads,omitempty"`
}

// ConnPrompt is a message a connector offers, with blanks to fill in.
type ConnPrompt struct {
	Name  string        `json:"name"`
	Title string        `json:"title"`
	About string        `json:"about,omitempty"`
	Args  []cards.Field `json:"args,omitempty"`
}

// SignIn is an OAuth sign-in. The client is the one given by hand, or the
// one the connector's server gave when it was asked.
type SignIn struct {
	ClientID  string        `json:"clientID,omitempty"`
	Secret    string        `json:"secret,omitempty"`
	AuthURL   string        `json:"authURL,omitempty"`
	TokenURL  string        `json:"tokenURL,omitempty"`
	AuthStyle int           `json:"authStyle,omitempty"`
	Redirect  string        `json:"redirect,omitempty"`
	Scopes    []string      `json:"scopes,omitempty"`
	Token     *oauth2.Token `json:"token,omitempty"`
}

// Rule is what to do when Glimmer wants to use a tool: allow, ask or never.
// Unless the owner has said otherwise it asks before anything that might
// change something.
func (c Connector) Rule(tool string, reads bool) string {
	if r := c.Rules[tool]; r != "" {
		return r
	}
	if reads {
		return "allow"
	}
	return "ask"
}

const connCols = `id, name, url, auth, enabled, opts`

func scanConn(r row) (Connector, error) {
	var v Connector
	var opts string
	err := r.Scan(&v.ID, &v.Name, &v.URL, &v.Auth, &v.Enabled, &opts)
	_ = json.Unmarshal([]byte(opts), &v.ConnOpts)
	return v, err
}

func (s *Store) Connectors(ctx context.Context) ([]Connector, error) {
	return list(ctx, s, scanConn, `SELECT `+connCols+` FROM connectors ORDER BY name COLLATE NOCASE`)
}

func (s *Store) Connector(ctx context.Context, id string) (Connector, error) {
	return one(scanConn(s.db.QueryRowContext(ctx, `SELECT `+connCols+` FROM connectors WHERE id = ?`, id)))
}

// SaveConnector adds or changes a connector; an empty Auth keeps the one it
// has.
func (s *Store) SaveConnector(ctx context.Context, v Connector) (string, error) {
	if v.ID == "" {
		v.ID = newID()
	}
	// Its tools are named after it, so no two can have the same name.
	if all, err := s.Connectors(ctx); err == nil {
		base := v.Name
		for n := 2; slices.ContainsFunc(all, func(o Connector) bool { return o.ID != v.ID && slugify(o.Name) == slugify(v.Name) }); n++ {
			v.Name = base + " " + itoa(n)
		}
	}
	return v.ID, s.exec(ctx, `INSERT INTO connectors (`+connCols+`, created_at) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, url=excluded.url, auth=CASE WHEN excluded.auth = '' THEN connectors.auth ELSE excluded.auth END, enabled=excluded.enabled, opts=excluded.opts`,
		v.ID, v.Name, v.URL, v.Auth, v.Enabled, toJSON(v.ConnOpts), s.now().UnixMilli())
}

// changeOpts changes what is known about a connector, as it is now.
func (s *Store) changeOpts(ctx context.Context, id string, fn func(*ConnOpts)) error {
	s.files.Lock()
	defer s.files.Unlock()
	v, err := s.Connector(ctx, id)
	if err != nil {
		return err
	}
	fn(&v.ConnOpts)
	return s.exec(ctx, `UPDATE connectors SET opts = ? WHERE id = ?`, toJSON(v.ConnOpts), id)
}

// SetRule says what to do about one of a connector's tools; "" goes back to
// the usual.
func (s *Store) SetRule(ctx context.Context, id, tool, rule string) error {
	return s.changeOpts(ctx, id, func(o *ConnOpts) {
		if o.Rules == nil {
			o.Rules = map[string]string{}
		}
		if o.Rules[tool] = rule; rule == "" {
			delete(o.Rules, tool)
		}
	})
}

type mcpTool struct {
	conn                    string // the connector's ID
	name                    string // as the connector calls it
	connector, title, about string
	rule                    string
	params                  json.RawMessage
	call                    func(context.Context, map[string]any) (mcpOut, error)
	view                    func(context.Context) (string, ViewOpts, error) // the page that shows what it did, or nil
	about4page              json.RawMessage
}

// mcpOut is what a connector's tool returned.
type mcpOut struct {
	text  string
	files []Blob
	raw   *mcp.CallToolResult
}

// withHeaders signs in to the connector at its own address, and nowhere else:
// http.Client follows redirects through here, and would otherwise hand the
// key to whatever host one names.
type withHeaders struct {
	at    string // the connector's address
	auth  string
	extra map[string]string
}

func (a withHeaders) RoundTrip(r *http.Request) (*http.Response, error) {
	if at, err := url.Parse(a.at); err != nil || !sameHost(at, r.URL) {
		return http.DefaultTransport.RoundTrip(r)
	}
	r = r.Clone(r.Context())
	if a.auth != "" {
		r.Header.Set("Authorization", a.auth)
	}
	for k, v := range a.extra {
		r.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(r)
}

// sameHost says whether to is on the same server as at, or on its encrypted
// port when at isn't encrypted.
func sameHost(at, to *url.URL) bool {
	if strings.EqualFold(at.Scheme, to.Scheme) {
		return strings.EqualFold(at.Host, to.Host)
	}
	return at.Scheme == "http" && to.Scheme == "https" && strings.EqualFold(at.Hostname(), to.Hostname())
}

// ErrSignIn means a connector wants the owner to sign in again.
var ErrSignIn = errors.New("the owner has to sign in to this connector first, under Settings, Connectors")

type fetchCode = func(context.Context, *auth.AuthorizationArgs) (*auth.AuthorizationResult, error)
type asksOwner = func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error)

// connect opens a session with a connector. fetch sends the owner to sign
// in; without it, a connector that wants that fails with ErrSignIn. ask
// passes on what the connector asks the owner.
func (c *Chat) connect(ctx context.Context, cn Connector, redirect string, fetch fetchCode, ask asksOwner, more ...func(*mcp.ClientOptions)) (*mcp.ClientSession, error) {
	if c.Lockdown(ctx) {
		return nil, ErrLockdown
	}
	t := &mcp.StreamableClientTransport{Endpoint: cn.URL, HTTPClient: &http.Client{Transport: c.gated(withHeaders{cn.URL, cn.Auth, cn.Headers})}}
	if cn.Auth == "" {
		h, err := c.oauth(cn, redirect, fetch)
		if err != nil {
			return nil, err
		}
		t.OAuthHandler = h
	}
	opts := &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{Extensions: map[string]any{viewExt: map[string]any{"mimeTypes": []string{viewMime}}, skillExt: map[string]any{}}}}
	if ask != nil {
		opts.ElicitationHandler = ask
		opts.Capabilities.Elicitation = &mcp.ElicitationCapabilities{Form: &mcp.FormElicitationCapabilities{}, URL: &mcp.URLElicitationCapabilities{}}
	}
	for _, fn := range more {
		fn(opts)
	}
	return canSkills(mcp.NewClient(&mcp.Implementation{Name: "glimmer-chat", Title: "Glimmer", Version: "1"}, opts)).Connect(ctx, t, nil)
}

// keptTokens gives a session its connector's token, and saves it whenever it
// is renewed. Several sessions with one connector can be open, and most
// servers take a refresh token only once, so there is one token for all of
// them: the saved one.
type keptTokens struct {
	c     *Chat
	id    string
	now   *oauth2.Token
	renew func(*oauth2.Token) oauth2.TokenSource
}

// tokenLock is held while a connector's token is looked at or renewed.
func (c *Chat) tokenLock(id string) *sync.Mutex {
	l, _ := c.tokens.LoadOrStore(id, &sync.Mutex{})
	return l.(*sync.Mutex)
}

func (k *keptTokens) Token() (*oauth2.Token, error) {
	l := k.c.tokenLock(k.id)
	l.Lock()
	defer l.Unlock()
	if cn, err := k.c.Store.Connector(context.Background(), k.id); err == nil && cn.SignIn != nil && cn.SignIn.Token != nil {
		k.now = cn.SignIn.Token
	}
	t, err := k.renew(k.now).Token()
	if err != nil {
		return nil, fmt.Errorf("%w (%s)", ErrSignIn, clip(err.Error(), 120))
	}
	if t.AccessToken != k.now.AccessToken {
		k.now = t
		if err := k.c.Store.changeOpts(context.Background(), k.id, func(o *ConnOpts) {
			if o.SignIn != nil {
				o.SignIn.Token = t
			}
		}); err != nil {
			k.c.Log.Warn("chat connector token not saved", "err", err)
		}
	}
	return t, nil
}

func (c *Chat) oauth(cn Connector, redirect string, fetch fetchCode) (auth.OAuthHandler, error) {
	si := cn.SignIn
	if si == nil {
		si = &SignIn{}
	}
	if redirect == "" {
		if redirect = si.Redirect; redirect == "" {
			redirect = "http://localhost/chat/oauth" // never used: there is no fetch
		}
	}
	if fetch == nil {
		fetch = func(context.Context, *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			return nil, ErrSignIn
		}
	}
	cfg := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL: redirect, AuthorizationCodeFetcher: fetch, RequestRefreshToken: true, AcceptUnadvertisedIss: true, Client: &http.Client{Timeout: 20 * time.Second, Transport: c.gated(http.DefaultTransport)},
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs: []string{redirect}, ClientName: "Glimmer", GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"}, TokenEndpointAuthMethod: "none"}},
		NewTokenSource: func(ctx context.Context, oc *oauth2.Config, t *oauth2.Token) (oauth2.TokenSource, error) {
			err := c.Store.changeOpts(context.WithoutCancel(ctx), cn.ID, func(o *ConnOpts) {
				byHand := o.SignIn != nil && o.SignIn.Secret != ""
				o.SignIn = &SignIn{ClientID: oc.ClientID, AuthURL: oc.Endpoint.AuthURL, TokenURL: oc.Endpoint.TokenURL, AuthStyle: int(oc.Endpoint.AuthStyle), Redirect: redirect, Scopes: oc.Scopes, Token: t}
				if byHand || oc.ClientSecret != "" {
					o.SignIn.Secret = oc.ClientSecret
				}
			})
			return &keptTokens{c: c, id: cn.ID, now: t, renew: func(t *oauth2.Token) oauth2.TokenSource { return oc.TokenSource(ctx, t) }}, err
		},
	}
	if si.ClientID != "" {
		cfg.PreregisteredClient = &oauthex.ClientCredentials{ClientID: si.ClientID}
		if si.Secret != "" {
			cfg.PreregisteredClient.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: si.Secret}
		}
	}
	if si.Token != nil {
		oc := &oauth2.Config{ClientID: si.ClientID, ClientSecret: si.Secret, RedirectURL: si.Redirect, Scopes: si.Scopes, Endpoint: oauth2.Endpoint{AuthURL: si.AuthURL, TokenURL: si.TokenURL, AuthStyle: oauth2.AuthStyle(si.AuthStyle)}}
		cfg.InitialTokenSource = &keptTokens{c: c, id: cn.ID, now: si.Token, renew: func(t *oauth2.Token) oauth2.TokenSource {
			return oc.TokenSource(context.WithValue(context.Background(), oauth2.HTTPClient, cfg.Client), t)
		}}
	}
	return auth.NewAuthorizationCodeHandler(cfg)
}

// signedIn waits for the owner to come back from a connector's sign-in page.
type signedIn struct {
	got chan *auth.AuthorizationResult
}

// SignInConnector starts signing in to a connector and returns the page to
// open. redirect is the address that page sends the owner back to, where
// SignedIn takes over; the rest happens in the background.
func (c *Chat) SignInConnector(ctx context.Context, id, redirect string) (string, error) {
	cn, err := c.Store.Connector(ctx, id)
	if err != nil {
		return "", err
	}
	if cn.SignIn != nil {
		cn.SignIn.Token = nil
		if cn.SignIn.TokenURL != "" && cn.SignIn.Redirect != redirect && cn.SignIn.Secret == "" {
			cn.SignIn = nil // that client was made for another address
		}
	}
	page, done := make(chan string, 1), make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(c.ctx, 10*time.Minute)
		defer cancel()
		s, err := c.connect(ctx, cn, redirect, func(ctx context.Context, a *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			u, err := url.Parse(a.URL)
			if err != nil {
				return nil, err
			}
			state, w := u.Query().Get("state"), signedIn{make(chan *auth.AuthorizationResult, 1)}
			c.mu.Lock()
			if c.signIns == nil {
				c.signIns = map[string]signedIn{}
			}
			c.signIns[state] = w
			c.mu.Unlock()
			defer func() {
				c.mu.Lock()
				delete(c.signIns, state)
				c.mu.Unlock()
			}()
			page <- a.URL
			select {
			case r := <-w.got:
				return r, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}, nil)
		if err == nil {
			_, err = c.lookOver(ctx, cn.ID, s)
			_ = s.Close()
		}
		if err != nil {
			c.Log.Warn("chat connector sign-in", "name", cn.Name, "err", err)
		}
		done <- err
		c.Tell(Event{Kind: "shelf"})
	}()
	select {
	case p := <-page:
		return p, nil
	case err := <-done:
		if err != nil {
			return "", errors.New("chat: the connector couldn't start signing in: " + clip(err.Error(), 200))
		}
		return "", nil // it didn't ask
	case <-time.After(25 * time.Second):
		return "", errors.New("chat: the connector didn't answer")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// SignedIn passes on what a connector's sign-in page sent back with the
// owner.
func (c *Chat) SignedIn(q url.Values) error {
	if mine, err := c.googleBack(q); mine {
		return err
	}
	c.mu.Lock()
	w, ok := c.signIns[q.Get("state")]
	c.mu.Unlock()
	if !ok {
		return errors.New("this sign-in has expired; start it again from the connector's settings")
	}
	if e := q.Get("error"); e != "" {
		if d := q.Get("error_description"); d != "" {
			e = d
		}
		return errors.New("the connector said no: " + clip(e, 200))
	}
	select {
	case w.got <- &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}:
	default:
	}
	return nil
}

// CheckConnector connects, and saves and returns what the connector offers.
func (c *Chat) CheckConnector(ctx context.Context, id string) (Connector, error) {
	cn, err := c.Store.Connector(ctx, id)
	if err != nil {
		return cn, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	s, err := c.connect(ctx, cn, "", nil, nil)
	if errors.Is(err, ErrSignIn) {
		return cn, ErrSignIn
	} else if err != nil {
		return cn, errors.New("the connector didn't answer: " + clip(err.Error(), 200))
	}
	defer s.Close()
	return c.lookOver(ctx, id, s)
}

func toolTitle(t *mcp.Tool) string {
	if t.Annotations != nil && t.Annotations.Title != "" {
		return t.Annotations.Title
	}
	if t.Title != "" {
		return t.Title
	}
	return strings.ReplaceAll(t.Name, "_", " ")
}

func reads(t *mcp.Tool) bool { return t.Annotations != nil && t.Annotations.ReadOnlyHint }

func (c *Chat) lookOver(ctx context.Context, id string, s *mcp.ClientSession) (Connector, error) {
	tools, prompts := []ConnTool{}, []ConnPrompt{}
	for t, err := range s.Tools(ctx, nil) {
		if err != nil {
			return Connector{}, errors.New("the connector wouldn't list its tools: " + clip(err.Error(), 200))
		}
		tools = append(tools, ConnTool{Name: t.Name, Title: toolTitle(t), About: clip(t.Description, 300), Reads: reads(t)})
	}
	data := false
	if caps := s.InitializeResult(); caps != nil && caps.Capabilities != nil {
		data = caps.Capabilities.Resources != nil
		if caps.Capabilities.Prompts != nil {
			for p, err := range s.Prompts(ctx, nil) {
				if err != nil {
					break
				}
				v := ConnPrompt{Name: p.Name, Title: p.Title, About: clip(p.Description, 300)}
				if v.Title == "" {
					v.Title = strings.ReplaceAll(p.Name, "_", " ")
				}
				for _, a := range p.Arguments {
					f := cards.Field{Name: a.Name, Label: a.Title, About: a.Description, Kind: "text", Required: a.Required}
					if f.Label == "" {
						f.Label = strings.ReplaceAll(a.Name, "_", " ")
					}
					v.Args = append(v.Args, f)
				}
				prompts = append(prompts, v)
			}
		}
	}
	skills := offered(ctx, s)
	if err := c.Store.changeOpts(ctx, id, func(o *ConnOpts) { o.Tools, o.Prompts, o.Data, o.Skills = tools, prompts, data, skills }); err != nil {
		return Connector{}, err
	}
	return c.Store.Connector(ctx, id)
}

// withConnector runs fn on a session with one connector.
func (c *Chat) withConnector(ctx context.Context, id string, fn func(context.Context, *mcp.ClientSession) error) error {
	cn, err := c.Store.Connector(ctx, id)
	if err != nil {
		return err
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	s, err := c.connect(ctx, cn, "", nil, nil)
	if err == nil {
		defer s.Close()
		err = fn(ctx, s)
	}
	if err != nil {
		return errors.New("chat: " + cn.Name + " didn't answer: " + clip(err.Error(), 200))
	}
	return nil
}

// ConnectorPrompt fills in one of a connector's prompts.
func (c *Chat) ConnectorPrompt(ctx context.Context, id, name string, args map[string]string) (text string, err error) {
	err = c.withConnector(ctx, id, func(ctx context.Context, s *mcp.ClientSession) error {
		r, err := s.GetPrompt(ctx, &mcp.GetPromptParams{Name: name, Arguments: args})
		if err != nil {
			return err
		}
		var parts []string
		for _, m := range r.Messages {
			switch p := m.Content.(type) {
			case *mcp.TextContent:
				parts = append(parts, p.Text)
			case *mcp.EmbeddedResource:
				if p.Resource != nil && p.Resource.Text != "" {
					parts = append(parts, p.Resource.Text)
				}
			}
		}
		text = strings.Join(parts, "\n\n")
		return nil
	})
	return text, err
}

// ConnItem is something a connector lets the owner attach.
type ConnItem struct {
	URI, Name, About string
	Size             int64
}

func (c *Chat) ConnectorItems(ctx context.Context, id string) (out []ConnItem, err error) {
	err = c.withConnector(ctx, id, func(ctx context.Context, s *mcp.ClientSession) error {
		for r, err := range s.Resources(ctx, nil) {
			if err != nil {
				return err
			}
			if strings.HasPrefix(r.URI, "ui://") {
				continue // the connector's pages about its tools
			}
			v := ConnItem{URI: r.URI, Name: r.Title, About: clip(r.Description, 200), Size: r.Size}
			if v.Name == "" {
				v.Name = r.Name
			}
			if out = append(out, v); len(out) == 200 {
				break
			}
		}
		return nil
	})
	return out, err
}

// ConnectorFile reads such a thing into a file.
func (c *Chat) ConnectorFile(ctx context.Context, id, uri, name string) (f File, err error) {
	err = c.withConnector(ctx, id, func(ctx context.Context, s *mcp.ClientSession) error {
		r, err := s.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
		if err != nil {
			return err
		}
		for _, p := range r.Contents {
			b := p.Blob
			if len(b) == 0 {
				b = []byte(p.Text)
			}
			if len(b) == 0 {
				continue
			}
			if name == "" {
				name = uri[strings.LastIndexByte(uri, '/')+1:]
			}
			f, err = c.Attach(ctx, name, b)
			return err
		}
		return errors.New("there is nothing in it")
	})
	return f, err
}

// connectors opens every enabled connector and returns its tools, and a
// function that closes them. One that fails is left out.
func (c *Chat) connectors(ctx context.Context, off []string, ask asksOwner) (map[string]mcpTool, func()) {
	out := map[string]mcpTool{}
	ctx, stop := context.WithCancel(ctx)
	type opened struct {
		cn    Connector
		s     *mcp.ClientSession
		tools []*mcp.Tool
		err   error
	}
	cs, _ := c.Store.Connectors(ctx)
	if c.Lockdown(ctx) {
		cs = nil
	}
	got, n := make(chan opened, len(cs)), 0
	for _, cn := range cs {
		if !cn.Enabled || slices.Contains(off, "mcp:"+cn.Name) {
			continue
		}
		n++
		go func() { // the session lives as long as ctx, so the wait is timed below
			o := opened{cn: cn}
			if o.s, o.err = c.connect(ctx, cn, "", nil, func(ctx context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
				return ask(context.WithValue(ctx, connName{}, cn.Name), r)
			}); o.err == nil {
				for t, err := range o.s.Tools(ctx, nil) {
					if err != nil {
						o.err = err
						break
					}
					o.tools = append(o.tools, t)
				}
			}
			got <- o
		}()
	}
	var open []*mcp.ClientSession
	late := time.After(connectWait)
	for range n {
		var o opened
		select {
		case o = <-got:
		case <-late:
			c.Log.Warn("chat connector took too long; going on without it")
			return out, stop
		}
		if o.s != nil {
			open = append(open, o.s)
		}
		if o.err != nil {
			c.Log.Warn("chat connector failed", "name", o.cn.Name, "err", o.err)
			continue
		}
		for _, t := range o.tools {
			rule := o.cn.Rule(t.Name, reads(t))
			page, model, _ := viewOf(t)
			if rule == "never" || !model {
				continue
			}
			params, _ := json.Marshal(t.InputSchema)
			m := mcpTool{conn: o.cn.ID, name: t.Name, connector: o.cn.Name, title: toolTitle(t), rule: rule, about: o.cn.Name + ": " + t.Description, params: params,
				call: func(ctx context.Context, args map[string]any) (mcpOut, error) { return callMCP(ctx, o.s, t.Name, args) }}
			if page != "" {
				m.view = func(ctx context.Context) (string, ViewOpts, error) { return readView(ctx, o.s, page) }
				m.about4page = json.RawMessage(toJSON(map[string]any{"name": t.Name, "title": toolTitle(t), "description": t.Description, "inputSchema": t.InputSchema}))
			}
			out[toolName(o.cn.Name, t.Name)] = m
		}
	}
	return out, func() {
		for _, s := range open {
			_ = s.Close()
		}
		stop()
	}
}

type connName struct{}

// connectWait is how long a reply waits for its connectors.
var connectWait = 12 * time.Second

func callMCP(ctx context.Context, s *mcp.ClientSession, name string, args map[string]any) (mcpOut, error) {
	var out mcpOut
	r, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return out, err
	}
	var b strings.Builder
	for _, p := range r.Content {
		switch p := p.(type) {
		case *mcp.TextContent:
			b.WriteString(p.Text + "\n")
		case *mcp.ImageContent:
			out.files = append(out.files, fileFrom("", p.MIMEType, p.Data))
		case *mcp.AudioContent:
			out.files = append(out.files, fileFrom("", p.MIMEType, p.Data))
		case *mcp.ResourceLink:
			b.WriteString(p.Name + ": " + p.URI + " (read_connector can read it)\n")
		case *mcp.EmbeddedResource:
			if p.Resource != nil && len(p.Resource.Blob) > 0 {
				out.files = append(out.files, fileFrom(p.Resource.URI, p.Resource.MIMEType, p.Resource.Blob))
			} else if p.Resource != nil {
				b.WriteString(p.Resource.URI + "\n" + p.Resource.Text + "\n")
			}
		}
	}
	if b.Len() == 0 && r.StructuredContent != nil {
		b.WriteString(toJSON(r.StructuredContent))
	}
	if r.IsError {
		return out, errors.New(b.String())
	}
	out.text, out.raw = b.String(), r
	return out, nil
}

// ---- Asking the owner -----------------------------------------------------------------

// answerWait is how long a reply waits for the owner's word.
var answerWait = 10 * time.Minute

// ErrNotAsking means the reply doesn't wait for that answer any more.
var ErrNotAsking = errors.New("chat: this isn't waiting for an answer any more")

// Answer gives a reply the answer it waits for. For a tool that needs the
// owner's word it is once, chat, always or no; for a form it is an
// mcp.ElicitResult as JSON.
func (c *Chat) Answer(conv, call, value string) error {
	r := c.Running(conv)
	if r == nil {
		return ErrNotAsking
	}
	r.mu.Lock()
	ch := r.asking[call]
	delete(r.asking, call)
	r.mu.Unlock()
	if ch == nil {
		return ErrNotAsking
	}
	ch <- value
	return nil
}

// askOwner shows data (a card) on the call and waits for the answer.
func (t *toolSet) askOwner(ctx context.Context, call Call, data any, notice string) (string, error) {
	t.run.mu.Lock()
	seen := t.run.eyes > 0
	t.run.mu.Unlock()
	if !seen {
		title := t.conv.Title
		if t.c.Store.Locked(ctx, t.conv.ID) {
			title, notice = "Glimmer", "A locked chat needs your answer."
		}
		t.c.nudge(ctx, push.PushMessage{Title: title, Body: notice, Tag: t.conv.ID, URL: "/chat?c=" + t.conv.ID})
	}
	return t.wait(ctx, call, "asking", data, answerWait)
}

// wait shows data (a card) on the call until the page answers.
func (t *toolSet) wait(ctx context.Context, call Call, status string, data any, long time.Duration) (string, error) {
	ch := make(chan string, 1)
	t.run.mu.Lock()
	if t.run.asking == nil {
		t.run.asking = map[string]chan string{}
	}
	t.run.asking[call.ID] = ch
	t.run.mu.Unlock()
	was := call.Status
	call.Status, call.Data = status, toJSON(data)
	t.show(call)
	defer func() {
		t.run.mu.Lock()
		delete(t.run.asking, call.ID)
		t.run.mu.Unlock()
		call.Status, call.Data = was, ""
		t.show(call)
	}()
	select {
	case v := <-ch:
		return v, nil
	case <-time.After(long):
		return "", errors.New("the owner didn't answer in time")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// mayUse gets the owner's word for a connector's tool.
func (t *toolSet) mayUse(ctx context.Context, call Call, m mcpTool) error {
	key := t.conv.ID + " " + call.Name
	t.c.mu.Lock()
	ok := t.c.allowed[key]
	t.c.mu.Unlock()
	if m.rule == "allow" || ok {
		return nil
	}
	args := json.RawMessage(call.Args)
	if !json.Valid(args) {
		args = json.RawMessage("{}")
	}
	v, err := t.askOwner(ctx, call, cards.Approval{Connector: m.connector, Tool: m.name, Title: m.title, Args: args}, m.connector+" wants to "+m.title+". Allow it?")
	if err != nil {
		return err
	}
	switch v {
	case "always":
		if err := t.c.Store.SetRule(ctx, m.conn, m.name, "allow"); err != nil {
			return err
		}
		t.c.Tell(Event{Kind: "shelf"})
		fallthrough
	case "chat":
		t.c.mu.Lock()
		if t.c.allowed == nil {
			t.c.allowed = map[string]bool{}
		}
		t.c.allowed[key] = true
		t.c.mu.Unlock()
	case "once":
	default:
		return errors.New("the owner said no to this. Don't try it again or work around it; ask what they would like instead")
	}
	return nil
}

// elicit passes a connector's question on to the owner while its tool runs.
func (t *toolSet) elicit(ctx context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
	cur := t.current.Load()
	if cur == nil {
		return &mcp.ElicitResult{Action: "cancel"}, nil
	}
	name, _ := ctx.Value(connName{}).(string)
	f := cards.Form{Connector: name, Message: r.Params.Message, URL: r.Params.URL, Fields: formFields(r.Params.RequestedSchema)}
	if f.URL != "" {
		if u, err := url.Parse(f.URL); err != nil || u.Scheme != "https" && u.Scheme != "http" {
			return &mcp.ElicitResult{Action: "decline"}, nil
		}
	}
	v, err := t.askOwner(ctx, *cur, f, name+" has a question for you.")
	if err != nil {
		return &mcp.ElicitResult{Action: "cancel"}, nil
	}
	var out mcp.ElicitResult
	if json.Unmarshal([]byte(v), &out) != nil || !slices.Contains([]string{"accept", "decline", "cancel"}, out.Action) {
		out = mcp.ElicitResult{Action: "cancel"}
	}
	return &out, nil
}

// formFields reads the flat schemas such questions have.
func formFields(schema any) []cards.Field {
	var s struct {
		Properties map[string]struct {
			Type, Title, Description string
			Enum                     []string
			EnumNames                []string `json:"enumNames"`
			OneOf                    []struct{ Const, Title string }
			Items                    struct {
				Enum  []string
				AnyOf []struct{ Const, Title string }
			}
			Default any
		}
		Required []string
	}
	if json.Unmarshal([]byte(toJSON(schema)), &s) != nil {
		return nil
	}
	var out []cards.Field
	for name, p := range s.Properties {
		f := cards.Field{Name: name, Label: p.Title, About: p.Description, Kind: "text", Options: p.Enum, Labels: p.EnumNames, Required: slices.Contains(s.Required, name)}
		if f.Label == "" {
			f.Label = strings.ReplaceAll(name, "_", " ")
		}
		one := p.OneOf
		if p.Type == "array" {
			f.Options, one = p.Items.Enum, p.Items.AnyOf
		}
		for _, o := range one {
			f.Options, f.Labels = append(f.Options, o.Const), append(f.Labels, o.Title)
		}
		switch {
		case p.Type == "array":
			f.Kind = "many"
		case len(f.Options) > 0:
			f.Kind = "choice"
		case p.Type == "number" || p.Type == "integer" || p.Type == "boolean":
			f.Kind = p.Type
		}
		if p.Default != nil {
			f.Value = strings.Trim(toJSON(p.Default), `"`)
		}
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b cards.Field) int { // required ones first; the order they were written in is lost on the way
		if a.Required != b.Required {
			if a.Required {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// manyTools is how many connector tools the model is shown outright. With
// more, it finds the ones it needs with find_connector_tools.
var manyTools = 40

// findTools makes the connector tools that match available.
func (t *toolSet) findTools(q string) string {
	type hit struct {
		name  string
		score int
	}
	var hits []hit
	for name, m := range t.mcp {
		n, in := 0, strings.ToLower(name+" "+m.title+" "+m.about)
		for _, w := range searchWords(strings.ToLower(q)) {
			if len(w) > 2 && strings.Contains(in, w) {
				n++
			}
		}
		if n > 0 {
			hits = append(hits, hit{name, n})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.name, b.name)
	})
	if len(hits) == 0 {
		has := map[string]int{}
		for _, m := range t.mcp {
			has[m.connector]++
		}
		return "Nothing matches. The connectors are: " + toJSON(has)
	}
	var b strings.Builder
	b.WriteString("You can call these now:\n")
	for _, h := range hits[:min(len(hits), 10)] {
		t.found[h.name] = true
		b.WriteString("- " + h.name + ": " + clip(t.mcp[h.name].about, 200) + "\n")
	}
	return b.String()
}
