package blog

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Limits on what a post may hold. Generous for writing, small enough that a
// stolen session can't fill the disk through one request.
const (
	MaxTitle   = 200
	MaxSummary = 400
	MaxBody    = 200_000
	MaxTags    = 12
	MaxTagLen  = 32
	MaxSlug    = 80
)

var slugRE = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Slugify turns a title into an address: lower case ASCII letters, digits
// and single hyphens. Accents are dropped ("Diseño" becomes "diseno").
func Slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFKD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue // combining accent
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
		if b.Len() >= MaxSlug {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// NormalizeTags lower-cases, slugifies, de-duplicates and sorts tags.
func NormalizeTags(tags []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range tags {
		t = Slugify(t)
		if len(t) > MaxTagLen {
			t = strings.Trim(t[:MaxTagLen], "-")
		}
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// ValidSlug reports whether s can be used as a post address.
func ValidSlug(s string) bool { return len(s) <= MaxSlug && slugRE.MatchString(s) }

// ValidatePost checks a post before it is saved.
func ValidatePost(p Post) error {
	var errs []error
	if strings.TrimSpace(p.Title) == "" {
		errs = append(errs, errors.New("the title is empty"))
	}
	if len(p.Title) > MaxTitle {
		errs = append(errs, errors.New("the title is too long"))
	}
	if !ValidSlug(p.Slug) {
		errs = append(errs, errors.New("the address may use only lower-case letters, digits and single hyphens"))
	}
	if len(p.Summary) > MaxSummary {
		errs = append(errs, errors.New("the summary is too long"))
	}
	if len(p.Body) > MaxBody {
		errs = append(errs, errors.New("the post is too long"))
	}
	if len(p.Tags) > MaxTags {
		errs = append(errs, errors.New("there are too many tags"))
	}
	for _, t := range p.Tags {
		if !ValidSlug(t) || len(t) > MaxTagLen {
			errs = append(errs, errors.New("a tag has characters other than letters, digits and hyphens"))
			break
		}
	}
	if p.Cover != "" && !ValidImageName(p.Cover) {
		errs = append(errs, errors.New("the cover image is not one of the uploaded images"))
	}
	return errors.Join(errs...)
}

var (
	imageNameRE = regexp.MustCompile(`^[a-f0-9]{24}\.webp$`)
	imageFileRE = regexp.MustCompile(`^[a-f0-9]{24}(-1200)?\.webp$`)
)

// ValidImageName reports whether name looks like an uploaded image name.
func ValidImageName(name string) bool { return imageNameRE.MatchString(name) }

// ValidImageFile is ValidImageName, or the name of its smaller copy.
func ValidImageFile(name string) bool { return imageFileRE.MatchString(name) }
