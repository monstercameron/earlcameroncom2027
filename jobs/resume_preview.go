//go:build !js || !wasm

package jobs

import (
	"context"
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

func comparableResume(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		trimmed := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(trimmed, "•"):
			lines[i] = strings.TrimSpace(strings.TrimPrefix(trimmed, "•"))
		case strings.HasPrefix(trimmed, "- "), strings.HasPrefix(trimmed, "* "):
			lines[i] = strings.TrimSpace(trimmed[2:])
		default:
			lines[i] = trimmed
		}
	}
	return strings.Join(strings.Fields(strings.Join(lines, "\n")), " ")
}

// Keep punctuation and accents significant. Wrap spaces around normalized text
// so a whole word such as Go cannot match inside a longer word such as Golang.
func previewWords(text string) string {
	return " " + comparableResume(norm.NFC.String(text)) + " "
}

type previewBlock struct {
	PreviewOmission
	words string
}

// Use the archived file's physical line numbers. If the import parser has
// joined, split or reordered a legacy layout, keep the ordinary line diff.
func previewBlocks(reference string) []previewBlock {
	raw := strings.Split(norm.NFC.String(reference), "\n")
	fields := parseResumeFields(reference, Profile{})
	if len(raw) != len(fields) {
		return nil
	}
	for i, field := range fields {
		line := strings.TrimSpace(raw[i])
		if field.Kind == "heading" {
			line = strings.ToUpper(strings.TrimSuffix(line, ":"))
		} else if body, marked := sourceBullet(line); marked {
			line = body
		}
		if line != field.Text {
			return nil
		}
	}

	var blocks []previewBlock
	add := func(kind, label string, start, end int) {
		for start < end && strings.TrimSpace(raw[start]) == "" {
			start++
		}
		for end > start && strings.TrimSpace(raw[end-1]) == "" {
			end--
		}
		if start < end {
			words := strings.TrimSpace(previewWords(strings.Join(raw[start:end], "\n")))
			blocks = append(blocks, previewBlock{PreviewOmission{kind, label, start + 1, end}, words})
		}
	}
	kind, start, work := "identity", 0, false
	for i := 0; i < len(fields); {
		line := fields[i]
		switch {
		case line.Kind == "heading":
			add(kind, "", start, i)
			add("heading", line.Text, i, i+1)
			work = pipelineSection(line.Text) == "EXPERIENCE"
			i++
			kind, start = "content", i
		case work && line.Kind == "roleTitle" && i+1 < len(fields) && fields[i+1].Kind == "roleEmployer":
			add(kind, "", start, i)
			label := line.Text + " at " + fields[i+1].Text
			end := i + 2
			if end < len(fields) && fields[end].Kind == "roleDates" {
				end++
			}
			for end < len(fields) && (fields[end].Kind == "bullet" || fields[end].Kind == "blank") {
				end++
			}
			add("employment", label, i, end)
			i, start = end, end
		case work && line.Kind == "role":
			// "Title, Employer | dates" on one line, as this app writes it.
			add(kind, "", start, i)
			label, _, _ := strings.Cut(line.Text, " | ")
			if parts := splitEmploymentHeading(line.Text, ""); len(parts) > 1 {
				label = parts[0].Text + " at " + parts[1].Text
			}
			end := i + 1
			for end < len(fields) && (fields[end].Kind == "bullet" || fields[end].Kind == "blank") {
				end++
			}
			add("employment", label, i, end)
			i, start = end, end
		default:
			i++
		}
	}
	add(kind, "", start, len(fields))
	return blocks
}

// Count ways to read the complete preview by keeping or dropping whole blocks.
// Two paths to the same byte offset suffice to establish ambiguity. Keep the
// counts so the unique path, when one exists, can be traced back to source lines.
func retainedPreviewBlocks(blocks []previewBlock, actual string) []bool {
	text := strings.TrimSpace(actual) + " "
	paths := []map[int]int{{0: 1}}
	for _, block := range blocks {
		part := block.words + " "
		previous := paths[len(paths)-1]
		next := make(map[int]int, len(previous))
		for offset, count := range previous {
			next[offset] = min(2, next[offset]+count)
			if strings.HasPrefix(text[offset:], part) {
				end := offset + len(part)
				next[end] = min(2, next[end]+count)
			}
		}
		paths = append(paths, next)
	}
	offset := len(text)
	if paths[len(blocks)][offset] != 1 {
		return nil
	}
	kept := make([]bool, len(blocks))
	for i := len(blocks) - 1; i >= 0; i-- {
		if paths[i][offset] == 0 {
			kept[i] = true
			offset -= len(blocks[i].words) + 1
		}
	}
	return kept
}

func missingPreviewBlocks(reference, actual string) []PreviewOmission {
	blocks := previewBlocks(reference)
	kept := retainedPreviewBlocks(blocks, actual)
	if len(kept) == 0 || blocks[0].Kind != "identity" || !kept[0] {
		return nil
	}

	var missing []PreviewOmission
	hasBody := false
	for i := 1; i < len(blocks); {
		header := blocks[i]
		end := i + 1
		for end < len(blocks) && blocks[end].Kind != "heading" {
			end++
		}
		body := kept[i+1 : end]
		if header.Kind != "heading" || len(body) == 0 {
			return nil
		}
		if !slices.Contains(body, true) {
			first := header.FirstLine
			if kept[i] {
				first = blocks[i+1].FirstLine
			}
			missing = append(missing, PreviewOmission{"section", header.Label, first, blocks[end-1].LastLine})
		} else {
			if !kept[i] {
				return nil
			}
			hasBody = true
			for j := i + 1; j < end; j++ {
				if !kept[j] {
					if blocks[j].Kind != "employment" {
						return nil
					}
					missing = append(missing, blocks[j].PreviewOmission)
				}
			}
		}
		i = end
	}
	if !hasBody {
		return nil
	}
	return missing
}

func incorrectlyDecodedField(want, got string) bool {
	for _, encoding := range []*charmap.Charmap{charmap.ISO8859_1, charmap.Windows1252} {
		changed, _ := encoding.NewDecoder().String(want)
		if changed != want && strings.Join(strings.Fields(changed), " ") == got {
			return true
		}
	}
	return false
}

const previewByteLimit = 128 * 1024

// ResumePreviewIn is the résumé text an employer's site shows after an upload.
type ResumePreviewIn struct {
	JobID      int64  `json:"jobId"`
	DocumentID int64  `json:"documentId,omitempty"` // a saved résumé; blank means the job's newest
	Text       string `json:"text"`
}

// PreviewLine is a résumé line the preview doesn't show as written.
type PreviewLine struct {
	Number   int    `json:"line"` // line in the résumé
	Expected string `json:"expected"`
	// Observed is the preview line that most resembles it, if one does.
	Observed string `json:"observed,omitempty"`
}

// PreviewOmission is a whole section or job the preview leaves out.
type PreviewOmission struct {
	Kind      string `json:"kind"` // section or employment
	Label     string `json:"label"`
	FirstLine int    `json:"firstLine"`
	LastLine  int    `json:"lastLine"`
}

// Preview statuses.
const (
	PreviewMatch     = "match"
	PreviewDifferent = "different"
	PreviewEmpty     = "empty"
)

// ResumePreview reports how an employer's preview differs from the résumé.
type ResumePreview struct {
	Status    string            `json:"status"`
	Message   string            `json:"message"`
	Lines     []PreviewLine     `json:"linesNotFound"`
	Extra     []string          `json:"unexpectedLines"` // preview lines the résumé doesn't have
	Omissions []PreviewOmission `json:"omissions"`
	// Approximate is set when other changes in the preview meant the omissions
	// had to be judged by similar wording.
	Approximate bool `json:"approximateOmissions,omitempty"`
	Encoding    bool `json:"characterEncodingDifference,omitempty"` // é came out as Ã©
	Replacement bool `json:"replacementCharacters,omitempty"`       // é came out as �
	Entities    bool `json:"escapedCharacters,omitempty"`           // & came out as &amp;
	// Resume is the résumé it was compared with.
	Resume ResumeReference `json:"resume"`
}

// CompareResumePreview compares the text an employer's site read from an upload
// with the résumé.
func (s *Store) CompareResumePreview(ctx context.Context, in ResumePreviewIn) (ResumePreview, error) {
	if len(in.Text) > previewByteLimit {
		return ResumePreview{}, InputError("The résumé preview is over 128 KiB.")
	}
	ref, _, err := s.resumeReference(ctx, in.JobID, in.DocumentID)
	if err != nil {
		return ResumePreview{}, err
	}
	r := comparePreview(ref.text, in.Text)
	r.Resume = ref
	return r, nil
}

const (
	replacementChar  = "\uFFFD"
	previewLineLimit = 60
)

// comparePreview keeps punctuation and accents significant: C++ read as C is a
// changed skill. A suspected conversion error explains a difference and never
// excuses it.
func comparePreview(reference, observed string) ResumePreview {
	reference = strings.ReplaceAll(reference, "\r\n", "\n")
	observed = strings.ReplaceAll(observed, "\r\n", "\n")
	r := ResumePreview{Lines: []PreviewLine{}, Extra: []string{}, Omissions: []PreviewOmission{}}
	actual := previewWords(observed)
	if actual == "  " {
		r.Status, r.Message = PreviewEmpty, "The employer's preview has no résumé text."
		return r
	}
	want := previewWords(reference)
	if actual == want {
		r.Status, r.Message = PreviewMatch, "The preview keeps the résumé's wording and order. Spacing, line breaks and bullet marks can differ."
		return r
	}
	r.Status = PreviewDifferent
	decoded := html.UnescapeString(actual)
	for i, source := range strings.Split(reference, "\n") {
		line := previewWords(source)
		if line == "  " || strings.Contains(actual, line) {
			continue
		}
		r.Lines = append(r.Lines, PreviewLine{Number: i + 1, Expected: strings.TrimSpace(source)})
		for _, word := range strings.Fields(line) {
			token := " " + word + " "
			if strings.Contains(actual, token) {
				continue
			}
			if decoded != actual && strings.Contains(decoded, token) {
				r.Entities = true
			}
			for _, encoding := range []*charmap.Charmap{charmap.ISO8859_1, charmap.Windows1252} {
				garbled, _ := encoding.NewDecoder().String(word)
				if garbled != word && strings.Contains(actual, previewWords(garbled)) {
					r.Encoding = true
				}
			}
		}
	}
	r.Encoding = r.Encoding || len(mojibake.FindAllString(observed, -1)) > len(mojibake.FindAllString(reference, -1))
	r.Entities = r.Entities || len(htmlEntity.FindAllString(observed, -1)) > len(htmlEntity.FindAllString(reference, -1))
	r.Replacement = strings.Count(observed, replacementChar) > strings.Count(reference, replacementChar)

	for _, source := range strings.Split(observed, "\n") {
		if line := previewWords(source); line != "  " && !strings.Contains(want, line) {
			r.Extra = append(r.Extra, strings.TrimSpace(source))
		}
	}
	pairPreviewLines(&r)

	r.Omissions = append(r.Omissions, missingPreviewBlocks(reference, actual)...)
	exact := len(r.Omissions) > 0
	if !exact {
		r.Omissions = append(r.Omissions, looseOmissions(reference, observed)...)
		r.Approximate = len(r.Omissions) > 0
	}
	switch {
	case exact:
		r.Message = "The preview leaves out the parts listed below. Everything else matches the résumé."
	case r.Approximate:
		r.Message = "The preview seems to leave out the parts listed below, and other lines changed too."
	case r.Replacement || r.Encoding:
		r.Message = "The preview changed some characters. Correct the spelling in the form."
	case r.Entities:
		r.Message = "The preview shows escaped characters such as &amp;. Correct them in the form."
	case len(r.Lines) == 0 && len(r.Extra) == 0:
		r.Message = "Every résumé line is in the preview, but the order or repetition differs."
	case len(r.Lines) == 0:
		r.Message = "Every résumé line is in the preview, along with extra text."
	default:
		r.Message = "These résumé lines aren't in the preview as written."
	}
	return r
}

// UTF-8 read as Latin-1 or Windows-1252 leaves these pairs behind.
var mojibake = regexp.MustCompile(`[ÃÂÄÅ][\x{80}-\x{BF}\x{152}\x{153}\x{160}\x{161}\x{178}\x{17D}\x{17E}\x{192}\x{2C6}\x{2DC}\x{2013}-\x{203A}\x{20AC}\x{2122}]|â(?:€|\x{80})|ï¿½`)

var htmlEntity = regexp.MustCompile(`(?i)&(?:#[0-9]{1,7}|#x[0-9a-f]{1,6}|amp|lt|gt|quot|apos|nbsp|[lr][sd]quo|[nm]dash|bull|hellip|[a-z](?:acute|grave|circ|uml|tilde|cedil|ring|slash));`)

// pairPreviewLines puts each missing résumé line next to the preview line that
// shares most of its words, so a changed line reads as one change.
func pairPreviewLines(r *ResumePreview) {
	words := func(s string) []string { return strings.Fields(foldPreview(s)) }
	used := make([]bool, len(r.Extra))
	for i := range r.Lines {
		want := words(r.Lines[i].Expected)
		best, bestScore := -1, 0.5
		for j, extra := range r.Extra {
			if used[j] || len(want) == 0 {
				continue
			}
			got := words(extra)
			shared := 0
			left := slices.Clone(got)
			for _, w := range want {
				if k := slices.Index(left, w); k >= 0 {
					left = slices.Delete(left, k, k+1)
					shared++
				}
			}
			if score := 2 * float64(shared) / float64(len(want)+len(got)); score >= bestScore && (best < 0 || score > bestScore) {
				best, bestScore = j, score
			}
		}
		if best >= 0 {
			used[best] = true
			r.Lines[i].Observed = r.Extra[best]
		}
	}
	extra := []string{}
	for j, line := range r.Extra {
		if !used[j] {
			extra = append(extra, line)
		}
	}
	r.Extra = extra
	if len(r.Extra) > previewLineLimit {
		r.Extra = r.Extra[:previewLineLimit]
	}
}

// foldPreview drops accents, damaged characters and punctuation, leaving words
// that survive a bad conversion.
func foldPreview(s string) string {
	s = strings.ToLower(html.UnescapeString(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r > unicode.MaxASCII && !unicode.IsSpace(r):
			continue
		case r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '#'):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	return " " + strings.Join(strings.Fields(b.String()), " ") + " "
}

// looseOmissions finds sections and jobs with no trace in a preview that also
// changed other text. It needs every line of the part to be gone, so a reworded
// job isn't called missing.
func looseOmissions(reference, observed string) []PreviewOmission {
	text := foldPreview(observed)
	shown := func(s string) bool {
		line := foldPreview(s)
		return strings.TrimSpace(line) != "" && strings.Contains(text, line)
	}
	words := func(s string) float64 {
		found, total := 0, 0
		for _, w := range strings.Fields(foldPreview(s)) {
			if len(w) < 4 {
				continue
			}
			total++
			if strings.Contains(text, " "+w+" ") {
				found++
			}
		}
		if total == 0 {
			return 0
		}
		return float64(found) / float64(total)
	}
	gone := func(lines []string) bool {
		for _, l := range lines {
			if shown(l) {
				return false
			}
		}
		return words(strings.Join(lines, " ")) < 0.5
	}
	var out []PreviewOmission
	blocks := previewBlocks(reference)
	raw := strings.Split(norm.NFC.String(reference), "\n")
	body := func(b previewBlock) []string {
		var lines []string
		for _, l := range raw[b.FirstLine-1 : b.LastLine] {
			if strings.TrimSpace(l) != "" {
				lines = append(lines, l)
			}
		}
		return lines
	}
	kept := 0
	for i := 0; i < len(blocks); {
		if blocks[i].Kind != "heading" {
			i++
			continue
		}
		end := i + 1
		var lines []string
		for end < len(blocks) && blocks[end].Kind != "heading" {
			lines = append(lines, body(blocks[end])...)
			end++
		}
		switch {
		case len(lines) == 0:
		case gone(lines):
			out = append(out, PreviewOmission{Kind: "section", Label: blocks[i].Label, FirstLine: blocks[i].FirstLine, LastLine: blocks[end-1].LastLine})
		default:
			kept++
			for _, b := range blocks[i+1 : end] {
				if b.Kind == "employment" && gone(body(b)) {
					out = append(out, b.PreviewOmission)
				}
			}
		}
		i = end
	}
	if kept == 0 {
		return nil // nothing of the résumé's body is there, so this isn't its preview
	}
	return out
}
