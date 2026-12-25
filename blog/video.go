//go:build !js || !wasm

package blog

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Video is a video in a post, written like a picture on a line of its own:
//
//	![What the video shows](https://www.youtube.com/watch?v=dQw4w9WgXcQ "Caption")
//	![What the video shows](https://vimeo.com/76979871)
//	![What the video shows](/blog/video/abc….mp4 "Caption")
//
// YouTube and Vimeo links become an embed that loads nothing from the
// provider until the reader presses play; a video file (an upload, or any
// .mp4 or .webm address) plays in the page's own player.
type Video struct {
	Provider string // "youtube", "vimeo" or "" for a file
	ID       string // the provider's video id
	Hash     string // Vimeo's privacy hash for unlisted videos
	Start    int    // seconds into the video to start
	Vertical bool   // a YouTube Short: 9:16
	Src      string // the file, or the provider's page for the no-script link
	Alt      string
	Caption  string
	Width    int
	Height   int
}

// VideoPrefix is where uploaded videos are served.
const VideoPrefix = "/blog/video/"

var (
	youtubeID      = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	vimeoID        = regexp.MustCompile(`^[0-9]{6,12}$`)
	vimeoHash      = regexp.MustCompile(`^[0-9a-f]{6,20}$`)
	timeParts      = regexp.MustCompile(`^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s?)?$`)
	urlCandidateRE = regexp.MustCompile(`https?://[^\s)"'<>]+`)
)

// ParseVideo reports whether an address is a video this blog can play.
func ParseVideo(dest string) (Video, bool) {
	if p := strings.ToLower(strings.SplitN(dest, "?", 2)[0]); strings.HasSuffix(p, ".mp4") || strings.HasSuffix(p, ".webm") || strings.HasSuffix(p, ".m4v") {
		if strings.HasPrefix(dest, "/") || strings.HasPrefix(dest, "https://") {
			return Video{Src: dest}, true
		}
		return Video{}, false
	}
	u, err := url.Parse(dest)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return Video{}, false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	host = strings.TrimPrefix(host, "m.")
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	q := u.Query()
	switch host {
	case "youtube.com", "youtube-nocookie.com", "music.youtube.com", "youtu.be":
		v := Video{Provider: "youtube"}
		switch {
		case host == "youtu.be" && len(parts) >= 1:
			v.ID = parts[0]
		case parts[0] == "watch":
			v.ID = q.Get("v")
		case len(parts) >= 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live" || parts[0] == "v"):
			v.ID, v.Vertical = parts[1], parts[0] == "shorts"
		}
		if !youtubeID.MatchString(v.ID) {
			return Video{}, false
		}
		v.Start = seconds(q.Get("t"))
		if v.Start == 0 {
			v.Start = seconds(q.Get("start"))
		}
		v.Src = "https://www.youtube.com/watch?v=" + v.ID
		if v.Start > 0 {
			v.Src += "&t=" + strconv.Itoa(v.Start) + "s"
		}
		return v, true
	case "vimeo.com", "player.vimeo.com":
		v := Video{Provider: "vimeo"}
		if host == "player.vimeo.com" && len(parts) >= 2 && parts[0] == "video" {
			parts = parts[1:]
			v.Hash = q.Get("h")
		}
		v.ID = parts[0]
		if len(parts) >= 2 && vimeoHash.MatchString(parts[1]) {
			v.Hash = parts[1]
		}
		if !vimeoID.MatchString(v.ID) || (v.Hash != "" && !vimeoHash.MatchString(v.Hash)) {
			return Video{}, false
		}
		if t := u.Fragment; strings.HasPrefix(t, "t=") {
			v.Start = seconds(t[2:])
		}
		v.Src = "https://vimeo.com/" + v.ID
		if v.Hash != "" {
			v.Src += "/" + v.Hash
		}
		return v, true
	}
	return Video{}, false
}

// seconds reads 90, 90s, 1m30s or 1h2m3s.
func seconds(s string) int {
	m := timeParts.FindStringSubmatch(strings.ToLower(s))
	if s == "" || m == nil {
		return 0
	}
	n := 0
	for i, mult := range []int{3600, 60, 1} {
		if v, err := strconv.Atoi(m[i+1]); err == nil {
			n += v * mult
		}
	}
	return n
}

// EmbedURL is the address the player frame loads once the reader presses
// play. YouTube's privacy-enhanced host sets no cookies until playback;
// Vimeo is asked not to track (dnt).
func (v Video) EmbedURL() string {
	switch v.Provider {
	case "youtube":
		u := "https://www.youtube-nocookie.com/embed/" + v.ID + "?autoplay=1&rel=0&playsinline=1"
		if v.Start > 0 {
			u += "&start=" + strconv.Itoa(v.Start)
		}
		return u
	case "vimeo":
		u := "https://player.vimeo.com/video/" + v.ID + "?autoplay=1&dnt=1"
		if v.Hash != "" {
			u += "&h=" + v.Hash
		}
		if v.Start > 0 {
			u += "#t=" + strconv.Itoa(v.Start) + "s"
		}
		return u
	}
	return ""
}

// PosterURL is the still shown before play: a YouTube thumbnail, fetched
// and kept by this server so the page asks nothing of YouTube until play.
// Vimeo needs an API call for one, so its embeds show a plain frame.
func (v Video) PosterURL() string {
	if v.Provider == "youtube" {
		return "/blog/embed/youtube/" + v.ID + ".jpg"
	}
	return ""
}

// ValidYouTubeID reports whether id looks like a YouTube video id.
func ValidYouTubeID(id string) bool { return youtubeID.MatchString(id) }

// bodyHasYouTubeID reports whether body contains a YouTube URL referencing id.
func bodyHasYouTubeID(body, id string) bool {
	for _, raw := range urlCandidateRE.FindAllString(body, -1) {
		if !strings.Contains(raw, id) {
			continue
		}
		if v, ok := ParseVideo(raw); ok && v.Provider == "youtube" && v.ID == id {
			return true
		}
	}
	return false
}
