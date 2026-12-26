package ui

import (
	"errors"

	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// API is the site's RPC registry: the blog's public reads and the editor.
// Declarations live here so the server and the Wasm client share them; the
// handlers are server-only (blog_server.go).
var API = rpc.NewRegistry()

// OwnerCookie marks a browser where the owner is signed in, so the menu can
// show a link to the chat. It holds no secret and opens nothing: AdminCookie
// does that, and page scripts can't read it.
const OwnerCookie = "ec_owner"

// Public reads. GET is allowed so a browser or CDN can cache them.
var (
	ListPosts = rpc.Query[BlogListIn, BlogList](API, "blog.list", rpc.AllowGET())
	ReadPost  = rpc.Query[string, BlogPost](API, "blog.post", rpc.AllowGET())
)

// The editor. Every admin.* procedure but the sign-in ones needs a session
// (enforced by middleware on the server).
var (
	AdminState       = rpc.Query[struct{}, AdminStatus](API, "admin.state")
	AdminPosts       = rpc.Query[struct{}, []AdminPost](API, "admin.posts")
	AdminPostByID    = rpc.Query[int64, AdminPost](API, "admin.post")
	AdminImages      = rpc.Query[BlogImagePageIn, BlogImagePage](API, "admin.images")
	AdminUpdateImage = rpc.Action[BlogImageMetaIn, BlogImage](API, "admin.updateImage")
	AdminVideos      = rpc.Query[struct{}, []BlogVideoFile](API, "admin.videos")
	AdminPreview     = rpc.Query[string, Preview](API, "admin.preview")
	AdminSetupKey    = rpc.Query[string, SetupKey](API, "admin.setupKey")

	AdminSignIn  = rpc.Action[SignInIn, AdminStatus](API, "admin.signIn")
	AdminSignOut = rpc.Action[struct{}, AdminStatus](API, "admin.signOut")
	// AdminForgetDevice stops trusting the browser that asks, signed in or not.
	AdminForgetDevice = rpc.Action[struct{}, AdminStatus](API, "admin.forgetDevice")
	AdminSetup   = rpc.Action[SetupIn, AdminStatus](API, "admin.setup")
	AdminSave    = rpc.Action[AdminPost, AdminPost](API, "admin.save")
	AdminDelete  = rpc.Action[int64, struct{}](API, "admin.delete")

	AdminUpload = rpc.UploadProc[BlogImage](API, "admin.upload",
		rpc.WithMaxUploadBytes(20<<20),
		rpc.WithAllowedContentTypes("image/jpeg", "image/png", "image/gif", "image/webp"))
	AdminUploadVideo = rpc.UploadProc[BlogVideoFile](API, "admin.uploadVideo",
		rpc.WithMaxUploadBytes(200<<20),
		rpc.WithAllowedContentTypes("video/mp4", "video/webm"))
)

// BlogListIn selects a page of the public list.
type BlogListIn struct {
	Tag  string `json:"tag,omitempty"`
	Page int    `json:"page,omitempty"` // 1-based
}

// BlogCard is a post as the list shows it.
type BlogCard struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Date    string   `json:"date"` // RFC 3339, the publish time
	Tags    []string `json:"tags,omitempty"`
	Cover   string   `json:"cover,omitempty"` // image URL
	CoverW  int      `json:"coverW,omitempty"`
	CoverH  int      `json:"coverH,omitempty"`
	// CoverSmall is the cover's 1200-pixel copy, when it has one.
	CoverSmall string `json:"coverSmall,omitempty"`
	Minutes    int    `json:"minutes"` // reading time
}

// BlogList is one page of the public list.
type BlogList struct {
	Posts []BlogCard `json:"posts"`
	Tags  []BlogTag  `json:"tags"`
	Tag   string     `json:"tag,omitempty"`
	Page  int        `json:"page"`
	Pages int        `json:"pages"`
	Total int        `json:"total"`
}

// BlogTag is a tag and how many posts carry it.
type BlogTag struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// BlogPost is one published post, rendered on the server.
type BlogPost struct {
	BlogCard
	ID       int64         `json:"id,omitempty"`
	Blocks   []BlogBlock   `json:"blocks"`
	Updated  string        `json:"updated"`
	Headings []BlogHeading `json:"headings,omitempty"`
	Newer    *BlogLink     `json:"newer,omitempty"`
	Older    *BlogLink     `json:"older,omitempty"`
}

// BlogHeading is an h2 or h3 in a post, for the contents list.
type BlogHeading struct {
	Level int    `json:"level"`
	ID    string `json:"id"`
	Text  string `json:"text"`
}

// BlogLink points to a neighbouring post.
type BlogLink struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

// AdminStatus is what the editor knows about the visitor.
type AdminStatus struct {
	SignedIn   bool `json:"signedIn"`
	NeedsSetup bool `json:"needsSetup"`

	TrustedDevice bool   `json:"trustedDevice,omitempty"` // this browser needs no code
	TrustedUntil  string `json:"trustedUntil,omitempty"`  // RFC 3339
}

// AdminPost is a post as the editor sees it, draft or not.
type AdminPost struct {
	ID        int64    `json:"id,omitempty"`
	Slug      string   `json:"slug"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	Body      string   `json:"body,omitempty"` // left out of the list
	Cover     string   `json:"cover,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Published string   `json:"published,omitempty"` // RFC 3339; empty for a draft
	Updated   string   `json:"updated,omitempty"`
	Words     int      `json:"words,omitempty"`
}

// Draft reports whether the post is unpublished.
func (p AdminPost) Draft() bool { return p.Published == "" }

// BlogImage is an uploaded picture.
type BlogImage struct {
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Width  int      `json:"width"`
	Height int      `json:"height"`
	Alt    string   `json:"alt,omitempty"`
	Label  string   `json:"label,omitempty"`
	Tags   []string `json:"tags,omitempty"`
}

// BlogImagePageIn selects a paginated slice of uploaded pictures.
type BlogImagePageIn struct {
	Query string `json:"query,omitempty"`
	Tag   string `json:"tag,omitempty"`
	Page  int    `json:"page,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

// BlogImagePage is one page of the image library plus its tag counts.
type BlogImagePage struct {
	Images []BlogImage `json:"images"`
	Total  int         `json:"total"`
	Page   int         `json:"page"`
	Pages  int         `json:"pages"`
	Tags   []BlogTag   `json:"tags,omitempty"`
}

// BlogImageMetaIn updates a picture's label and tags.
type BlogImageMetaIn struct {
	Name  string   `json:"name"`
	Label string   `json:"label"`
	Tags  []string `json:"tags"`
}

// Preview is a post body rendered by the same code as the public page.
type Preview struct {
	Blocks []BlogBlock `json:"blocks"`
	Words  int         `json:"words"`
}

// BlogBlock is a run of post HTML, or a figure, banner, gallery, video,
// code block or chart.
type BlogBlock struct {
	HTML  string     `json:"html,omitempty"`
	Kind  string     `json:"kind,omitempty"` // figure, banner, gallery, video, code or chart; empty for HTML
	Pics  []BlogPic  `json:"pics,omitempty"`
	Video *BlogVideo `json:"video,omitempty"`
	Code  *BlogCode  `json:"code,omitempty"`
	Chart *BlogChart `json:"chart,omitempty"`
}

// BlogVideo is a video file or a YouTube or Vimeo embed. Embed is the
// player address, loaded only when the reader presses play; Src is the
// file, or the provider's page for readers without the client.
type BlogVideo struct {
	Provider string `json:"provider,omitempty"` // youtube, vimeo, or empty for a file
	Src      string `json:"src"`
	Embed    string `json:"embed,omitempty"`
	Poster   string `json:"poster,omitempty"`
	Vertical bool   `json:"vertical,omitempty"`
	Alt      string `json:"alt,omitempty"`
	Caption  string `json:"caption,omitempty"`
}

// BlogCode is a highlighted code block: lines of classed tokens (see
// blog.Token for the classes) and the plain text for Copy.
type BlogCode struct {
	Lang   string      `json:"lang,omitempty"`
	Label  string      `json:"label,omitempty"`
	Title  string      `json:"title,omitempty"`
	Text   string      `json:"text"`
	Lines  [][]BlogTok `json:"lines"`
	Marked []int       `json:"marked,omitempty"`
}

// BlogTok is a run of code and its class.
type BlogTok struct {
	C string `json:"c,omitempty"`
	T string `json:"t"`
}

// BlogChart is a chart from a chart fence. A missing value is null. When
// Error is set the chart can't be drawn and Source is shown instead.
type BlogChart struct {
	Type       string            `json:"type"`
	Title      string            `json:"title,omitempty"`
	Caption    string            `json:"caption,omitempty"`
	XTitle     string            `json:"x,omitempty"`
	YTitle     string            `json:"y,omitempty"`
	Unit       string            `json:"unit,omitempty"`
	Labels     []string          `json:"labels,omitempty"`
	Series     []BlogChartSeries `json:"series,omitempty"`
	Stacked    bool              `json:"stacked,omitempty"`
	Horizontal bool              `json:"horizontal,omitempty"`
	Values     bool              `json:"values,omitempty"`
	Curve      string            `json:"curve,omitempty"`
	Min        float64           `json:"min,omitempty"`
	Max        float64           `json:"max,omitempty"`
	HasDomain  bool              `json:"hasDomain,omitempty"`
	Error      string            `json:"error,omitempty"`
	Source     string            `json:"source,omitempty"`
}

// BlogChartSeries is one column of a chart's table.
type BlogChartSeries struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
}

// BlogVideoFile is an uploaded video.
type BlogVideoFile struct {
	Name  string `json:"name"`
	URL   string `json:"url"`
	Bytes int64  `json:"bytes"`
}

// BlogPic is a picture in a block. Small is the copy for the text column,
// when there is one; Src is the full size, for the viewer.
type BlogPic struct {
	Src     string `json:"src"`
	Small   string `json:"small,omitempty"`
	Alt     string `json:"alt,omitempty"`
	Caption string `json:"caption,omitempty"`
	W       int    `json:"w,omitempty"`
	H       int    `json:"h,omitempty"`
}

// SignInIn is the sign-in form.
type SignInIn struct {
	Password string `json:"password"`
	Code     string `json:"code"`            // a trusted device may leave it out
	Trust    bool   `json:"trust,omitempty"` // trust this browser for 30 days; takes a code
}

// SetupKey is the authenticator secret offered during setup.
type SetupKey struct {
	Key  string `json:"key"`  // base32, grouped for typing
	URI  string `json:"uri"`  // otpauth://
	QR   string `json:"qr"`   // SVG path data for the QR code, one unit per module
	Size int    `json:"size"` // modules per side, quiet zone included
}

// SetupIn is the setup form.
type SetupIn struct {
	Token    string `json:"token"`
	Password string `json:"password"`
	Confirm  string `json:"confirm"`
	Code     string `json:"code"`
	Trust    bool   `json:"trust,omitempty"`
}

// statusOf returns the HTTP status of an RPC error, or 0.
func statusOf(err error) int {
	var se *rpc.StatusError
	if errors.As(err, &se) {
		return se.Status
	}
	return 0
}

// messageOf is the text of an RPC error for the person at the keyboard.
func messageOf(err error) string {
	var se *rpc.StatusError
	if errors.As(err, &se) && se.Message != "" {
		return se.Message
	}
	return "Something went wrong. Try again."
}

// asStatus finds an RPC status error in err's chain.
func asStatus(err error, target **rpc.StatusError) bool { return errors.As(err, target) }

// slugify suggests a post address from its title as it is typed. The server
// normalises it again on save (blog.Slugify); this copy stays small enough
// for the Wasm client: Latin letters lose their accents, anything else that
// isn't a letter or digit becomes a hyphen.
func slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if i := strings.IndexRune(accented, r); i >= 0 {
			r = rune(plain[i/2]) // every accented letter is two bytes
		}
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		default:
			dash = true
		}
		if b.Len() >= 80 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

const (
	accented = "àáâãäåèéêëìíîïòóôõöùúûüñçýÿ"
	plain    = "aaaaaaeeeeiiiiooooouuuuncyy"
)
