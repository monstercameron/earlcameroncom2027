//go:build !js || !wasm

package jobs

import (
	"net"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// Render only standalone web addresses in the contact and project metadata.
// The displayed URL remains ordinary selectable text.
type resumeWebLink struct {
	start, end int
	target     string
}

var addressToken = regexp.MustCompile(`[^\s\p{Z}|]+`)

var bareWebHost = regexp.MustCompile(`(?i)\.(?:[a-z]{2,63}|xn--[a-z0-9-]+)$`)

func webLinkTarget(visible string) string {
	if strings.ContainsAny(visible, "\\<>\"") || strings.ContainsAny(visible, "\t\r\n ") {
		return ""
	}
	raw := visible
	lower := strings.ToLower(raw)
	explicit := strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://")
	if !explicit {
		if strings.Contains(raw, "://") || strings.HasPrefix(raw, "/") {
			return ""
		}
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.Hostname() == "" {
		return ""
	}
	host := u.Hostname()
	if explicit && net.ParseIP(host) != nil {
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	} else {
		host, err = idna.Lookup.ToASCII(host)
		if err != nil || strings.HasPrefix(host, ".") || strings.Contains(host, "..") || !bareWebHost.MatchString(host) {
			return ""
		}
	}
	// Bare names need a recognized domain ending. Look up the top-level
	// label so hosted sites such as example.github.io work too.
	if !explicit && !strings.Contains(visible, "/") && !strings.HasPrefix(lower, "www.") {
		tld := host[strings.LastIndexByte(host, '.')+1:]
		if _, known := publicsuffix.PublicSuffix(tld); !known && tld != "test" {
			return ""
		}
	}
	port := u.Port()
	u.Host = host
	if port != "" {
		u.Host = net.JoinHostPort(strings.Trim(host, "[]"), port)
	}
	// URL.String escapes the path and fragment. RawQuery is emitted verbatim,
	// so encode its non-ASCII bytes without changing existing query escapes.
	if _, err := url.QueryUnescape(u.RawQuery); err != nil {
		return ""
	}
	var query strings.Builder
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(u.RawQuery); i++ {
		c := u.RawQuery[i]
		if c < 0x20 || c == 0x7f {
			return ""
		}
		if c < 0x80 {
			query.WriteByte(c)
			continue
		}
		query.WriteByte('%')
		query.WriteByte(hex[c>>4])
		query.WriteByte(hex[c&15])
	}
	u.RawQuery = query.String()
	return u.String()
}

func afterWebLabel(field string) (string, bool) {
	label, value, ok := strings.Cut(field, ":")
	if ok {
		switch strings.ToLower(strings.TrimSpace(label)) {
		case "website", "web", "portfolio", "linkedin", "github", "url":
			return strings.TrimSpace(value), true
		}
	}
	return field, false
}

func dottedTechnology(text string) bool {
	switch strings.ToLower(text) {
	case "asp.net", "vb.net", "ado.net", "ml.net", "system.io":
		return true
	}
	return false
}

func resumeWebLinks(s string) []resumeWebLink {
	var links []resumeWebLink
	for _, loc := range addressToken.FindAllStringIndex(s, -1) {
		start, end := loc[0], loc[1]
		if value, labelled := afterWebLabel(s[start:end]); labelled {
			start = end - len(value)
		}
		if end-start >= 2 && (s[start] == '(' && s[end-1] == ')' || s[start] == '<' && s[end-1] == '>') {
			start++
			end--
		}
		if target := webLinkTarget(s[start:end]); target != "" {
			links = append(links, resumeWebLink{start, end, target})
		}
	}
	return links
}

// An unlabelled bare domain identifies a contact when it occupies a field.
// A dotted technology inside a professional headline can look like a host.
func isResumeContactLine(text string) bool {
	if emailRe.MatchString(text) || phoneRe.MatchString(text) {
		return true
	}
	for _, field := range strings.FieldsFunc(text, func(r rune) bool { return r == '|' || r == '·' || r == '•' }) {
		field = strings.TrimSpace(field)
		field, labelled := afterWebLabel(field)
		links := resumeWebLinks(field)
		onlyAddresses := len(strings.Fields(field)) == len(links)
		for _, link := range links {
			visible := strings.ToLower(field[link.start:link.end])
			host, _, _ := strings.Cut(visible, "/")
			if !labelled && dottedTechnology(host) {
				continue
			}
			if labelled || onlyAddresses || strings.Contains(visible, "/") || strings.HasPrefix(visible, "www.") {
				return true
			}
		}
	}
	return false
}

// Explicit URL syntax identifies an intended address even if it is malformed.
// Such a project field should never become a professional claim.
func projectAddressField(text string) bool {
	lower := strings.ToLower(text)
	return webLinkTarget(text) != "" || strings.Contains(text, "://") || strings.HasPrefix(text, "//") || strings.HasPrefix(lower, "www.") || emailRe.MatchString(text)
}
