//go:build !js || !wasm

package jobs

import (
	"cmp"
	"context"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/encoding/charmap"
)

var uploadTypes = map[string]string{"pdf": "application/pdf", "docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "txt": "text/plain"}

type uploadLimits struct {
	allowed    [][]string // each source limits the available formats independently
	preferred  []string
	maxBytes   *int64
	evidence   []UploadEvidence
	unresolved bool
}

func (p *uploadLimits) permits(ext string) bool {
	for _, formats := range p.allowed {
		if !slices.Contains(formats, ext) {
			return false
		}
	}
	return true
}

func (p *uploadLimits) limit(n int64) {
	if p.maxBytes == nil || n < *p.maxBytes {
		p.maxBytes = &n
	}
}

var sizeValue = regexp.MustCompile(`(?i)^([0-9]+(?:\.[0-9]+)?)\s*(bytes?|[km]i?b|b)?$`)

func uploadSize(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	strict := strings.HasPrefix(raw, "<") && !strings.HasPrefix(raw, "<=")
	if strict {
		raw = strings.TrimPrefix(raw, "<")
	} else {
		raw = strings.TrimPrefix(raw, "<=")
	}
	raw = strings.TrimSpace(raw)
	m := sizeValue.FindStringSubmatch(raw)
	if m == nil {
		return 0, InputError("Enter a file size such as 500 KB, 2 MiB or 250000 bytes.")
	}
	scale := int64(1)
	switch strings.ToLower(m[2]) {
	case "kb":
		scale = 1000
	case "kib":
		scale = 1024
	case "mb":
		scale = 1000000
	case "mib":
		scale = 1048576
	}
	amount, ok := new(big.Rat).SetString(m[1])
	if !ok || amount.Sign() <= 0 {
		return 0, InputError("The size limit must be positive.")
	}
	amount.Mul(amount, new(big.Rat).SetInt64(scale))
	n := new(big.Int).Quo(amount.Num(), amount.Denom())
	if strict && amount.IsInt() {
		n.Sub(n, big.NewInt(1))
	}
	if !n.IsInt64() {
		return 0, InputError("The size limit is too large.")
	}
	return n.Int64(), nil
}

var acceptToken = regexp.MustCompile(`^(?:\.?[a-z0-9][a-z0-9_+-]*|[a-z0-9.+-]+/(?:[a-z0-9.+-]+|\*))$`)

func allowedUploadFormats(raw string) ([]string, error) {
	var formats []string
	for _, entry := range strings.Split(raw, ",") {
		v := strings.ToLower(strings.TrimSpace(entry))
		switch v {
		case "word", "word document", "microsoft word":
			v = "docx"
		case "plain text":
			v = "txt"
		}
		if !acceptToken.MatchString(v) {
			return nil, InputError("Enter accepted types separated by commas, such as .pdf,.docx or application/pdf.")
		}
		for ext, mime := range uploadTypes {
			if v == mime {
				v = ext
				break
			}
		}
		v = strings.TrimPrefix(v, ".")
		switch v {
		case "application/*":
			formats = append(formats, "pdf", "docx")
		case "text/*":
			formats = append(formats, "txt")
		}
		if !slices.Contains(formats, v) {
			formats = append(formats, v)
		}
	}
	return formats, nil
}

var resumeNoun = regexp.MustCompile(`\b(?:resumes?|curriculum vitae|cvs?)\b`)

const uploadFormatPattern = `(?:pdfs?|docx|doc|txt|rtf|odt|docm|pages|zip|png|jpe?g|plain[- ]text|(?:microsoft |ms )?word)`

var formatWord = regexp.MustCompile(`\b` + uploadFormatPattern + `\b`)

var wordExtension = regexp.MustCompile(`\b(?:(?:microsoft |ms )?word)(?: document| format| file)?\s*\(\s*\.(docx?|docm)\s*\)`)

var otherDocument = regexp.MustCompile(`\b(?:cover(?:ing)? letter|portfolio|writing sample|transcript|references|work samples?)s?\b`)

var specialUpload = regexp.MustCompile(`\b(?:combin(?:e|ed)|merg(?:e|ed)|password.protect(?:ed)?|zip archive|both)\b`)

var ambiguousUpload = regexp.MustCompile(`\b(?:not|never|except|excluding|instead|without|rather than|do not|don't|cannot|forbid(?:den)?|avoid)\b|\bno\s+(?:pdf|word|docx?|txt|rtf|plain text)`)

var maxIndicator = regexp.MustCompile(`\b(?:max(?:imum)?|limit|up to|no (?:larger|greater|more) than|at most|under|below|less than|smaller than)\b|<=?`)

var strictIndicator = regexp.MustCompile(`(?:under|below|less than|smaller than|<)\s*$`)

var sizeInText = regexp.MustCompile(`\b[0-9]+(?:\.[0-9]+)?\s*(?:bytes?|[km]i?b)\b`)

var sentenceBreak = regexp.MustCompile(`[.!?][\t ]+`)

var fileLabel = regexp.MustCompile(`^(?:(?:accepted|supported|allowed|required|preferred)\s+)?(?:file (?:types?|formats?|size)|formats?|maximum size|max\.? size|size limit)\b`)

var resumeLabel = regexp.MustCompile(`^(?:(?:upload|attach|submit|send|provide) )?(?:your )?(?:resume|cv|curriculum vitae)(?:\s*[/|]\s*(?:resume|cv))?[\s\.:*]*$`)

var adjacentFormat = regexp.MustCompile(`\b(?:resumes?|cvs?|curriculum vitae)\s*(?:[/|]\s*(?:resume|cv)\s*)?(?:(?:must|should|can|may) be\s+)?(?:(?:uploaded|submitted|provided|sent|attached)\s+)?(?:(?:as|in)\s+)?(?:(?:an?|the|either)\s+)?[\s(:,.\-]*` + uploadFormatPattern + `\b|\b` + uploadFormatPattern + `(?: file| document| format)?\s+(?:resume|cv)\b|\b(?:as|in)\s+(?:an?\s+)?` + uploadFormatPattern + `\s+(?:format|file|document)\b`)

var preferenceBefore = regexp.MustCompile(`\b(?:prefer(?:red|ably)?)[\s:(]+(?:an?\s+)?(\.?\b` + uploadFormatPattern + `\b)`)

var preferenceAfter = regexp.MustCompile(`\b(` + uploadFormatPattern + `)\b(?:\s+format)?\s+(?:is\s+)?preferred\b`)

var formatClause = regexp.MustCompile(`\b(?:file types?|file formats?|format only|accepted formats?|supported formats?|in (?:an? )?[a-z0-9]+ format)\b`)

var attachmentAction = regexp.MustCompile(`\b(?:attach|upload|submit|send|provide)(?:ed|ted)?\b`)

var fileSkillContext = regexp.MustCompile(`\b(?:experience|proficiency|skills?|knowledge|familiarity|expertise|proficient)\b`)

var explicitExtension = regexp.MustCompile(`(?:^|[ ,(:])\.[a-z][a-z0-9]{1,5}\b`)

var exclusionInstruction = regexp.MustCompile(`\b(?:do not|never|don't|cannot|avoid)\s+(?:attach|upload|submit|send)\b`)

var formatAnd = regexp.MustCompile(`\b` + uploadFormatPattern + `\s+and\s+\.?` + uploadFormatPattern + `\b`)

var fileListWords = regexp.MustCompile(`\b(?:or|and|only|please|format|files?|documents?|accepted|preferred|supported|allowed)\b`)

func formatList(t string) bool {
	if !formatWord.MatchString(t) {
		return false
	}
	rest := fileListWords.ReplaceAllString(formatWord.ReplaceAllString(t, ""), "")
	return strings.Trim(rest, " \t\r,./:;()|*-") == ""
}

func formatsInText(t string) []string {
	t = wordExtension.ReplaceAllString(t, "$1")
	var out []string
	for _, word := range formatWord.FindAllString(t, -1) {
		switch word {
		case "pdfs":
			word = "pdf"
		case "plain text", "plain-text":
			word = "txt"
		case "word", "ms word", "microsoft word":
			word = "docx"
		}
		if !slices.Contains(out, word) {
			out = append(out, word)
		}
	}
	return out
}

func uploadText(s string) string {
	return strings.ToLower(strings.NewReplacer("é", "e", "É", "e", "’", "'").Replace(strings.TrimSpace(s)))
}

// Interpret explicit résumé upload instructions. Keep the employer's words
// with the decision. A combined packet or unclear prohibition needs inspection.
func (p *uploadLimits) readInstructions(text, source string, field bool) {
	related := false
	for n, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			related = false
			continue
		}
		for _, part := range sentenceBreak.Split(line, -1) {
			quote := strings.TrimSpace(part)
			t := uploadText(strings.TrimLeft(quote, "#•*- "))
			resume, other := resumeNoun.MatchString(t), otherDocument.MatchString(t)
			label := fileLabel.MatchString(t)
			size := sizeInText.MatchString(t) && maxIndicator.MatchString(t)
			continuation := related && (label || formatList(t) || size && len(strings.Fields(t)) <= 6)
			related = !other && (resumeLabel.MatchString(t) || resume && adjacentFormat.MatchString(t) || continuation)
			if other && !resume || !field && !resume && !continuation {
				continue
			}
			formats := formatsInText(t)
			combined := other && (len(formats) > 0 || specialUpload.MatchString(t) || strings.Contains(t, "one file") || strings.Contains(t, "single file"))
			explicitType := explicitExtension.MatchString(t) && (field || attachmentAction.MatchString(t) && !fileSkillContext.MatchString(t))
			formatInstruction := adjacentFormat.MatchString(t) || formatClause.MatchString(t) || explicitType || exclusionInstruction.MatchString(t)
			if !(size || label || combined || formatInstruction || continuation || field && (len(formats) > 0 || maxIndicator.MatchString(t))) {
				continue
			}
			if len(formats) == 0 && !size && !combined && !label && !formatInstruction && !maxIndicator.MatchString(t) {
				continue
			}
			if resumeLabel.MatchString(t) {
				continue
			}
			e := UploadEvidence{Source: source, Text: quote}
			if !field {
				e.Line = n + 1
			}
			p.evidence = append(p.evidence, e)
			p.applyInstruction(t, formats, size, combined)
		}
	}
}

func (p *uploadLimits) applyInstruction(t string, formats []string, size, combined bool) {
	if combined || len(formats) > 1 && fileSkillContext.MatchString(t) || ambiguousUpload.MatchString(t) || specialUpload.MatchString(t) || formatAnd.MatchString(t) && !strings.Contains(t, "accept") && !strings.Contains(t, "support") && !fileLabel.MatchString(t) {
		p.unresolved = true
		return
	}
	if size {
		matches := sizeInText.FindAllStringIndex(t, -1)
		if len(matches) != 1 {
			p.unresolved = true
			return
		}
		start, end := matches[0][0], matches[0][1]
		value := t[start:end]
		if strictIndicator.MatchString(t[:start]) {
			value = "<" + value
		}
		limit, err := uploadSize(value)
		if err != nil {
			p.unresolved = true
			return
		}
		p.limit(limit)
	}
	if len(formats) == 0 {
		if !size {
			p.unresolved = true
		}
		return
	}
	if !strings.Contains(t, "prefer") {
		p.allowed = append(p.allowed, formats)
		return
	}
	if len(formats) == 1 {
		p.preferred = append(p.preferred, formats[0])
		return
	}
	match := preferenceAfter.FindStringSubmatch(t)
	if len(match) == 0 {
		match = preferenceBefore.FindStringSubmatch(t)
	}
	if len(match) == 0 {
		p.unresolved = true
		return
	}
	p.preferred = append(p.preferred, formatsInText(match[1])...)
	p.allowed = append(p.allowed, formats)
}

// ResumeUploadIn describes the résumé field of an application form.
type ResumeUploadIn struct {
	JobID      int64 `json:"jobId"`
	DocumentID int64 `json:"documentId,omitempty"` // a saved résumé; blank means the job's newest
	// Accept is the field's list of extensions or MIME types, such as ".pdf,.docx".
	Accept string `json:"accept,omitempty"`
	// MaxBytes and MaxSize give the size limit; the smaller one counts. MaxSize
	// takes the form's own words, such as "2 MiB" or "<500 KB".
	MaxBytes int64  `json:"maxBytes,omitempty"`
	MaxSize  string `json:"maxSize,omitempty"`
	// Instructions is the text beside the résumé field, without other attachments.
	Instructions string `json:"instructions,omitempty"`
	// PreviewFormat and PreviewText report how the employer's site read an
	// earlier upload, so a file that came out damaged isn't chosen again.
	PreviewFormat string `json:"previewFormat,omitempty"`
	PreviewText   string `json:"previewText,omitempty"`
}

// UploadEvidence quotes the instruction a choice rests on.
type UploadEvidence struct {
	Source string `json:"source"`
	Text   string `json:"text"`
	Line   int    `json:"line,omitempty"` // line in the saved posting
}

// ResumeUploadFile is one format the résumé can be exported in.
type ResumeUploadFile struct {
	Format      string `json:"format"` // pdf, docx or txt
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	SizeBytes   int    `json:"sizeBytes"`
}

// Upload choice statuses.
const (
	UploadSelected          = "selected"           // matches what the form asks for
	UploadDefault           = "default"            // the form said nothing, so the usual PDF
	UploadCheckInstructions = "check_instructions" // the instructions need a person to read them
	UploadNoMatch           = "no_match"           // no format meets the limits
)

// ResumeUploadChoice is the file to attach and why.
type ResumeUploadChoice struct {
	Status   string             `json:"status"`
	File     *ResumeUploadFile  `json:"file,omitempty"`
	Reason   string             `json:"reason"`
	Warnings []string           `json:"warnings"`
	Evidence []UploadEvidence   `json:"evidence"`
	Files    []ResumeUploadFile `json:"files"` // every format with its real size
	Resume   ResumeReference    `json:"resume"`
}

// SelectResumeUpload picks the résumé format that fits an application form.
func (s *Store) SelectResumeUpload(ctx context.Context, in ResumeUploadIn) (ResumeUploadChoice, error) {
	ref, p, err := s.resumeReference(ctx, in.JobID, in.DocumentID)
	if err != nil {
		return ResumeUploadChoice{}, err
	}
	var posting, notes string
	if ref.JobID > 0 {
		if err := s.conn().QueryRowContext(ctx, `SELECT COALESCE(responsibilities,''), COALESCE(notes,'') FROM jobs WHERE id=?`, ref.JobID).Scan(&posting, &notes); err != nil {
			return ResumeUploadChoice{}, err
		}
	}
	files, err := resumeUploadFiles(ref.text, p.Fields["name"])
	if err != nil {
		return ResumeUploadChoice{}, err
	}
	choice, err := chooseResumeUpload(ref.text, posting, files, in)
	if err != nil {
		return ResumeUploadChoice{}, err
	}
	// Earl's own notes can quote the employer or just say what was sent, so they
	// never decide the format. They are still worth reading before the upload.
	var own uploadLimits
	own.readInstructions(notes, "Job notes", false)
	for _, e := range own.evidence {
		choice.Warnings = append(choice.Warnings, "The notes on this job mention the upload: "+quoteNote(e.Text))
	}
	choice.Resume = ref
	return choice, nil
}

func quoteNote(s string) string { return "“" + clipText(s, 160) + "”" }

func resumeUploadFiles(text, name string) ([]ResumeUploadFile, error) {
	title := strings.TrimSpace(name + " Résumé")
	pdf, _, _, err := RenderResumePDF(text, title, name)
	if err != nil {
		return nil, err
	}
	docx, err := RenderResumeDOCX(text, title, name)
	if err != nil {
		return nil, err
	}
	stem := ResumeFilename(name)
	var out []ResumeUploadFile
	for _, f := range []struct {
		format string
		size   int
	}{{"pdf", len(pdf)}, {"docx", len(docx)}, {"txt", len(strings.TrimSpace(text)) + 1}} {
		out = append(out, ResumeUploadFile{Format: f.format, Filename: stem + "." + f.format, ContentType: uploadTypes[f.format], SizeBytes: f.size})
	}
	return out, nil
}

// chooseResumeUpload applies the form's limits first and quality second: a file
// the form refuses is never offered, however well it reads.
func chooseResumeUpload(text, posting string, files []ResumeUploadFile, in ResumeUploadIn) (ResumeUploadChoice, error) {
	if len(in.Accept) > 1024 || len(in.MaxSize) > 60 || len(in.Instructions) > 4096 {
		return ResumeUploadChoice{}, InputError("The upload field's instructions are too long.")
	}
	if len(in.PreviewText) > previewByteLimit {
		return ResumeUploadChoice{}, InputError("The résumé preview is over 128 KiB.")
	}
	in.PreviewFormat = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(in.PreviewFormat)), ".")
	if in.PreviewFormat != "" && uploadTypes[in.PreviewFormat] == "" {
		return ResumeUploadChoice{}, InputError("Choose pdf, docx or txt for the earlier upload.")
	}
	if in.MaxBytes < 0 {
		return ResumeUploadChoice{}, InputError("The size limit must be positive.")
	}
	var p uploadLimits
	p.readInstructions(posting, "Saved posting", false)
	if s := strings.TrimSpace(in.Instructions); s != "" {
		p.readInstructions(s, "Résumé field", true)
	}
	if s := strings.TrimSpace(in.Accept); s != "" {
		if !strings.Contains(s, "*/*") { // "any file" limits nothing
			formats, err := allowedUploadFormats(s)
			if err != nil {
				return ResumeUploadChoice{}, err
			}
			p.allowed = append(p.allowed, formats)
		}
		p.evidence = append(p.evidence, UploadEvidence{Source: "Résumé field types", Text: s})
	}
	if s := strings.TrimSpace(in.MaxSize); s != "" {
		n, err := uploadSize(s)
		if err != nil {
			return ResumeUploadChoice{}, err
		}
		p.limit(n)
		p.evidence = append(p.evidence, UploadEvidence{Source: "Résumé field size limit", Text: s})
	}
	if in.MaxBytes > 0 {
		p.limit(in.MaxBytes)
		p.evidence = append(p.evidence, UploadEvidence{Source: "Résumé field size limit", Text: strconv.FormatInt(in.MaxBytes, 10) + " bytes"})
	}
	result := ResumeUploadChoice{Warnings: []string{}, Evidence: p.evidence, Files: files}
	if result.Evidence == nil {
		result.Evidence = []UploadEvidence{}
	}
	if p.unresolved {
		result.Status = UploadCheckInstructions
		result.Reason = "The upload instructions need a careful read before choosing a file. They are quoted below."
		return result, nil
	}

	restricted := len(p.allowed) > 0
	wrapped, undrawable := wrappedRoles(text), undrawableRunes(text)
	var preview ResumePreview
	if in.PreviewFormat != "" && strings.TrimSpace(in.PreviewText) != "" {
		preview = comparePreview(text, in.PreviewText)
	}
	garbled := (preview.Encoding || preview.Replacement) && in.PreviewFormat != "txt"
	omitted := len(preview.Omissions) > 0
	order := slices.Clone(p.preferred)
	if garbled && restricted && p.permits("txt") {
		// The employer's other preferences stay first; only the format that came
		// out damaged goes to the back.
		order = slices.DeleteFunc(order, func(ext string) bool { return ext == in.PreviewFormat })
		order = append(order, "txt")
	}
	if undrawable != "" || len(wrapped) > 0 && restricted {
		order = append(order, "docx")
	}
	if omitted && restricted {
		order = append(order, "txt", "docx", "pdf")
		order = slices.DeleteFunc(order, func(ext string) bool { return ext == in.PreviewFormat })
		order = append(order, in.PreviewFormat)
	} else {
		order = append(order, "pdf", "docx", "txt")
	}
	tooLarge := false
	for _, ext := range order {
		i := slices.IndexFunc(files, func(f ResumeUploadFile) bool { return f.Format == ext })
		if i < 0 || !p.permits(ext) {
			continue
		}
		if p.maxBytes != nil && int64(files[i].SizeBytes) > *p.maxBytes {
			tooLarge = true
			continue
		}
		file := files[i]
		result.File = &file
		result.Status, result.Reason = UploadSelected, "The "+uploadNames[ext]+" file fits the formats and size the form asks for."
		if len(p.evidence) == 0 {
			result.Status, result.Reason = UploadDefault, "The form names no format, so this is the "+uploadNames[ext]+" file. Check the résumé field for instructions."
		}
		if slices.Contains(p.preferred, ext) {
			result.Reason += " The employer prefers this format."
		}
		warn := func(s string) { result.Warnings = append(result.Warnings, s) }
		if omitted {
			result.Reason += " The earlier preview left out a section or job."
			if ext != in.PreviewFormat && restricted {
				warn("Check the new preview for the missing part after uploading.")
			} else {
				warn("Compare the text the employer's site shows with the résumé, and add the missing part by hand.")
			}
		}
		if garbled {
			if ext == "txt" {
				result.Reason += " The earlier upload changed some characters, and plain text avoids that."
				warn("Check the spelling in the new preview after uploading.")
			} else if ext == in.PreviewFormat {
				warn("The earlier preview of this format changed some characters. Check the spelling in the form.")
			}
		}
		if undrawable != "" {
			if ext == "pdf" {
				warn("The PDF can't draw these characters: " + undrawable + ". Use the Word or plain text file, or spell them differently.")
			} else {
				result.Reason += " The PDF can't draw some characters in this résumé (" + undrawable + ")."
			}
		}
		if len(wrapped) > 0 {
			switch ext {
			case "pdf":
				warn("Check the job title, employer and dates after uploading. They wrap onto a second line in the PDF: " + strings.Join(wrapped, "; ") + ".")
			case "docx":
				result.Reason += " Long job lines wrap in the PDF, and the Word file keeps each one in a single paragraph."
			}
		}
		if ext == "txt" && !garbled && !omitted {
			warn("Plain text loses the résumé's layout. Prefer PDF or Word where the form allows them.")
		}
		return result, nil
	}
	result.Status = UploadNoMatch
	result.Reason = "The form doesn't accept any format the résumé can be saved in (PDF, Word or plain text)."
	if tooLarge {
		result.Reason = "Every accepted format is over the form's size limit."
	}
	return result, nil
}

var uploadNames = map[string]string{"pdf": "PDF", "docx": "Word", "txt": "plain text"}

// undrawableRunes lists characters the PDF's built-in font has no glyph for.
// They print as dots, so a name or a skill could come out wrong.
func undrawableRunes(text string) string {
	var out []string
	for _, r := range pdfSafeText(text) {
		if r < 0x20 {
			continue
		}
		if _, ok := charmap.Windows1252.EncodeRune(r); !ok && !slices.Contains(out, string(r)) {
			out = append(out, string(r))
		}
	}
	slices.SortFunc(out, cmp.Compare[string])
	if len(out) > 8 {
		out = append(out[:8], "…")
	}
	return strings.Join(out, " ")
}

// wrappedRoles lists the job lines too long for one line of the PDF. Résumé
// readers often cut such a title or employer at the line break.
func wrappedRoles(text string) []string {
	layout, err := layoutResumePDF(text, "", "")
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range layout.lines {
		if l.Kind == "role" && len(l.rows) > 1 {
			out = append(out, clipText(l.Text, 80))
		}
	}
	return out
}
