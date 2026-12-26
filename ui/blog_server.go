//go:build !js || !wasm

package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"rsc.io/qr"

	"github.com/monstercameron/earlcameroncom2027/blog"
)

// AdminCookie holds the editor's session. HttpOnly and Secure; the server
// keeps only its hash.
const AdminCookie = "ec_admin"

// DeviceCookie marks a browser that is trusted for 30 days, where the password
// is enough to sign in. It outlives the session and opens nothing by itself.
// HttpOnly and Secure; the server keeps only its hash.
const DeviceCookie = "ec_device"

// blogBackend is the store and sign-in state the handlers use. The server
// sets it once at start (UseBlog); without it every blog call answers 503,
// which is what the build-time prerender sees.
var blogBackend struct {
	store    *blog.Store
	throttle *blog.Throttle
	setup    *blog.SetupToken
	log      *slog.Logger
}

// UseBlog connects the blog handlers to a store. If no author exists yet it
// issues a one-time setup token and returns it, for the server to log.
func UseBlog(ctx context.Context, s *blog.Store, logger *slog.Logger) (setupToken string, err error) {
	blogBackend.store, blogBackend.throttle, blogBackend.setup, blogBackend.log = s, &blog.Throttle{}, &blog.SetupToken{}, logger
	has, err := s.HasAuthor(ctx)
	if err != nil || has {
		return "", err
	}
	return blogBackend.setup.Issue(), nil
}

type adminKey struct{}

type adminSession struct {
	token       string
	device      string // the trusted-device cookie
	ok          bool
	agent       string // the browser
	lost        bool   // the store didn't say whether it is live
	devLoopback bool   // true only for direct loopback dev-mode requests
}

// liveSession looks a session up, twice if it must: an author whose session
// can't be read just now isn't signed out.
func liveSession(ctx context.Context, s *blog.Store, token string) (ok bool, err error) {
	if ok, err = s.Session(ctx, token); err != nil && ctx.Err() == nil {
		ok, err = s.Session(ctx, token)
	}
	if err != nil && ctx.Err() == nil && blogBackend.log != nil {
		blogBackend.log.Error("a session can't be read", "err", err)
	}
	return ok, err
}

// stillIn says whether the session that a long request began with is live.
func stillIn(ctx context.Context) bool {
	if blogBackend.store == nil {
		return true
	}
	ok, err := blogBackend.store.Session(ctx, sessionOf(ctx).token)
	return ok || err != nil
}

// AdminSession reads the editor cookie on every request and records whether
// it is a live session, so pages and RPC handlers (which run with the
// request's context) can check it. It also keeps the editor out of caches
// and search results, and sends signed-out visitors to the sign-in page.
func AdminSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := blogBackend.store
		if s == nil {
			next.ServeHTTP(w, r)
			return
		}
		sess := adminSession{agent: r.UserAgent(), devLoopback: isDevLoopbackRequest(r)}
		if c, err := r.Cookie(AdminCookie); err == nil {
			sess.token = c.Value
			sess.ok, err = liveSession(r.Context(), s, c.Value)
			sess.lost = err != nil
		}
		if c, err := r.Cookie(DeviceCookie); err == nil {
			sess.device = c.Value
		}
		r = r.WithContext(context.WithValue(r.Context(), adminKey{}, sess))
		// Owner-gated workspace paths share the single ec_admin session.
		if p := r.URL.Path; PrivatePath(p) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			open := p == "/admin/login" || p == "/admin/setup"
			switch {
			case sess.lost && !open:
				w.Header().Set("Retry-After", "2")
				http.Error(w, "The server is busy. Try again in a moment.", http.StatusServiceUnavailable)
				return
			case !sess.ok && !open:
				http.Redirect(w, r, "/admin/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
				return
			case sess.ok && p == "/admin":
				http.Redirect(w, r, "/admin/posts", http.StatusSeeOther)
				return
			case sess.ok && p == "/admin/login":
				http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
				return
			}
			w = lockPrivateHeaders{ResponseWriter: w}
		}
		next.ServeHTTP(w, r)
	})
}

// lockPrivateHeaders keeps GoWebFrameWerks from overwriting Referrer-Policy
// (applyContentPolicyHeaders in server_handler_native.go:452; Werks #289) on
// /admin and /chat SSR pages. Cache-Control: no-store is preserved natively
// since Werks v1.27.1 (#279).
type lockPrivateHeaders struct {
	http.ResponseWriter
}

func (w lockPrivateHeaders) apply() {
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (w lockPrivateHeaders) WriteHeader(code int) {
	w.apply()
	w.ResponseWriter.WriteHeader(code)
}

func (w lockPrivateHeaders) Write(b []byte) (int, error) {
	w.apply()
	return w.ResponseWriter.Write(b)
}

func (w lockPrivateHeaders) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// OwnerHint keeps OwnerCookie in step with the session. It goes in front of
// every page, the prerendered ones too, so a browser that is signed in has
// the menu link wherever it lands. Visitors have neither cookie and cost
// nothing.
func OwnerHint(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := blogBackend.store
		if page := r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html"); s != nil && page {
			admin, _ := r.Cookie(AdminCookie)
			hint, _ := r.Cookie(OwnerCookie)
			if admin != nil || hint != nil {
				ok, err := false, error(nil)
				var info blog.SessionInfo
				if admin != nil {
					if ok, err = liveSession(r.Context(), s, admin.Value); ok && hint == nil {
						info, ok, err = s.SessionInfo(r.Context(), admin.Value)
					}
				}
				if err != nil {
					// Nobody knows; it stays as it is.
				} else if ok && hint == nil {
					http.SetCookie(w, ownerCookieFor(r, cookieAge(info.Trusted, info.Expires)))
				} else if !ok && hint != nil {
					http.SetCookie(w, ownerCookieFor(r, -1))
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func ownerCookieFor(r *http.Request, age int) *http.Cookie {
	secure := r != nil && (r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
	return &http.Cookie{Name: OwnerCookie, Value: "1", Path: "/", MaxAge: age, Secure: secure, SameSite: http.SameSiteLaxMode}
}

func sessionOf(ctx context.Context) adminSession {
	s, _ := ctx.Value(adminKey{}).(adminSession)
	return s
}

// IsOwner reports whether the request context carries a verified owner session
// (ec_admin cookie). Future jobs and watch handlers reuse this check directly.
func IsOwner(ctx context.Context) bool {
	return sessionOf(ctx).ok
}

var errSignedOut = rpc.Error(http.StatusUnauthorized, "signed_out", "Your session has ended. Sign in again.")

// signedOut is why a request without a live session is refused.
func signedOut(ctx context.Context) error {
	if sessionOf(ctx).lost {
		return rpc.Error(http.StatusServiceUnavailable, "busy", "The server is busy. Try again in a moment.")
	}
	return errSignedOut
}

// admin checks for a live session and returns the store.
func admin(ctx context.Context) (*blog.Store, error) {
	s, err := store()
	if err != nil {
		return nil, err
	}
	if !sessionOf(ctx).ok {
		return nil, signedOut(ctx)
	}
	return s, nil
}

func store() (*blog.Store, error) {
	if blogBackend.store == nil {
		return nil, rpc.Error(http.StatusServiceUnavailable, "unavailable", "The blog isn't available right now.")
	}
	return blogBackend.store, nil
}

// internal logs an unexpected error and hides its details from the visitor.
func internal(ctx context.Context, what string, err error) error {
	if errors.Is(err, blog.ErrNotFound) {
		return rpc.Error(http.StatusNotFound, "not_found", "That post doesn't exist.")
	}
	if blogBackend.log != nil {
		blogBackend.log.ErrorContext(ctx, "blog", "op", what, "err", err)
	}
	return rpc.Error(http.StatusInternalServerError, "internal", "Something went wrong on the server. Try again.")
}

const perPage = 10

func init() {
	rpc.Handle(API, ListPosts, func(ctx context.Context, in BlogListIn) (BlogList, error) {
		s, err := store()
		if err != nil {
			return BlogList{}, err
		}
		page := max(in.Page, 1)
		posts, total, err := s.Posts(ctx, blog.ListQuery{Tag: in.Tag, Limit: perPage, Offset: (page - 1) * perPage})
		if err != nil {
			return BlogList{}, internal(ctx, "list", err)
		}
		tags, err := s.Tags(ctx)
		if err != nil {
			return BlogList{}, internal(ctx, "tags", err)
		}
		sizes, err := s.ImageSizes(ctx)
		if err != nil {
			return BlogList{}, internal(ctx, "sizes", err)
		}
		out := BlogList{Tag: in.Tag, Page: page, Total: total, Pages: max(1, int(math.Ceil(float64(total)/perPage))), Posts: []BlogCard{}, Tags: []BlogTag{}}
		for _, p := range posts {
			out.Posts = append(out.Posts, toCard(p, sizes))
		}
		for _, t := range tags {
			out.Tags = append(out.Tags, BlogTag{Tag: t.Tag, Count: t.Count})
		}
		return out, nil
	})

	rpc.Handle(API, ReadPost, func(ctx context.Context, slug string) (BlogPost, error) {
		s, err := store()
		if err != nil {
			return BlogPost{}, err
		}
		p, err := s.PostBySlug(ctx, slug, false)
		if err != nil {
			return BlogPost{}, internal(ctx, "post", err)
		}
		sizes, err := s.ImageSizes(ctx)
		if err != nil {
			return BlogPost{}, internal(ctx, "sizes", err)
		}
		r := blog.Markdown(p.Body, sizes)
		out := BlogPost{BlogCard: toCard(p, sizes), ID: p.ID, Blocks: toBlocks(r.Blocks), Updated: p.Updated.Format(time.RFC3339)}
		for _, h := range r.Headings {
			out.Headings = append(out.Headings, BlogHeading{Level: h.Level, ID: h.ID, Text: h.Text})
		}
		newer, older, err := s.Neighbours(ctx, p)
		if err != nil {
			return BlogPost{}, internal(ctx, "neighbours", err)
		}
		if newer != nil {
			out.Newer = &BlogLink{Slug: newer.Slug, Title: newer.Title}
		}
		if older != nil {
			out.Older = &BlogLink{Slug: older.Slug, Title: older.Title}
		}
		return out, nil
	})

	rpc.Handle(API, AdminState, func(ctx context.Context, _ struct{}) (AdminStatus, error) {
		s, err := store()
		if err != nil {
			return AdminStatus{}, err
		}
		has, err := s.HasAuthor(ctx)
		if err != nil {
			return AdminStatus{}, internal(ctx, "state", err)
		}
		out := AdminStatus{SignedIn: sessionOf(ctx).ok, NeedsSetup: !has}
		d, ok, err := s.TrustedDevice(ctx, sessionOf(ctx).device)
		if err != nil {
			return AdminStatus{}, internal(ctx, "state", err)
		}
		if ok {
			out.TrustedDevice, out.TrustedUntil = true, d.ExpiresAt.Format(time.RFC3339)
		}
		return out, nil
	})

	rpc.Handle(API, AdminSignIn, func(ctx context.Context, in SignInIn) (AdminStatus, error) {
		s, err := store()
		if err != nil {
			return AdminStatus{}, err
		}
		sess := sessionOf(ctx)
		now, err := s.SignInWithOptions(ctx, blogBackend.throttle, blog.SignInOptions{Password: in.Password, Code: in.Code, Trust: in.Trust,
			Agent: sess.agent, Device: sess.device, Session: sess.token})
		switch {
		case errors.Is(err, blog.ErrThrottled):
			return AdminStatus{}, throttled(ctx)
		case errors.Is(err, blog.ErrBadCredentials):
			blogBackend.log.WarnContext(ctx, "blog sign-in failed")
			return AdminStatus{}, rpc.Error(http.StatusUnauthorized, "bad_credentials", "The password or code is wrong.")
		case errors.Is(err, blog.ErrNoAuthor):
			return AdminStatus{NeedsSetup: true}, rpc.Error(http.StatusConflict, "needs_setup", "The editor isn't set up yet. Use the setup link from the server log.")
		case err != nil:
			return AdminStatus{}, internal(ctx, "signin", err)
		}
		blogBackend.log.InfoContext(ctx, "blog sign-in", "trusted", now.Trusted)
		return AdminStatus{SignedIn: true}, setSession(ctx, now)
	})

	rpc.Handle(API, AdminSignOut, func(ctx context.Context, _ struct{}) (AdminStatus, error) {
		s, err := store()
		if err != nil {
			return AdminStatus{}, err
		}
		if tok := sessionOf(ctx).token; tok != "" {
			_ = s.SignOut(ctx, tok)
		}
		// The device stays trusted: the next sign-in here takes the password.
		return AdminStatus{}, errors.Join(setCookie(ctx, AdminCookie, "", -1), setOwnerHint(ctx, -1))
	})

	rpc.Handle(API, AdminForgetDevice, func(ctx context.Context, _ struct{}) (AdminStatus, error) {
		s, err := store()
		if err != nil {
			return AdminStatus{}, err
		}
		// Its cookie is all it takes: someone who holds that could only sign in
		// with it, and can now do less.
		sess := sessionOf(ctx)
		d, ok, err := s.TrustedDevice(ctx, sess.device)
		if err != nil {
			return AdminStatus{}, internal(ctx, "device.forget", err)
		}
		if ok {
			if err := revokeDevice(ctx, s, d.ID); err != nil {
				return AdminStatus{}, err
			}
		}
		return AdminStatus{SignedIn: sess.ok}, setCookie(ctx, DeviceCookie, "", -1)
	})

	rpc.Handle(API, AdminSetupKey, func(ctx context.Context, token string) (SetupKey, error) {
		secret, ok := blogBackend.setup.Secret(token)
		if !ok {
			return SetupKey{}, errBadSetup
		}
		return setupKey(secret)
	})

	rpc.Handle(API, AdminSetup, func(ctx context.Context, in SetupIn) (AdminStatus, error) {
		s, err := store()
		if err != nil {
			return AdminStatus{}, err
		}
		secret, ok := blogBackend.setup.Secret(in.Token)
		if !ok {
			return AdminStatus{}, errBadSetup
		}
		fields := map[string]string{}
		if in.Password != in.Confirm {
			fields["confirm"] = "The two passwords don't match."
		}
		hash, err := blog.HashPassword(in.Password)
		if err != nil {
			fields["password"] = strings.TrimPrefix(err.Error(), "blog: ")
		}
		if !blog.MatchTOTP(secret, in.Code, time.Now().UTC()) {
			fields["code"] = "That code doesn't match. Check the app's clock and enter the current code."
		}
		if len(fields) > 0 {
			return AdminStatus{NeedsSetup: true}, rpc.Error(http.StatusUnprocessableEntity, "invalid", "Check the highlighted fields.", fields)
		}
		if err := s.SetAuthor(ctx, hash, secret); err != nil {
			return AdminStatus{}, internal(ctx, "setup", err)
		}
		blogBackend.setup.Spend()
		blogBackend.log.InfoContext(ctx, "blog author set up")
		// The code has been used: it doesn't sign anyone in as well.
		if err := s.SpendCode(ctx, in.Code); err != nil && !errors.Is(err, blog.ErrBadCredentials) {
			return AdminStatus{}, internal(ctx, "setup.code", err)
		}
		sess := sessionOf(ctx)
		now, err := s.StartSessionWithOptions(ctx, blog.SignInOptions{Trust: in.Trust, Agent: sess.agent, Device: sess.device, Session: sess.token})
		if err != nil {
			return AdminStatus{}, internal(ctx, "session", err)
		}
		return AdminStatus{SignedIn: true}, setSession(ctx, now)
	})

	rpc.Handle(API, AdminPosts, func(ctx context.Context, _ struct{}) ([]AdminPost, error) {
		s, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		posts, _, err := s.Posts(ctx, blog.ListQuery{WithDrafts: true, Limit: 200})
		if err != nil {
			return nil, internal(ctx, "posts", err)
		}
		out := []AdminPost{}
		for _, p := range posts {
			a := toAdmin(p)
			a.Body = ""
			out = append(out, a)
		}
		return out, nil
	})

	rpc.Handle(API, AdminPostByID, func(ctx context.Context, id int64) (AdminPost, error) {
		s, err := admin(ctx)
		if err != nil {
			return AdminPost{}, err
		}
		p, err := s.PostByID(ctx, id)
		if err != nil {
			return AdminPost{}, internal(ctx, "post", err)
		}
		return toAdmin(p), nil
	})

	rpc.Handle(API, AdminPreview, func(ctx context.Context, body string) (Preview, error) {
		s, err := admin(ctx)
		if err != nil {
			return Preview{}, err
		}
		if len(body) > blog.MaxBody {
			return Preview{}, rpc.Error(http.StatusRequestEntityTooLarge, "too_long", "The post is too long to preview.")
		}
		sizes, _ := s.ImageSizes(ctx)
		r := blog.Markdown(body, sizes)
		return Preview{Blocks: toBlocks(r.Blocks), Words: r.Words}, nil
	})

	rpc.Handle(API, AdminSave, func(ctx context.Context, in AdminPost) (AdminPost, error) {
		s, err := admin(ctx)
		if err != nil {
			return AdminPost{}, err
		}
		p := blog.Post{ID: in.ID, Title: strings.TrimSpace(in.Title), Summary: strings.TrimSpace(in.Summary), Body: in.Body,
			Cover: strings.TrimPrefix(in.Cover, blog.ImagePrefix), Tags: blog.NormalizeTags(in.Tags)}
		p.Slug = blog.Slugify(in.Slug)
		if p.Slug == "" {
			p.Slug = blog.Slugify(in.Title)
		}
		if in.Published != "" {
			if p.Published, err = time.Parse(time.RFC3339, in.Published); err != nil {
				return AdminPost{}, rpc.Error(http.StatusUnprocessableEntity, "invalid", "The publish date isn't valid.", map[string]string{"published": "Use a full date and time."})
			}
			p.Published = p.Published.UTC().Truncate(time.Second)
		}
		saved, err := s.SavePost(ctx, p)
		switch {
		case errors.Is(err, blog.ErrSlugTaken):
			return AdminPost{}, rpc.Error(http.StatusConflict, "slug_taken", "Another post already uses that address.", map[string]string{"slug": "Choose a different address."})
		case errors.Is(err, blog.ErrNotFound):
			return AdminPost{}, internal(ctx, "save", err)
		case err != nil && strings.HasPrefix(err.Error(), "blog:"):
			return AdminPost{}, internal(ctx, "save", err)
		case err != nil:
			// ValidatePost's messages are written for the author.
			return AdminPost{}, rpc.Error(http.StatusUnprocessableEntity, "invalid", strings.ReplaceAll(err.Error(), "\n", " "))
		}
		return toAdmin(saved), nil
	})

	rpc.Handle(API, AdminDelete, func(ctx context.Context, id int64) (struct{}, error) {
		s, err := admin(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.DeletePost(ctx, id); err != nil {
			return struct{}{}, internal(ctx, "delete", err)
		}
		return struct{}{}, nil
	})

	rpc.Handle(API, AdminImages, func(ctx context.Context, in BlogImagePageIn) (BlogImagePage, error) {
		s, err := admin(ctx)
		if err != nil {
			return BlogImagePage{}, err
		}
		res, err := s.ListImages(ctx, blog.ImageQuery{
			Query: in.Query,
			Tag:   in.Tag,
			Page:  in.Page,
			Limit: in.Limit,
		})
		if err != nil {
			return BlogImagePage{}, internal(ctx, "images", err)
		}
		out := BlogImagePage{
			Images: make([]BlogImage, 0, len(res.Images)),
			Total:  res.Total,
			Page:   res.Page,
			Pages:  res.Pages,
		}
		for _, im := range res.Images {
			out.Images = append(out.Images, toImage(im))
		}
		for _, t := range res.Tags {
			out.Tags = append(out.Tags, BlogTag{Tag: t.Tag, Count: t.Count})
		}
		return out, nil
	})

	rpc.Handle(API, AdminUpdateImage, func(ctx context.Context, in BlogImageMetaIn) (BlogImage, error) {
		s, err := admin(ctx)
		if err != nil {
			return BlogImage{}, err
		}
		im, err := s.UpdateImageMeta(ctx, in.Name, in.Label, in.Tags)
		switch {
		case errors.Is(err, blog.ErrNotFound):
			return BlogImage{}, rpc.Error(http.StatusNotFound, "not_found", "That picture doesn't exist.")
		case err != nil && strings.HasPrefix(err.Error(), "blog:"):
			return BlogImage{}, rpc.Error(http.StatusUnprocessableEntity, "invalid", strings.TrimPrefix(err.Error(), "blog: "))
		case err != nil:
			return BlogImage{}, internal(ctx, "updateImage", err)
		}
		return toImage(im), nil
	})

	rpc.Handle(API, AdminVideos, func(ctx context.Context, _ struct{}) ([]BlogVideoFile, error) {
		s, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		list, err := s.Videos(ctx)
		if err != nil {
			return nil, internal(ctx, "videos", err)
		}
		out := make([]BlogVideoFile, 0, len(list))
		for _, v := range list {
			out = append(out, BlogVideoFile{Name: v.Name, URL: blog.VideoPrefix + v.Name, Bytes: v.Bytes})
		}
		return out, nil
	})
	rpc.HandleUpload(API, AdminUploadVideo, func(ctx context.Context, f rpc.UploadedFile) (BlogVideoFile, error) {
		s, err := admin(ctx)
		if err != nil {
			return BlogVideoFile{}, err
		}
		defer f.Body.Close()
		v, err := s.SaveVideo(ctx, f.Body)
		if err != nil {
			if errors.Is(err, blog.ErrNotVideo) || strings.HasPrefix(err.Error(), "blog: the video") {
				return BlogVideoFile{}, rpc.Error(http.StatusUnprocessableEntity, "bad_video", strings.TrimPrefix(err.Error(), "blog: "))
			}
			return BlogVideoFile{}, internal(ctx, "upload video", err)
		}
		return BlogVideoFile{Name: v.Name, URL: blog.VideoPrefix + v.Name, Bytes: v.Bytes}, nil
	})
	rpc.HandleUpload(API, AdminUpload, func(ctx context.Context, f rpc.UploadedFile) (BlogImage, error) {
		s, err := admin(ctx)
		if err != nil {
			return BlogImage{}, err
		}
		defer f.Body.Close()
		im, err := s.SaveImage(ctx, f.Body, f.Fields["alt"])
		if err != nil {
			if errors.Is(err, blog.ErrNotImage) || strings.HasPrefix(err.Error(), "blog: the picture") {
				return BlogImage{}, rpc.Error(http.StatusUnprocessableEntity, "bad_image", strings.TrimPrefix(err.Error(), "blog: "))
			}
			return BlogImage{}, internal(ctx, "upload", err)
		}
		return toImage(im), nil
	})
}

var errBadSetup = rpc.Error(http.StatusForbidden, "bad_setup", "This setup link has expired or was already used. Restart the server for a new one, or sign in.")

// setSession gives the browser its session, and what goes with it. Unless the
// device is trusted, the cookie goes when the browser closes.
func setSession(ctx context.Context, in blog.SignedIn) error {
	age := cookieAge(in.Trusted, in.Expires)
	err := errors.Join(setCookie(ctx, AdminCookie, in.Token, age), setOwnerHint(ctx, age))
	if in.Device != "" {
		err = errors.Join(err, setCookie(ctx, DeviceCookie, in.Device, age))
	}
	return err
}

// cookieAge is a session cookie's MaxAge: none, or what is left of the
// device's 30 days.
func cookieAge(trusted bool, until time.Time) int {
	if !trusted {
		return 0
	}
	return max(1, int(math.Ceil(time.Until(until).Seconds())))
}

// setCookie sets a cookie that only the server reads, with an age of -1 to
// take it back. Secure is said here because rpc.SetCookie leaves it off on
// localhost, where browsers accept it too.
func setCookie(ctx context.Context, name, value string, age int) error {
	return rpc.SetCookie(ctx, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

// setOwnerHint sets OwnerCookie, which page scripts read, for as long as the
// session.
func setOwnerHint(ctx context.Context, age int) error {
	return rpc.SetClientCookie(ctx, &http.Cookie{Name: OwnerCookie, Value: "1", Path: "/", MaxAge: age, SameSite: http.SameSiteLaxMode})
}

// throttled is the answer while guessing is locked, with how long that lasts.
func throttled(ctx context.Context) error {
	wait := blogBackend.throttle.RetryAfter(time.Now().UTC())
	_ = rpc.ResponseHeader(ctx, "Retry-After", fmt.Sprint(int(wait.Seconds())+1))
	return rpc.Error(http.StatusTooManyRequests, "throttled",
		fmt.Sprintf("Too many attempts. Try again in %d minute(s).", int(wait.Minutes())+1))
}

// revokeDevice stops trusting a device, or all of them with an id of 0, and
// ends what was signed in there. Whoever asks from such a device stays signed
// in, for as long as a browser that never was one.
func revokeDevice(ctx context.Context, s *blog.Store, id int64) error {
	sess := sessionOf(ctx)
	if sess.ok {
		own, err := s.DetachSession(ctx, sess.token, id)
		if err != nil {
			return internal(ctx, "device.detach", err)
		}
		if own {
			if err := setSession(ctx, blog.SignedIn{Token: sess.token}); err != nil {
				return internal(ctx, "device.cookie", err)
			}
		}
	}
	var err error
	if id == 0 {
		err = s.RevokeAllTrustedDevices(ctx)
	} else {
		err = s.RevokeTrustedDevice(ctx, id)
	}
	if err != nil {
		return internal(ctx, "device.revoke", err)
	}
	blogBackend.log.InfoContext(ctx, "trusted device revoked", "id", id)
	if _, ok, err := s.TrustedDevice(ctx, sess.device); err == nil && !ok && sess.device != "" {
		return setCookie(ctx, DeviceCookie, "", -1)
	}
	return nil
}

func toCard(p blog.Post, sizes map[string][2]int) BlogCard {
	c := BlogCard{Slug: p.Slug, Title: p.Title, Summary: p.Summary, Date: p.Published.Format(time.RFC3339), Tags: p.Tags,
		Minutes: max(1, int(math.Round(float64(len(strings.Fields(p.Body)))/220)))}
	if c.Summary == "" {
		c.Summary = blog.Excerpt(p.Body, 220)
	}
	if p.Cover != "" {
		c.Cover = blog.ImagePrefix + p.Cover
		wh := sizes[p.Cover]
		c.CoverW, c.CoverH = wh[0], wh[1]
		if c.CoverW > blog.DisplayWidth {
			c.CoverSmall = blog.ImagePrefix + blog.DisplayName(p.Cover)
		}
	}
	return c
}

func toAdmin(p blog.Post) AdminPost {
	// The editor works with picture URLs; the store keeps names.
	a := AdminPost{ID: p.ID, Slug: p.Slug, Title: p.Title, Summary: p.Summary, Body: p.Body, Tags: p.Tags,
		Updated: p.Updated.Format(time.RFC3339), Words: len(strings.Fields(p.Body))}
	if p.Cover != "" {
		a.Cover = blog.ImagePrefix + p.Cover
	}
	if !p.Published.IsZero() {
		a.Published = p.Published.Format(time.RFC3339)
	}
	return a
}

func toChart(c *blog.Chart) *BlogChart {
	out := &BlogChart{Type: c.Type, Title: c.Title, Caption: c.Caption, XTitle: c.XTitle, YTitle: c.YTitle, Unit: c.Unit, Labels: c.Labels,
		Stacked: c.Stacked, Horizontal: c.Horizontal, Values: c.Values, Curve: c.Curve, Min: c.Min, Max: c.Max, HasDomain: c.HasDomain,
		Error: c.Error, Source: c.Source}
	for _, s := range c.Series {
		cs := BlogChartSeries{Name: s.Name, Values: make([]*float64, len(s.Values))}
		for i, v := range s.Values {
			if !math.IsNaN(v) {
				cs.Values[i] = &v
			}
		}
		out.Series = append(out.Series, cs)
	}
	return out
}

func toImage(im blog.Image) BlogImage {
	return BlogImage{Name: im.Name, URL: blog.ImagePrefix + im.Name, Width: im.Width, Height: im.Height, Alt: im.Alt, Label: im.Label, Tags: im.Tags}
}

// setupKey groups the secret for typing and draws its QR code as one SVG
// path, so the page needs no image and no script beyond the app.
func setupKey(secret []byte) (SetupKey, error) {
	uri := blog.TOTPURI(secret, "earlcameron.com", "editor")
	code, err := qr.Encode(uri, qr.M)
	if err != nil {
		return SetupKey{}, internal(context.Background(), "qr", err)
	}
	const quiet = 4
	var d strings.Builder
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&d, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	key := blog.TOTPKey(secret)
	var grouped []string
	for i := 0; i < len(key); i += 4 {
		grouped = append(grouped, key[i:min(i+4, len(key))])
	}
	return SetupKey{Key: strings.Join(grouped, " "), URI: uri, QR: d.String(), Size: code.Size + 2*quiet}, nil
}

// toBlocks turns rendered blocks into API blocks. Uploaded pictures wider
// than the text column get their smaller copy for the page.
func toBlocks(in []blog.Block) []BlogBlock {
	out := make([]BlogBlock, 0, len(in))
	for _, b := range in {
		switch {
		case b.Code != nil:
			c := &BlogCode{Lang: b.Code.Lang, Label: b.Code.Label, Title: b.Code.Title, Text: b.Code.Text, Marked: b.Code.Marked}
			for _, l := range b.Code.Lines {
				line := make([]BlogTok, len(l))
				for i, tk := range l {
					line[i] = BlogTok{C: tk.Class, T: tk.Text}
				}
				c.Lines = append(c.Lines, line)
			}
			out = append(out, BlogBlock{Kind: "code", Code: c})
			continue
		case b.Chart != nil:
			out = append(out, BlogBlock{Kind: "chart", Chart: toChart(b.Chart)})
			continue
		case b.Media == nil:
			out = append(out, BlogBlock{HTML: b.HTML})
			continue
		case b.Media.Video != nil:
			v := b.Media.Video
			out = append(out, BlogBlock{Kind: "video", Video: &BlogVideo{Provider: v.Provider, Src: v.Src, Embed: v.EmbedURL(), Poster: v.PosterURL(),
				Vertical: v.Vertical, Alt: v.Alt, Caption: v.Caption}})
			continue
		}
		bb := BlogBlock{Kind: string(b.Media.Kind)}
		for _, p := range b.Media.Pictures {
			pic := BlogPic{Src: p.Src, Alt: p.Alt, Caption: p.Caption, W: p.Width, H: p.Height}
			if name, ok := strings.CutPrefix(p.Src, blog.ImagePrefix); ok && p.Width > blog.DisplayWidth && blog.ValidImageName(name) {
				pic.Small = blog.ImagePrefix + blog.DisplayName(name)
			}
			bb.Pics = append(bb.Pics, pic)
		}
		out = append(out, bb)
	}
	return out
}
