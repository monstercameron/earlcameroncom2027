//go:build !js || !wasm

package watch

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

const (
	scanVersion      = 4
	maxSubtitleBytes = 5 << 20
	// An upload that receives nothing for a minute is dropped, so a part this old
	// was left by a server that stopped.
	stalePartMaxAge = 10 * time.Minute
	// How much room an upload of unknown size asks for at a time.
	reserveStep = 16 << 20
)

var (
	videoExts    = map[string]bool{".mp4": true, ".m4v": true, ".mov": true, ".webm": true, ".mkv": true}
	subtitleExts = map[string]bool{".vtt": true, ".srt": true}
	imageExts    = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}
	hlsExts      = map[string]bool{".m3u8": true, ".m4s": true, ".mp4": true, ".ts": true, ".aac": true, ".vtt": true, ".webvtt": true}
)

var mediaContentTypes = map[string]string{
	".mp4":    "video/mp4",
	".m4v":    "video/mp4",
	".mov":    "video/quicktime",
	".webm":   "video/webm",
	".mkv":    "video/x-matroska",
	".m3u8":   "application/vnd.apple.mpegurl",
	".m4s":    "video/iso.segment",
	".ts":     "video/mp2t",
	".aac":    "audio/aac",
	".vtt":    "text/vtt; charset=utf-8",
	".webvtt": "text/vtt; charset=utf-8",
	".srt":    "text/vtt; charset=utf-8",
	".jpg":    "image/jpeg",
	".jpeg":   "image/jpeg",
	".png":    "image/png",
	".webp":   "image/webp",
}

var textSubtitleCodecs = map[string]bool{
	"subrip": true, "srt": true, "ass": true, "ssa": true, "webvtt": true, "mov_text": true, "text": true,
}

var iso3to2 = map[string]string{
	"eng": "en", "spa": "es", "fre": "fr", "fra": "fr", "ger": "de", "deu": "de", "ita": "it",
	"por": "pt", "jpn": "ja", "kor": "ko", "chi": "zh", "zho": "zh", "ara": "ar", "rus": "ru",
	"dut": "nl", "nld": "nl", "pol": "pl", "tur": "tr", "vie": "vi", "tha": "th", "ind": "id",
	"hin": "hi", "heb": "he", "ukr": "uk", "swe": "sv", "nor": "no", "nob": "nb", "dan": "da",
	"fin": "fi", "cze": "cs", "ces": "cs", "hun": "hu", "rum": "ro", "ron": "ro", "gre": "el",
	"ell": "el", "bul": "bg", "hrv": "hr", "msa": "ms", "may": "ms", "fil": "fil", "tgl": "tl",
}

var langDisplayNames = map[string]string{
	"en": "English", "es": "Spanish", "fr": "French", "de": "German", "it": "Italian",
	"pt": "Portuguese", "ja": "Japanese", "ko": "Korean", "zh": "Chinese", "ar": "Arabic",
	"ru": "Russian", "nl": "Dutch", "pl": "Polish", "tr": "Turkish", "vi": "Vietnamese",
	"th": "Thai", "id": "Indonesian", "hi": "Hindi", "he": "Hebrew", "uk": "Ukrainian",
	"sv": "Swedish", "no": "Norwegian", "da": "Danish", "fi": "Finnish", "cs": "Czech",
	"hu": "Hungarian", "ro": "Romanian", "el": "Greek", "fil": "Filipino",
}

// MediaRecord is the internal database record for a video in the media folder or YouTube.
type MediaRecord struct {
	ID            string
	RelPath       string
	Kind          string // "file", "hls", "youtube"
	Title         string
	Duration      float64
	Width         int
	Height        int
	Container     string
	VCodec        string
	ACodec        string
	Size          int64
	Bitrate       int64
	Compat        MediaCompat
	Notes         []string
	Faststart     bool
	Sig           string
	Captions      []CaptionRef
	Poster        string
	AddedAt       int64
	LastWatchedAt int64
	YouTubeID     string
}

// ScanError describes one file that failed or warned during ScanLibrary.
type ScanError struct {
	File    string `json:"file"`
	Message string `json:"message"`
}

// ScanResult summarizes one library scan pass.
type ScanResult struct {
	Total   int         `json:"total"`
	Added   int         `json:"added"`
	Removed int         `json:"removed"`
	Errors  []ScanError `json:"errors,omitempty"`
}

type probeSubtitle struct {
	Index  int
	Codec  string
	Lang   string
	Title  string
	Forced bool
	SDH    bool
}

type probeResult struct {
	Duration  float64
	Width     int
	Height    int
	Container string
	VCodec    string
	PixFmt    string
	ACodec    string
	Bitrate   int64
	Subtitles []probeSubtitle
	Fallback  bool // true when ffprobe wasn't installed
}

var (
	reEightBitPixFmt = regexp.MustCompile(`^yuvj?4[24][0-4]p$`)
	reLangVariant    = regexp.MustCompile(`(?i)^(.+?)-(sdh|forced|cc)(\d*)$`)
	reLangCode       = regexp.MustCompile(`(?i)^[a-z]{2,3}(-[a-z0-9]{2,8})?$`)
	reMasterPlaylist = regexp.MustCompile(`(?i)^(master|index)\.m3u8$`)
	reSRTTimestamp   = regexp.MustCompile(`(\d{2}:\d{2}:\d{2}),(\d{3})`)
	reBadFileChars   = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	reValidLangParam = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,2}$`)
)

// localOnly goes before the input of ffmpeg and ffprobe. A file that says it is
// a video may be a playlist, whose entries are addresses to fetch.
var localOnly = []string{"-protocol_whitelist", "file,crypto,data"}

func ffprobeBinary() string {
	if p := strings.TrimSpace(os.Getenv("FFPROBE_PATH")); p != "" {
		return p
	}
	return "ffprobe"
}

func ffmpegBinary() string {
	if p := strings.TrimSpace(os.Getenv("FFMPEG_PATH")); p != "" {
		return p
	}
	return "ffmpeg"
}

func probeMedia(ctx context.Context, file string, hls bool) (probeResult, error) {
	pctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	args := append(slices.Clone(localOnly), "-v", "error", "-print_format", "json", "-show_format", "-show_streams")
	if hls {
		args = append(args, "-allowed_extensions", "ALL")
	}
	args = append(args, file)
	cmd := exec.CommandContext(pctx, ffprobeBinary(), args...)
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return probeResult{Fallback: true}, nil
		}
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && errors.Is(pathErr.Err, os.ErrNotExist) {
			return probeResult{Fallback: true}, nil
		}
		return probeResult{}, fmt.Errorf("ffprobe unreadable: %w", err)
	}
	var parsed struct {
		Format struct {
			Duration   string `json:"duration"`
			BitRate    string `json:"bit_rate"`
			FormatName string `json:"format_name"`
		} `json:"format"`
		Streams []struct {
			Index       int    `json:"index"`
			CodecType   string `json:"codec_type"`
			CodecName   string `json:"codec_name"`
			Width       int    `json:"width"`
			Height      int    `json:"height"`
			PixFmt      string `json:"pix_fmt"`
			Duration    string `json:"duration"`
			Disposition struct {
				AttachedPic     int `json:"attached_pic"`
				Forced          int `json:"forced"`
				HearingImpaired int `json:"hearing_impaired"`
			} `json:"disposition"`
			Tags struct {
				Language string `json:"language"`
				Title    string `json:"title"`
			} `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return probeResult{}, fmt.Errorf("ffprobe json: %w", err)
	}
	var res probeResult
	hasVideo := false
	for _, st := range parsed.Streams {
		switch st.CodecType {
		case "video":
			if st.Disposition.AttachedPic != 0 {
				continue
			}
			// A stream lists every quality it has; it is as good as its best.
			if hasVideo && hls && st.Height > res.Height {
				res.Width, res.Height = st.Width, st.Height
			}
			if !hasVideo {
				hasVideo = true
				res.Width = st.Width
				res.Height = st.Height
				res.VCodec = st.CodecName
				res.PixFmt = st.PixFmt
				if res.Duration == 0 && st.Duration != "" {
					res.Duration, _ = strconv.ParseFloat(st.Duration, 64)
				}
			}
		case "audio":
			if res.ACodec == "" {
				res.ACodec = st.CodecName
			}
		case "subtitle":
			codec := strings.ToLower(st.CodecName)
			if !textSubtitleCodecs[codec] {
				continue
			}
			rawLang := strings.ToLower(strings.TrimSpace(st.Tags.Language))
			lang := iso3to2[rawLang]
			if lang == "" && reLangCode.MatchString(rawLang) && rawLang != "und" {
				lang = rawLang
			}
			title := strings.TrimSpace(st.Tags.Title)
			lowTitle := strings.ToLower(title)
			forced := st.Disposition.Forced != 0 || strings.Contains(lowTitle, "forced")
			sdh := st.Disposition.HearingImpaired != 0 || strings.Contains(lowTitle, "sdh") || strings.Contains(lowTitle, "hearing") || strings.Contains(lowTitle, "cc")
			res.Subtitles = append(res.Subtitles, probeSubtitle{
				Index:  st.Index,
				Codec:  codec,
				Lang:   lang,
				Title:  title,
				Forced: forced,
				SDH:    sdh,
			})
		}
	}
	if !hasVideo {
		return probeResult{}, errors.New("no video stream found")
	}
	if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && d > 0 {
		res.Duration = d
	}
	if res.Duration <= 0 {
		return probeResult{}, errors.New("no valid duration")
	}
	res.Container = parsed.Format.FormatName
	res.Bitrate, _ = strconv.ParseInt(parsed.Format.BitRate, 10, 64)
	return res, nil
}

func extractEmbeddedSubtitles(ctx context.Context, videoFile, folder, stem string, subs []probeSubtitle) bool {
	if len(subs) == 0 {
		return false
	}
	ectx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	args := append(slices.Clone(localOnly), "-v", "error", "-nostdin", "-y", "-i", videoFile)
	used := map[string]bool{}
	mapped := 0
	for i, sub := range subs {
		if i >= 60 {
			break
		}
		baseLang := sub.Lang
		if baseLang == "" {
			baseLang = fmt.Sprintf("track%d", mapped+1)
		}
		suffix := ""
		if sub.Forced {
			suffix = "-forced"
		} else if sub.SDH {
			suffix = "-sdh"
		}
		tag := baseLang + suffix
		copyIdx := 2
		for used[strings.ToLower(tag)] {
			tag = fmt.Sprintf("%s%s%d", baseLang, suffix, copyIdx)
			copyIdx++
		}
		used[strings.ToLower(tag)] = true
		outPath := filepath.Join(folder, fmt.Sprintf("%s.%s.vtt", stem, tag))
		args = append(args, "-map", fmt.Sprintf("0:%d", sub.Index), "-c:s", "webvtt", outPath)
		mapped++
	}
	if mapped == 0 {
		return false
	}
	cmd := exec.CommandContext(ectx, ffmpegBinary(), args...)
	return cmd.Run() == nil
}

// makePoster takes a still from a video that came without one, for its card in
// the library, and returns the file's name. It is tried once for each version
// of a file; without ffmpeg the card shows a film strip instead.
func (s *Store) makePoster(ctx context.Context, video, folder, stem, key string, duration float64) string {
	s.extractMu.Lock()
	tried := s.extracted["poster|"+key]
	s.extracted["poster|"+key] = true
	s.extractMu.Unlock()
	if tried {
		return ""
	}
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	name := stem + ".jpg"
	out := filepath.Join(folder, name)
	// A tenth of the way in, past the logos; "thumbnail" passes over black frames.
	at := strconv.FormatFloat(min(duration*0.1, 300), 'f', 2, 64)
	cmd := exec.CommandContext(pctx, ffmpegBinary(), append(slices.Clone(localOnly), "-v", "error", "-nostdin", "-n", "-ss", at, "-i", video,
		"-map", "0:v:0", "-vf", "thumbnail=50,scale=640:-2", "-frames:v", "1", "-q:v", "4", out)...)
	if err := cmd.Run(); err != nil {
		return ""
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() == 0 {
		return ""
	}
	return name
}

// hasFaststart checks whether an MP4/MOV file's moov atom appears before mdat.
func hasFaststart(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return true
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return true
	}
	size := fi.Size()
	var head [16]byte
	var pos int64
	for step := 0; step < 64 && pos+8 <= size; step++ {
		n, err := f.ReadAt(head[:], pos)
		if err != nil && !errors.Is(err, io.EOF) || n < 8 {
			return true
		}
		length := int64(binary.BigEndian.Uint32(head[0:4]))
		atom := string(head[4:8])
		if atom == "moov" {
			return true
		}
		if atom == "mdat" {
			return false
		}
		if length == 1 && n >= 16 {
			length = int64(binary.BigEndian.Uint64(head[8:16]))
		} else if length == 0 {
			length = size - pos
		}
		if length < 8 {
			return true
		}
		pos += length
	}
	return true
}

func rateMedia(kind, ext string, p probeResult) (MediaCompat, []string) {
	if kind == "hls" {
		return CompatUniversal, []string{"Adaptive HLS stream — plays smoothly across phones and desktops."}
	}
	if p.Fallback {
		if ext == ".mp4" || ext == ".m4v" || ext == ".mov" {
			return CompatLimited, []string{"Indexed without ffprobe (install ffprobe for codec & duration details)."}
		}
		return CompatLimited, []string{"Indexed without ffprobe — browser support depends on codecs."}
	}
	eightBit := p.PixFmt == "" || reEightBitPixFmt.MatchString(p.PixFmt)
	audioOK := p.ACodec == "" || p.ACodec == "aac" || p.ACodec == "mp3" || p.ACodec == "opus" || p.ACodec == "vorbis" || p.ACodec == "flac"
	audioMP4 := p.ACodec == "" || p.ACodec == "aac" || p.ACodec == "mp3"

	if !eightBit {
		return CompatConvert, []string{fmt.Sprintf("10-bit video (%s) may stutter or fail on phones.", p.PixFmt)}
	}
	if !audioOK {
		return CompatConvert, []string{fmt.Sprintf("%s audio is not supported by browsers.", strings.ToUpper(p.ACodec))}
	}
	switch ext {
	case ".mp4", ".m4v", ".mov":
		switch p.VCodec {
		case "h264":
			if audioMP4 {
				return CompatUniversal, []string{"H.264 MP4 — plays everywhere."}
			}
			return CompatLimited, []string{fmt.Sprintf("MP4 with %s audio may not play on Safari.", p.ACodec)}
		case "hevc":
			return CompatLimited, []string{"HEVC video plays on Safari and newer devices only."}
		case "av1", "vp9":
			return CompatLimited, []string{fmt.Sprintf("%s video is supported on modern browsers.", strings.ToUpper(p.VCodec))}
		default:
			return CompatConvert, []string{fmt.Sprintf("Video codec %s is not browser-friendly.", p.VCodec)}
		}
	case ".webm":
		if p.VCodec == "vp8" || p.VCodec == "vp9" || p.VCodec == "av1" {
			return CompatLimited, []string{"WebM plays on Chrome, Firefox, and modern Safari."}
		}
		return CompatConvert, []string{"WebM video codec not supported."}
	case ".mkv":
		if p.VCodec == "h264" || p.VCodec == "vp9" || p.VCodec == "av1" || p.VCodec == "vp8" {
			return CompatLimited, []string{"MKV plays in Chromium browsers; remux to MP4 for Safari/iOS."}
		}
		return CompatConvert, []string{"MKV codec not supported in browsers."}
	}
	return CompatConvert, []string{"Unsupported container format."}
}

func languageLabel(code string) string {
	if code == "" {
		return "Subtitles"
	}
	if m := reLangVariant.FindStringSubmatch(code); len(m) >= 3 {
		variant := strings.ToUpper(m[2])
		if strings.EqualFold(m[2], "forced") {
			variant = "forced"
		}
		return fmt.Sprintf("%s (%s)", languageLabel(m[1]), variant)
	}
	base := strings.ToLower(strings.Split(code, "-")[0])
	if name, ok := langDisplayNames[base]; ok {
		return name
	}
	pretty := strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(code))
	if pretty == "" {
		return "Subtitles"
	}
	return strings.ToUpper(pretty[:1]) + pretty[1:]
}

func discoverSidecars(names []string, relDir, stem string, hls bool) ([]CaptionRef, string) {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	var captions []CaptionRef
	var poster string
	lowStem := strings.ToLower(stem)
	for _, name := range sorted {
		ext := strings.ToLower(filepath.Ext(name))
		base := name[:len(name)-len(ext)]
		lowBase := strings.ToLower(base)
		relFile := filepath.ToSlash(filepath.Join(relDir, name))
		if subtitleExts[ext] {
			if hls || (stem != "" && (strings.HasPrefix(lowBase, lowStem+".") || lowBase == lowStem)) {
				lang := base
				if !hls {
					if len(base) > len(stem) {
						lang = base[len(stem)+1:]
					} else {
						lang = ""
					}
				}
				captions = append(captions, CaptionRef{
					File:  relFile,
					Lang:  lang,
					Label: languageLabel(lang),
				})
			}
		} else if imageExts[ext] && poster == "" {
			matches := false
			if hls {
				matches = lowBase == "poster" || lowBase == "cover" || lowBase == "thumbnail"
			} else if stem != "" {
				matches = lowBase == lowStem
			}
			if matches {
				poster = relFile
			}
		}
	}
	variantRank := func(lang string) int {
		l := strings.ToLower(lang)
		if strings.Contains(l, "-forced") {
			return 2
		}
		if strings.Contains(l, "-sdh") || strings.Contains(l, "-cc") {
			return 1
		}
		return 0
	}
	baseLang := func(lang string) string {
		if m := reLangVariant.FindStringSubmatch(lang); len(m) >= 2 {
			return strings.ToLower(m[1])
		}
		return strings.ToLower(lang)
	}
	sort.Slice(captions, func(i, j int) bool {
		li, lj := baseLang(captions[i].Lang), baseLang(captions[j].Lang)
		if li != lj {
			return li < lj
		}
		vi, vj := variantRank(captions[i].Lang), variantRank(captions[j].Lang)
		if vi != vj {
			return vi < vj
		}
		return captions[i].Lang < captions[j].Lang
	})
	return captions, poster
}

// MediaIDFromRelPath derives a deterministic 16-char base64url media ID from relPath.
func MediaIDFromRelPath(relPath string) string {
	sum := sha1.Sum([]byte(filepath.ToSlash(relPath)))
	return base64.RawURLEncoding.EncodeToString(sum[:])[:16]
}

// NormalizeSubtitles converts UTF-8 or Windows-1252 subtitle bytes into clean UTF-8 WebVTT/SRT text.
func NormalizeSubtitles(raw []byte) (string, error) {
	var text string
	if utf8.Valid(raw) {
		text = string(raw)
	} else {
		decoded, err := charmap.Windows1252.NewDecoder().Bytes(raw)
		if err != nil {
			return "", fmt.Errorf("subtitle decode: %w", err)
		}
		text = string(decoded)
	}
	text = strings.TrimPrefix(text, "\uFEFF")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if !strings.Contains(text, "-->") {
		return "", newRoomError(http.StatusUnprocessableEntity, "not_subtitle", "That file does not look like a .vtt or .srt subtitle file.")
	}
	return text, nil
}

// ToWebVTT ensures subtitle text is formatted as valid WebVTT (converting SRT commas to dots).
func ToWebVTT(raw []byte) (string, error) {
	text, err := NormalizeSubtitles(raw)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(text, "WEBVTT") {
		text = "WEBVTT\n\n" + reSRTTimestamp.ReplaceAllString(text, "$1.$2")
	}
	return text, nil
}

// CleanUploadName sanitizes an incoming filename for safe storage.
func CleanUploadName(raw string) string {
	s := strings.ReplaceAll(raw, "\\", "/")
	s = filepath.Base(s)
	s = reBadFileChars.ReplaceAllString(s, "_")
	s = strings.Trim(s, ". \t\r\n")
	if len(s) > 180 {
		ext := filepath.Ext(s)
		s = s[:180-len(ext)] + ext
	}
	return s
}

func inferSubtitleTag(fileName, videoStem string) string {
	ext := filepath.Ext(fileName)
	stem := strings.TrimSpace(fileName[:len(fileName)-len(ext)])
	sanitize := func(raw string) string {
		s := reBadFileChars.ReplaceAllString(raw, "-")
		s = strings.ReplaceAll(s, ".", "-")
		s = strings.Trim(s, "-")
		if len(s) > 64 {
			s = s[:64]
		}
		return s
	}
	if videoStem != "" && strings.HasPrefix(strings.ToLower(stem), strings.ToLower(videoStem)+".") {
		if rest := sanitize(stem[len(videoStem)+1:]); rest != "" {
			return rest
		}
	}
	if dot := strings.LastIndex(stem, "."); dot > 0 {
		tail := strings.TrimSpace(stem[dot+1:])
		if reValidLangParam.MatchString(tail) {
			return tail
		}
	}
	if tag := sanitize(stem); tag != "" {
		return tag
	}
	return "subtitles"
}

func freeUploadName(dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := name[:len(name)-len(ext)]
	for copyIdx := 1; copyIdx < 100; copyIdx++ {
		cand := name
		if copyIdx > 1 {
			cand = fmt.Sprintf("%s (%d)%s", stem, copyIdx, ext)
		}
		if _, err := os.Stat(filepath.Join(dir, cand)); errors.Is(err, os.ErrNotExist) {
			return cand, nil
		}
	}
	return "", newRoomError(http.StatusConflict, "file_exists", "A file with that name already exists.")
}

func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == ".incoming" {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += fi.Size()
		}
		return nil
	})
	return total
}

type discoveredMedia struct {
	kind  string // "file" or "hls"
	abs   string
	rel   string
	dir   string
	names []string
}

func discoverMediaFiles(root, dir string, depth int, out *[]discoveredMedia) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	var master string
	for _, e := range entries {
		names = append(names, e.Name())
		if !e.IsDir() && master == "" && reMasterPlaylist.MatchString(e.Name()) {
			master = e.Name()
		}
	}
	if master != "" && dir != root {
		abs := filepath.Join(dir, master)
		rel, _ := filepath.Rel(root, abs)
		relDir, _ := filepath.Rel(root, dir)
		*out = append(*out, discoveredMedia{
			kind:  "hls",
			abs:   abs,
			rel:   filepath.ToSlash(rel),
			dir:   filepath.ToSlash(relDir),
			names: names,
		})
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		abs := filepath.Join(dir, e.Name())
		if e.IsDir() && depth < 3 {
			discoverMediaFiles(root, abs, depth+1, out)
		} else if !e.IsDir() && videoExts[strings.ToLower(filepath.Ext(e.Name()))] {
			rel, _ := filepath.Rel(root, abs)
			relDir, _ := filepath.Rel(root, dir)
			if relDir == "." {
				relDir = ""
			}
			*out = append(*out, discoveredMedia{
				kind:  "file",
				abs:   abs,
				rel:   filepath.ToSlash(rel),
				dir:   filepath.ToSlash(relDir),
				names: names,
			})
		}
	}
}

// ScanLibrary brings the media table in sync with the files in s.mediaDir.
func (s *Store) ScanLibrary(ctx context.Context) (ScanResult, error) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()

	if err := os.MkdirAll(s.mediaDir, 0o755); err != nil {
		return ScanResult{}, err
	}
	s.cleanStaleIncoming()

	var found []discoveredMedia
	discoverMediaFiles(s.mediaDir, s.mediaDir, 0, &found)

	existing := map[string]string{}
	rows, err := s.db.QueryContext(ctx, `SELECT id, sig FROM media`)
	if err != nil {
		return ScanResult{}, err
	}
	for rows.Next() {
		var id, sig string
		if err := rows.Scan(&id, &sig); err == nil {
			existing[id] = sig
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ScanResult{}, err
	}
	rows.Close()

	var res ScanResult
	seen := map[string]bool{}
	var changed []string
	now := NowMS()

	for _, item := range found {
		id := MediaIDFromRelPath(item.rel)
		fi, err := os.Stat(item.abs)
		if err != nil {
			res.Errors = append(res.Errors, ScanError{File: item.rel, Message: "Unreadable file"})
			continue
		}
		seen[id] = true
		sig := fmt.Sprintf("%d-%d", fi.Size(), fi.ModTime().UnixMilli())
		folder := filepath.Dir(item.abs)
		stem := ""
		if item.kind == "file" {
			base := filepath.Base(item.abs)
			stem = base[:len(base)-len(filepath.Ext(base))]
		}
		captions, poster := discoverSidecars(item.names, item.dir, stem, item.kind == "hls")
		var capParts []string
		for i := range captions {
			if cfi, err := os.Stat(filepath.Join(s.mediaDir, filepath.FromSlash(captions[i].File))); err == nil {
				captions[i].Sig = fmt.Sprintf("%d-%d", cfi.Size(), cfi.ModTime().UnixMilli())
			}
			capParts = append(capParts, captions[i].File+":"+captions[i].Sig)
		}
		sidecarSig := fmt.Sprintf("v%d|%s|%s|%s", scanVersion, sig, strings.Join(capParts, ","), poster)
		if existing[id] == sidecarSig {
			res.Total++
			continue
		}
		if _, had := existing[id]; had {
			changed = append(changed, id)
		}

		probed, err := probeMedia(ctx, item.abs, item.kind == "hls")
		if err != nil {
			res.Errors = append(res.Errors, ScanError{File: item.rel, Message: err.Error()})
			continue
		}
		// Auto-extract embedded text subtitles from MKV/MP4 once if no sidecars exist yet.
		extractKey := id + "|" + sig
		s.extractMu.Lock()
		alreadyExtracted := s.extracted[extractKey]
		s.extractMu.Unlock()
		if item.kind == "file" && stem != "" && len(captions) == 0 && len(probed.Subtitles) > 0 && !alreadyExtracted {
			s.extractMu.Lock()
			s.extracted[extractKey] = true
			s.extractMu.Unlock()
			if extractEmbeddedSubtitles(ctx, item.abs, folder, stem, probed.Subtitles) {
				if entries, err := os.ReadDir(folder); err == nil {
					refreshed := make([]string, 0, len(entries))
					for _, e := range entries {
						refreshed = append(refreshed, e.Name())
					}
					captions, poster = discoverSidecars(refreshed, item.dir, stem, false)
					capParts = capParts[:0]
					for i := range captions {
						if cfi, err := os.Stat(filepath.Join(s.mediaDir, filepath.FromSlash(captions[i].File))); err == nil {
							captions[i].Sig = fmt.Sprintf("%d-%d", cfi.Size(), cfi.ModTime().UnixMilli())
						}
						capParts = append(capParts, captions[i].File+":"+captions[i].Sig)
					}
					sidecarSig = fmt.Sprintf("v%d|%s|%s|%s", scanVersion, sig, strings.Join(capParts, ","), poster)
				}
			}
		}

		if item.kind == "file" && stem != "" && poster == "" {
			if made := s.makePoster(ctx, item.abs, folder, stem, extractKey, probed.Duration); made != "" {
				poster = filepath.ToSlash(filepath.Join(item.dir, made))
				sidecarSig = fmt.Sprintf("v%d|%s|%s|%s", scanVersion, sig, strings.Join(capParts, ","), poster)
			}
		}

		ext := strings.ToLower(filepath.Ext(item.abs))
		compat, notes := rateMedia(item.kind, ext, probed)
		faststart := true
		if item.kind == "file" && (ext == ".mp4" || ext == ".m4v" || ext == ".mov") {
			faststart = hasFaststart(item.abs)
			if !faststart {
				notes = append(notes, "File index is at the end (no faststart); seeking before buffering may be slower.")
			}
		}
		if item.kind == "file" && (probed.Height > 1080 || probed.Bitrate > 12_000_000) {
			notes = append(notes, "High bitrate/resolution — low-end phones may struggle.")
		}
		title := stem
		if item.kind == "hls" {
			title = filepath.Base(item.dir)
		}
		title = strings.TrimSpace(strings.ReplaceAll(title, "_", " "))
		size := fi.Size()
		if item.kind == "hls" {
			size = dirSize(folder)
		}
		notesJSON, _ := json.Marshal(notes)
		captionsJSON, _ := json.Marshal(captions)
		initialStamp := fi.ModTime().UnixMilli()
		if initialStamp <= 0 {
			initialStamp = now
		}
		fastInt := 0
		if faststart {
			fastInt = 1
		}
		_, err = s.exec(ctx, `
			INSERT INTO media (id, rel_path, kind, title, duration, width, height, container, vcodec, acodec, size, bitrate, compat, note, faststart, sig, captions, poster, added_at, last_watched_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				rel_path=excluded.rel_path, kind=excluded.kind, title=excluded.title, duration=excluded.duration,
				width=excluded.width, height=excluded.height, container=excluded.container, vcodec=excluded.vcodec,
				acodec=excluded.acodec, size=excluded.size, bitrate=excluded.bitrate, compat=excluded.compat,
				note=excluded.note, faststart=excluded.faststart, sig=excluded.sig, captions=excluded.captions,
				poster=excluded.poster
		`, id, item.rel, item.kind, title, probed.Duration, probed.Width, probed.Height, probed.Container,
			probed.VCodec, probed.ACodec, size, probed.Bitrate, string(compat), string(notesJSON),
			fastInt, sidecarSig, string(captionsJSON), poster, initialStamp, initialStamp)
		if err != nil {
			res.Errors = append(res.Errors, ScanError{File: item.rel, Message: err.Error()})
			continue
		}
		if _, had := existing[id]; !had {
			res.Added++
		}
		res.Total++
	}

	for id := range existing {
		if seen[id] {
			continue
		}
		_, _ = s.exec(ctx, `DELETE FROM room_progress WHERE media_id = ?`, id)
		_, _ = s.exec(ctx, `DELETE FROM media WHERE id = ?`, id)
		res.Removed++
	}

	s.captionCacheMu.Lock()
	clear(s.captionCache)
	s.captionCacheMu.Unlock()

	s.reassignMissingMedia(ctx)
	for _, mediaID := range changed {
		s.notifyMediaChanged(ctx, mediaID)
	}
	return res, nil
}

// cleanStaleIncoming removes what unfinished uploads left behind.
func (s *Store) cleanStaleIncoming() {
	incoming := filepath.Join(s.mediaDir, ".incoming")
	entries, err := os.ReadDir(incoming)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-stalePartMaxAge)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".part") {
			continue
		}
		p := filepath.Join(incoming, e.Name())
		s.quotaMu.Lock()
		active := s.activeParts[p]
		s.quotaMu.Unlock()
		if active {
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.ModTime().Before(cutoff) {
			_ = os.Remove(p)
		}
	}
}

// ResolveMediaFile resolves a requested media subpath safely within s.mediaDir,
// blocking all path traversal, symlink escapes, and disallowed extensions.
func (s *Store) ResolveMediaFile(media MediaRecord, parts []string) (absPath, ext string, ok bool) {
	if len(parts) == 0 {
		return "", "", false
	}
	rootReal, err := filepath.EvalSymlinks(s.mediaDir)
	if err != nil {
		return "", "", false
	}
	inside := func(base, rel string, allowed map[string]bool) (string, string, bool) {
		if strings.ContainsRune(rel, 0) {
			return "", "", false
		}
		candidate := filepath.Join(base, filepath.FromSlash(rel))
		realPath, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", "", false
		}
		relCheck, err := filepath.Rel(base, realPath)
		if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
			return "", "", false
		}
		e := strings.ToLower(filepath.Ext(realPath))
		if !allowed[e] {
			return "", "", false
		}
		return realPath, e, true
	}

	switch parts[0] {
	case "file":
		if media.Kind != "file" || len(parts) != 1 {
			return "", "", false
		}
		return inside(rootReal, media.RelPath, videoExts)
	case "poster":
		if media.Poster == "" || len(parts) != 1 {
			return "", "", false
		}
		return inside(rootReal, media.Poster, imageExts)
	case "hls":
		if media.Kind != "hls" || len(parts) < 2 {
			return "", "", false
		}
		for _, seg := range parts[1:] {
			if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\`) {
				return "", "", false
			}
		}
		baseDir := filepath.Join(rootReal, filepath.FromSlash(filepath.Dir(media.RelPath)))
		baseReal, err := filepath.EvalSymlinks(baseDir)
		if err != nil {
			return "", "", false
		}
		relBase, err := filepath.Rel(rootReal, baseReal)
		if err != nil || strings.HasPrefix(relBase, "..") || filepath.IsAbs(relBase) {
			return "", "", false
		}
		return inside(baseReal, strings.Join(parts[1:], "/"), hlsExts)
	default:
		return "", "", false
	}
}

// ReadCaptionsVTT reads and converts a media item's caption track to WebVTT with caching.
func (s *Store) ReadCaptionsVTT(media MediaRecord, index int) (string, bool) {
	if index < 0 || index >= len(media.Captions) {
		return "", false
	}
	capRef := media.Captions[index]
	cacheKey := media.ID + "|" + capRef.File + "|" + capRef.Sig
	s.captionCacheMu.RLock()
	if cached, ok := s.captionCache[cacheKey]; ok {
		s.captionCacheMu.RUnlock()
		return cached, true
	}
	s.captionCacheMu.RUnlock()

	rootReal, err := filepath.EvalSymlinks(s.mediaDir)
	if err != nil {
		return "", false
	}
	candidate := filepath.Join(rootReal, filepath.FromSlash(capRef.File))
	realPath, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	relCheck, err := filepath.Rel(rootReal, realPath)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return "", false
	}
	if !subtitleExts[strings.ToLower(filepath.Ext(realPath))] {
		return "", false
	}
	raw, err := os.ReadFile(realPath)
	if err != nil {
		return "", false
	}
	vtt, err := ToWebVTT(raw)
	if err != nil {
		return "", false
	}
	s.captionCacheMu.Lock()
	if len(s.captionCache) >= 64 {
		clear(s.captionCache)
	}
	s.captionCache[cacheKey] = vtt
	s.captionCacheMu.Unlock()
	return vtt, true
}

// AccelRedirectPath computes a safe X-Accel-Redirect target if accelPrefix is configured.
// Returns "", false if accelPrefix is empty or absPath escapes s.mediaDir.
func (s *Store) AccelRedirectPath(absPath string) (string, bool) {
	prefix := strings.TrimRight(strings.TrimSpace(s.accelPrefix), "/")
	if prefix == "" {
		return "", false
	}
	rootReal, err := filepath.EvalSymlinks(s.mediaDir)
	if err != nil {
		return "", false
	}
	fileReal, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(rootReal, fileReal)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	segs := strings.Split(filepath.ToSlash(rel), "/")
	for i, seg := range segs {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
		segs[i] = url.PathEscape(seg)
	}
	return prefix + "/" + strings.Join(segs, "/"), true
}

// ServeMediaFile sends a verified file either via X-Accel-Redirect (production Nginx)
// or via http.ServeContent (dev / direct serving with full Range support).
func (s *Store) ServeMediaFile(w http.ResponseWriter, r *http.Request, absPath, ext, cacheControl string) {
	ct := mediaContentTypes[strings.ToLower(ext)]
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if accel, ok := s.AccelRedirectPath(absPath); ok {
		w.Header().Set("X-Accel-Redirect", accel)
		w.WriteHeader(http.StatusOK)
		return
	}

	f, err := os.Open(absPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if fi.Size() > maxOpenRangeChunk && isVideoExt(ext) {
		if start, ok := parseOpenEndedRange(r.Header.Get("Range"), fi.Size()); ok {
			end := min(fi.Size()-1, start+maxOpenRangeChunk-1)
			length := end - start + 1
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, fi.Size()))
			w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
			w.Header().Set("Last-Modified", fi.ModTime().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusPartialContent)
			if r.Method != http.MethodHead {
				_, _ = io.Copy(w, io.NewSectionReader(f, start, length))
			}
			return
		}
	}
	http.ServeContent(w, r, filepath.Base(absPath), fi.ModTime(), f)
}

// maxOpenRangeChunk caps open-ended `Range: bytes=N-` video responses to 4 MiB
// so slow or spotty links don't suffer 200 MiB bufferbloat or starve SSE/chat
// sockets; browsers seamlessly request the next chunk as playback advances.
const maxOpenRangeChunk = 4 << 20

func isVideoExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp4", ".m4v", ".webm", ".mov", ".mkv", ".ogv":
		return true
	}
	return false
}

// parseOpenEndedRange parses a single `Range: bytes=<start>-` header.
// Explicit closed ranges (`bytes=0-1023`), suffix ranges (`bytes=-500`), and
// multi-range headers return ok=false so http.ServeContent handles them verbatim.
func parseOpenEndedRange(hdr string, size int64) (int64, bool) {
	s, ok := strings.CutPrefix(strings.TrimSpace(hdr), "bytes=")
	if !ok || strings.Contains(s, ",") {
		return 0, false
	}
	startStr, endStr, ok := strings.Cut(strings.TrimSpace(s), "-")
	if !ok || startStr == "" || endStr != "" {
		return 0, false
	}
	start, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, false
	}
	return start, true
}

// MediaUsedBytes returns how much the library takes up. Uploads on their way
// aren't in it: they have their space reserved.
func (s *Store) MediaUsedBytes() int64 {
	return dirSize(s.mediaDir)
}

// reserveSpace sets n bytes aside for an upload, or says how many are free.
// Asking and taking is one step, so uploads side by side can't both be given
// the last of it.
func (s *Store) reserveSpace(n, quota int64) (free int64, ok bool) {
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	free = quota - s.MediaUsedBytes() - s.inFlightBytes
	if n > free {
		return max(free, 0), false
	}
	s.inFlightBytes += n
	return free, true
}

// SaveUpload streams body straight to disk with quota & size-cap enforcement.
type UploadResult struct {
	Name    string      `json:"name"`
	MediaID string      `json:"mediaId,omitempty"`
	Errors  []ScanError `json:"errors,omitempty"`
}

// videoNamedLike finds the video a subtitle file is named after, as film.en.srt
// is after film.mp4, or "". The longest name wins, so that film.2.srt goes to
// film.2.mp4 and not to film.mp4.
func (s *Store) videoNamedLike(ctx context.Context, fileName string) string {
	stem := strings.ToLower(strings.TrimSuffix(fileName, filepath.Ext(fileName)))
	found, longest := "", -1
	for _, m := range s.ListMediaRecords(ctx) {
		if m.Kind != "file" {
			continue
		}
		base := filepath.Base(m.RelPath)
		video := strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
		if (stem == video || strings.HasPrefix(stem, video+".")) && len(video) > longest {
			found, longest = m.ID, len(video)
		}
	}
	return found
}

func (s *Store) SaveUpload(ctx context.Context, rawName, targetMediaID, explicitLang string, body io.Reader, declaredSize int64) (UploadResult, error) {
	name := CleanUploadName(rawName)
	ext := strings.ToLower(filepath.Ext(name))
	if name == "" || (!videoExts[ext] && !subtitleExts[ext] && !imageExts[ext]) {
		return UploadResult{}, newRoomError(http.StatusUnsupportedMediaType, "bad_type", "Unsupported file type. Upload MP4, MKV, WebM, MOV, VTT, SRT, or poster images.")
	}

	// Link subtitles to targetMediaID or matching video filename.
	if targetMediaID == "" && subtitleExts[ext] {
		targetMediaID = s.videoNamedLike(ctx, name)
	}

	var subtitleTarget string
	var subtitleOthers []string
	if targetMediaID != "" {
		m, ok := s.GetMediaRecord(ctx, targetMediaID)
		if !ok || m.Kind == "youtube" {
			return UploadResult{}, newRoomError(http.StatusNotFound, "media_not_found", "That video is not in the library.")
		}
		if !subtitleExts[ext] {
			return UploadResult{}, newRoomError(http.StatusUnsupportedMediaType, "subs_type", "Subtitles must be .vtt or .srt files.")
		}
		explicitLang = strings.TrimSpace(explicitLang)
		if explicitLang != "" && !reValidLangParam.MatchString(explicitLang) {
			return UploadResult{}, newRoomError(http.StatusBadRequest, "subs_lang", "Invalid subtitle language tag.")
		}
		folder := filepath.Dir(filepath.FromSlash(m.RelPath))
		if folder == "." {
			folder = ""
		}
		videoStem := ""
		if m.Kind == "file" {
			vb := filepath.Base(m.RelPath)
			videoStem = vb[:len(vb)-len(filepath.Ext(vb))]
		}
		tag := explicitLang
		if tag == "" {
			tag = inferSubtitleTag(name, videoStem)
		}
		base := tag
		if m.Kind == "file" {
			base = videoStem + "." + tag
		}
		subtitleTarget = filepath.Join(folder, base+ext)
		for otherExt := range subtitleExts {
			if otherExt != ext {
				subtitleOthers = append(subtitleOthers, filepath.Join(folder, base+otherExt))
			}
		}
	}

	limit := s.MaxUploadBytes()
	if subtitleTarget != "" {
		limit = maxSubtitleBytes
	}
	if declaredSize > limit {
		return UploadResult{}, newRoomError(http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("File exceeds the %s upload limit.", FormatSize(limit)))
	}

	quota := s.QuotaBytes()
	reserved := max(declaredSize, 0)
	if free, ok := s.reserveSpace(reserved, quota); !ok {
		return UploadResult{}, newRoomError(http.StatusInsufficientStorage, "no_space", fmt.Sprintf("Not enough library space (%s free).", FormatSize(free)))
	}
	incoming := filepath.Join(s.mediaDir, ".incoming")
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	partPath := filepath.Join(incoming, hex.EncodeToString(rnd[:])+".part")
	s.quotaMu.Lock()
	s.activeParts[partPath] = true
	s.quotaMu.Unlock()
	// However this ends, also in a panic: the part goes (unless it has become the
	// video) and its space is free again.
	defer func() {
		_ = os.Remove(partPath)
		s.quotaMu.Lock()
		delete(s.activeParts, partPath)
		s.inFlightBytes -= reserved
		s.quotaMu.Unlock()
	}()

	if err := os.MkdirAll(incoming, 0o755); err != nil {
		return UploadResult{}, err
	}
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return UploadResult{}, err
	}
	defer f.Close() // runs before the removal above, which Windows needs

	buf := make([]byte, 256<<10)
	var received int64
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			received += int64(n)
			if received > limit {
				return UploadResult{}, newRoomError(http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("File exceeds the %s upload limit.", FormatSize(limit)))
			}
			if extra := received - reserved; extra > 0 {
				step := max(extra, reserveStep)
				_, ok := s.reserveSpace(step, quota)
				if !ok {
					step = extra
					_, ok = s.reserveSpace(step, quota)
				}
				if !ok {
					return UploadResult{}, newRoomError(http.StatusInsufficientStorage, "no_space", "Media library storage quota exceeded.")
				}
				reserved += step
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return UploadResult{}, werr
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return UploadResult{}, newRoomError(http.StatusRequestTimeout, "upload_dropped", "Upload connection closed early.")
		}
	}
	if err := f.Close(); err != nil {
		return UploadResult{}, err
	}
	if received == 0 {
		return UploadResult{}, newRoomError(http.StatusBadRequest, "empty_upload", "Uploaded file is empty.")
	}

	var finalRel string
	if subtitleTarget != "" {
		raw, err := os.ReadFile(partPath)
		if err != nil {
			return UploadResult{}, err
		}
		cleanText, err := NormalizeSubtitles(raw)
		if err != nil {
			return UploadResult{}, err
		}
		if err := os.WriteFile(partPath, []byte(cleanText), 0o644); err != nil {
			return UploadResult{}, err
		}
		finalRel = subtitleTarget
	}
	if finalRel, err = s.settleUpload(partPath, finalRel, name, &reserved); err != nil {
		return UploadResult{}, err
	}
	for _, other := range subtitleOthers {
		_ = os.Remove(filepath.Join(s.mediaDir, other))
	}

	// The file is in the library now, whether or not the sender is still there to
	// hear about it.
	scanRes, err := s.ScanLibrary(context.WithoutCancel(ctx))
	if err != nil {
		return UploadResult{}, err
	}
	mediaID := targetMediaID
	if subtitleTarget == "" && videoExts[ext] {
		mediaID = MediaIDFromRelPath(filepath.ToSlash(finalRel))
	}
	return UploadResult{
		Name:    filepath.Base(finalRel),
		MediaID: mediaID,
		Errors:  scanRes.Errors,
	}, nil
}

// settleUpload moves a finished part to its place, rel, or for a new file to the
// first name like name that is free, and gives back its reservation: from here
// on the file itself counts. All of it is one step, or two uploads of one name
// would both find it free and one would replace the other.
func (s *Store) settleUpload(part, rel, name string, reserved *int64) (string, error) {
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	if rel == "" {
		var err error
		if rel, err = freeUploadName(s.mediaDir, name); err != nil {
			return "", err
		}
	}
	dest := filepath.Join(s.mediaDir, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(part, dest); err != nil {
		return "", err
	}
	s.inFlightBytes -= *reserved
	*reserved = 0
	return rel, nil
}

// DeleteMedia deletes a local video (plus its sidecar subtitles & poster) or a YouTube entry.
func (s *Store) DeleteMedia(ctx context.Context, mediaID string) error {
	m, ok := s.GetMediaRecord(ctx, mediaID)
	if !ok {
		return newRoomError(http.StatusNotFound, "media_not_found", "Video not found.")
	}
	if m.Kind == "youtube" {
		_, err := s.exec(ctx, `DELETE FROM youtube_videos WHERE id = ?`, mediaID)
		if err != nil {
			return err
		}
		_, _ = s.exec(ctx, `DELETE FROM room_progress WHERE media_id = ?`, mediaID)
		_, _ = s.exec(ctx, `DELETE FROM media_meta WHERE media_id = ?`, mediaID)
		s.reassignMissingMedia(ctx)
		return nil
	}

	rootReal, err := filepath.EvalSymlinks(s.mediaDir)
	if err != nil {
		return err
	}
	safeRemove := func(rel string) error {
		if rel == "" {
			return nil
		}
		realP, err := filepath.EvalSymlinks(filepath.Join(rootReal, filepath.FromSlash(rel)))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if r, err := filepath.Rel(rootReal, realP); err != nil || r == "." || strings.HasPrefix(r, "..") || filepath.IsAbs(r) {
			return fmt.Errorf("%s is outside the library", rel)
		}
		return os.RemoveAll(realP)
	}

	main := m.RelPath
	if m.Kind == "hls" {
		main = filepath.Dir(m.RelPath)
	}
	// While the file is still there the next scan would only bring the video back.
	if err := safeRemove(main); err != nil {
		return newRoomError(http.StatusConflict, "media_busy", "That video is in use and couldn't be deleted. Try again in a moment.")
	}
	if m.Kind != "hls" {
		for _, c := range m.Captions {
			safeRemove(c.File)
		}
		if m.Poster != "" {
			safeRemove(m.Poster)
		}
	}
	// The file is gone, so the rest happens even if whoever asked has left.
	ctx = context.WithoutCancel(ctx)
	_, _ = s.exec(ctx, `DELETE FROM media_meta WHERE media_id = ?`, mediaID)
	_, _ = s.exec(ctx, `DELETE FROM room_progress WHERE media_id = ?`, mediaID)
	_, _ = s.exec(ctx, `DELETE FROM media WHERE id = ?`, mediaID)
	_, err = s.ScanLibrary(ctx)
	return err
}

// DeleteSubtitle removes one sidecar subtitle file attached to mediaID.
func (s *Store) DeleteSubtitle(ctx context.Context, mediaID string, index int) error {
	m, ok := s.GetMediaRecord(ctx, mediaID)
	if !ok || index < 0 || index >= len(m.Captions) {
		return newRoomError(http.StatusNotFound, "media_not_found", "Subtitle track not found.")
	}
	rootReal, err := filepath.EvalSymlinks(s.mediaDir)
	if err != nil {
		return err
	}
	cand := filepath.Join(rootReal, filepath.FromSlash(m.Captions[index].File))
	realP, err := filepath.EvalSymlinks(cand)
	if err != nil {
		return newRoomError(http.StatusNotFound, "media_not_found", "Subtitle file not found.")
	}
	rel, err := filepath.Rel(rootReal, realP)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return newRoomError(http.StatusBadRequest, "outside_root", "Subtitle path is outside media directory.")
	}
	if err := os.Remove(realP); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, err = s.ScanLibrary(ctx)
	return err
}

// EnrichMedia runs the optional Glimmer Enricher to fetch and cache MediaMeta for mediaID.
func (s *Store) EnrichMedia(ctx context.Context, mediaID string) (MediaMeta, error) {
	if s.enricher == nil {
		return MediaMeta{}, newRoomError(http.StatusServiceUnavailable, "enrich_unavailable", "Glimmer AI enrichment is not configured on this server.")
	}
	m, ok := s.GetMediaRecord(ctx, mediaID)
	if !ok {
		return MediaMeta{}, newRoomError(http.StatusNotFound, "media_not_found", "Video not found.")
	}
	meta, err := s.enricher(ctx, m.Title)
	if err != nil {
		return MediaMeta{}, newRoomError(http.StatusBadGateway, "enrich_failed", "Could not find movie details right now.")
	}
	// What is kept here renames the video for everyone, so a guess at a title the
	// model doesn't know counts as nothing found.
	if meta.Confidence == "low" || strings.TrimSpace(meta.Title) == "" || strings.TrimSpace(meta.Synopsis) == "" {
		return MediaMeta{}, newRoomError(http.StatusNotFound, "enrich_failed", "Nothing certain turned up for that title.")
	}
	meta.Title = clipTitle(strings.TrimSpace(meta.Title))
	meta.FetchedAt = NowMS()
	raw, err := json.Marshal(meta)
	if err != nil {
		return MediaMeta{}, err
	}
	_, err = s.exec(ctx, `
		INSERT INTO media_meta (media_id, data, fetched_at, model) VALUES (?, ?, ?, ?)
		ON CONFLICT(media_id) DO UPDATE SET data = excluded.data, fetched_at = excluded.fetched_at, model = excluded.model
	`, mediaID, string(raw), meta.FetchedAt, meta.Model)
	if err != nil {
		return MediaMeta{}, err
	}
	s.notifyMediaChanged(ctx, mediaID)
	return meta, nil
}

// ForgetMediaMeta drops what was looked up about a video, which then goes by
// the name of its file again.
func (s *Store) ForgetMediaMeta(ctx context.Context, mediaID string) error {
	if _, ok := s.GetMediaRecord(ctx, mediaID); !ok {
		return newRoomError(http.StatusNotFound, "media_not_found", "Video not found.")
	}
	if _, err := s.exec(ctx, `DELETE FROM media_meta WHERE media_id = ?`, mediaID); err != nil {
		return err
	}
	s.notifyMediaChanged(ctx, mediaID)
	return nil
}

// FetchYouTubeTitle retrieves a YouTube video's title via public oEmbed (best effort, 3s timeout).
func FetchYouTubeTitle(ctx context.Context, videoID string) string {
	fallback := fmt.Sprintf("YouTube (%s)", videoID)
	fctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	endpoint := "https://www.youtube.com/oembed?url=" + url.QueryEscape("https://www.youtube.com/watch?v="+videoID) + "&format=json"
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fallback
	}
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return fallback
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fallback
	}
	var payload struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&payload); err != nil {
		return fallback
	}
	title := strings.TrimSpace(payload.Title)
	title = clipTitle(title)
	if title == "" {
		return fallback
	}
	return title
}

// ParseEnrichJSON extracts a MediaMeta object from a model's JSON text reply (stripping markdown fences if present).
func ParseEnrichJSON(raw, model string) (MediaMeta, error) {
	s := strings.TrimSpace(raw)
	if start := strings.IndexByte(s, '{'); start >= 0 {
		if end := strings.LastIndexByte(s, '}'); end > start {
			s = s[start : end+1]
		}
	}
	var meta MediaMeta
	if err := json.Unmarshal([]byte(s), &meta); err != nil {
		return MediaMeta{}, err
	}
	meta.Model = model
	meta.Confidence = strings.ToLower(strings.TrimSpace(meta.Confidence))
	if meta.Confidence == "" {
		meta.Confidence = "medium"
	}
	return meta, nil
}

var _ = bytes.NewReader
