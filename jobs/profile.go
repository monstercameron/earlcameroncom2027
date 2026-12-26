//go:build !js || !wasm

package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// ProfileField is one single-value fact on the Profile page.
type ProfileField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
	Group string `json:"group"` // basics, summary, search, accuracy
	Type  string `json:"type,omitempty"`
	Long  bool   `json:"long,omitempty"`
	Value string `json:"value"`
}

// ProfileEntry is one repeatable Experience, Skills, Projects, or Education entry.
type ProfileEntry struct {
	ID       int64  `json:"id"`
	Section  string `json:"section"` // experience, skill, project, education
	Position int    `json:"position"`
	Title    string `json:"title"`
	Org      string `json:"org"`
	Place    string `json:"place"`
	Start    string `json:"start"`
	End      string `json:"end"`
	URL      string `json:"url"`
	Bullets  string `json:"bullets"`
	OnResume bool   `json:"onResume"`
}

// Profile holds all structured user career facts plus base résumé state.
type Profile struct {
	Fields        map[string]string `json:"fields"`
	Basics        []ProfileField    `json:"basics"`
	Summary       []ProfileField    `json:"summary"`
	Search        []ProfileField    `json:"search"`
	Accuracy      []ProfileField    `json:"accuracy"`
	Experience    []ProfileEntry    `json:"experience"`
	Skills        []ProfileEntry    `json:"skills"`
	Projects      []ProfileEntry    `json:"projects"`
	Education     []ProfileEntry    `json:"education"`
	AccuracyNotes []string          `json:"accuracyNotes"`
	GeneratedText string            `json:"generatedText"`
	BaseResume    string            `json:"baseResume"`
	BaseCheck     ResumeCheck       `json:"baseCheck"`
}

var profileFieldDefs = []ProfileField{
	{Key: "name", Label: "Full name", Group: "basics"},
	{Key: "headline", Label: "Headline", Group: "basics", Hint: "The line under your name: your title and focus."},
	{Key: "location", Label: "Location", Group: "basics"},
	{Key: "email", Label: "Email", Group: "basics", Type: "email"},
	{Key: "phone", Label: "Phone", Group: "basics", Type: "tel"},
	{Key: "mailing_address", Label: "Mailing address", Group: "basics", Hint: "For application forms only; never copied into the résumé text."},
	{Key: "website", Label: "Website", Group: "basics", Type: "url"},
	{Key: "github", Label: "GitHub", Group: "basics"},
	{Key: "linkedin", Label: "LinkedIn", Group: "basics"},
	{Key: "devpost", Label: "Devpost", Group: "basics", Hint: "Shown on Profile only; not copied into the résumé text."},
	{Key: "youtube", Label: "YouTube", Group: "basics", Hint: "Shown on Profile only; not copied into the résumé text."},
	{Key: "summary", Label: "Summary", Group: "summary", Long: true, Hint: "Three or four sentences: who you are, what you build, what you want next."},
	{Key: "target_roles", Label: "Roles you want", Group: "search", Long: true},
	{Key: "avoid_roles", Label: "Roles to avoid", Group: "search"},
	{Key: "workplace", Label: "Workplace", Group: "search", Hint: "Remote, hybrid, onsite, or a mix."},
	{Key: "relocation", Label: "Relocation", Group: "search"},
	{Key: "commute", Label: "Longest commute", Group: "search"},
	{Key: "current_pay", Label: "Current pay", Group: "search", Long: true, Hint: "For comparing offers. Private: never copied into the résumé text."},
	{Key: "salary_floor", Label: "Lowest base salary", Group: "search"},
	{Key: "contract", Label: "Contract work", Group: "search"},
	{Key: "authorization", Label: "Work authorization", Group: "search"},
	{Key: "availability", Label: "Can start", Group: "search"},
	{Key: "accuracy_notes", Label: "Claims to keep accurate", Group: "accuracy", Long: true, Hint: "One per line. Guardrails shown when tailoring any résumé."},
}

var validProfileSections = map[string]string{
	"experience": "role",
	"skill":      "skill group",
	"project":    "project",
	"education":  "education entry",
}

// LoadProfile is ReadProfile with BaseCheck, the audit of the base résumé. The
// audit costs far more than the reading, so only a caller that shows it asks.
func (s *Store) LoadProfile(ctx context.Context) (Profile, error) {
	p, err := s.ReadProfile(ctx)
	if err != nil {
		return p, err
	}
	if text := p.BaseText(); strings.TrimSpace(text) != "" {
		p.BaseCheck = CheckResume(text, p, "", "")
	}
	return p, nil
}

// BaseText is the saved base résumé, or without one the profile's own text.
func (p Profile) BaseText() string {
	if strings.TrimSpace(p.BaseResume) == "" {
		return p.GeneratedText
	}
	return p.BaseResume
}

// ReadProfile reads profile_fields, profile_entries, and base_resume. It leaves
// BaseCheck empty.
func (s *Store) ReadProfile(ctx context.Context) (Profile, error) {
	db := s.conn()
	p := Profile{Fields: map[string]string{}}
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM profile_fields`)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return p, err
		}
		p.Fields[k] = v
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return p, err
	}
	for _, f := range profileFieldDefs {
		f.Value = p.Fields[f.Key]
		switch f.Group {
		case "basics":
			p.Basics = append(p.Basics, f)
		case "summary":
			p.Summary = append(p.Summary, f)
		case "search":
			p.Search = append(p.Search, f)
		case "accuracy":
			p.Accuracy = append(p.Accuracy, f)
		}
	}
	p.AccuracyNotes = splitLines(p.Fields["accuracy_notes"])

	erows, err := db.QueryContext(ctx, `SELECT id, section, position, title, org, place, start_date, end_date, url, bullets, on_resume
		FROM profile_entries ORDER BY section, position, id`)
	if err != nil {
		return p, err
	}
	defer erows.Close()
	for erows.Next() {
		var e ProfileEntry
		if err := erows.Scan(&e.ID, &e.Section, &e.Position, &e.Title, &e.Org, &e.Place, &e.Start, &e.End, &e.URL, &e.Bullets, &e.OnResume); err != nil {
			return p, err
		}
		switch e.Section {
		case "experience":
			p.Experience = append(p.Experience, e)
		case "skill":
			p.Skills = append(p.Skills, e)
		case "project":
			p.Projects = append(p.Projects, e)
		case "education":
			p.Education = append(p.Education, e)
		}
	}
	if err := erows.Err(); err != nil {
		return p, err
	}
	p.GeneratedText = ProfileText(p)

	var base string
	if err := db.QueryRowContext(ctx, `SELECT value FROM tracker_settings WHERE key='base_resume'`).Scan(&base); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	p.BaseResume = base
	return p, nil
}

// SaveProfileFields upserts profile_fields values for the given keys.
func (s *Store) SaveProfileFields(ctx context.Context, values map[string]string) error {
	allowed := map[string]bool{}
	for _, f := range profileFieldDefs {
		allowed[f.Key] = true
	}
	db := s.conn()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range values {
		if !allowed[k] {
			continue
		}
		if err := cleanFields(textIn{"That answer", &v, maxProse}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO profile_fields(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=CURRENT_TIMESTAMP`, k, strings.TrimSpace(v)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveProfileEntry creates or updates a repeatable profile entry.
func (s *Store) SaveProfileEntry(ctx context.Context, e ProfileEntry) (int64, error) {
	noun := validProfileSections[e.Section]
	if noun == "" {
		return 0, InputError("Unknown profile section.")
	}
	if err := cleanFields(textIn{"The title", &e.Title, maxLine}, textIn{"The organization", &e.Org, maxLine}, textIn{"The place", &e.Place, maxLine}, textIn{"The link", &e.URL, maxURL}, textIn{"The text", &e.Bullets, maxProse}); err != nil {
		return 0, err
	}
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" {
		return 0, InputError("Give this " + noun + " a title before saving.")
	}
	e.Start = strings.TrimSpace(e.Start)
	e.End = strings.TrimSpace(e.End)
	if !validMonth(e.Start) || !validMonth(e.End) {
		return 0, InputError("Dates must use YYYY-MM or YYYY (or leave blank).")
	}
	db := s.conn()
	onRes := 0
	if e.OnResume {
		onRes = 1
	}
	if e.ID > 0 {
		res, err := db.ExecContext(ctx, `UPDATE profile_entries
			SET title=?, org=?, place=?, start_date=?, end_date=?, url=?, bullets=?, on_resume=?, updated_at=CURRENT_TIMESTAMP
			WHERE id=? AND section=?`,
			e.Title, strings.TrimSpace(e.Org), strings.TrimSpace(e.Place), e.Start, e.End,
			strings.TrimSpace(e.URL), strings.TrimSpace(e.Bullets), onRes, e.ID, e.Section)
		return e.ID, checkedUpdate(res, err)
	}
	res, err := db.ExecContext(ctx, `INSERT INTO profile_entries(title, org, place, start_date, end_date, url, bullets, on_resume, section, position)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(position), 0)+1 FROM profile_entries WHERE section=?))`,
		e.Title, strings.TrimSpace(e.Org), strings.TrimSpace(e.Place), e.Start, e.End,
		strings.TrimSpace(e.URL), strings.TrimSpace(e.Bullets), onRes, e.Section, e.Section)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DeleteProfileEntry deletes one entry by id.
func (s *Store) DeleteProfileEntry(ctx context.Context, id int64) error {
	return checkedUpdate(s.conn().ExecContext(ctx, `DELETE FROM profile_entries WHERE id=?`, id))
}

// MoveProfileEntry reorders an entry up or down within its section.
func (s *Store) MoveProfileEntry(ctx context.Context, id int64, dir string) error {
	db := s.conn()
	var section string
	if err := db.QueryRowContext(ctx, `SELECT section FROM profile_entries WHERE id=?`, id).Scan(&section); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM profile_entries WHERE section=? ORDER BY position, id`, section)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var x int64
		if err := rows.Scan(&x); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, x)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for i, x := range ids {
		if x != id {
			continue
		}
		j := i - 1
		if dir == "down" {
			j = i + 1
		}
		if j >= 0 && j < len(ids) {
			ids[i], ids[j] = ids[j], ids[i]
		}
		break
	}
	for i, x := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE profile_entries SET position=? WHERE id=?`, i+1, x); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetBaseResume returns the saved base résumé text (or generated profile text if empty).
func (s *Store) GetBaseResume(ctx context.Context) (string, error) {
	var base string
	err := s.conn().QueryRowContext(ctx, `SELECT value FROM tracker_settings WHERE key='base_resume'`).Scan(&base)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return base, err
}

// SetBaseResume replaces the saved base résumé in tracker_settings.
func (s *Store) SetBaseResume(ctx context.Context, content string) error {
	if err := cleanFields(textIn{"The résumé", &content, maxProse}); err != nil {
		return err
	}
	_, err := s.conn().ExecContext(ctx, `INSERT INTO tracker_settings(key, value) VALUES('base_resume', ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=CURRENT_TIMESTAMP`, strings.TrimSpace(content))
	return err
}

// ProfileToBaseResume renders the structured profile and saves it as base_resume.
func (s *Store) ProfileToBaseResume(ctx context.Context) (string, error) {
	p, err := s.ReadProfile(ctx)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(p.GeneratedText) == "" {
		return "", InputError("Your profile has no résumé-enabled entries yet.")
	}
	if err := s.SetBaseResume(ctx, p.GeneratedText); err != nil {
		return "", err
	}
	return p.GeneratedText, nil
}

// StandingAnswers returns standard application form answers derived from Profile.
func StandingAnswers(p Profile, compNotes string) map[string]string {
	orDash := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "Not recorded"
		}
		return s
	}
	return map[string]string{
		"work_authorization":  orDash(p.Fields["authorization"]),
		"availability":        orDash(p.Fields["availability"]),
		"relocation":          orDash(p.Fields["relocation"]),
		"workplace":           orDash(p.Fields["workplace"]),
		"contract_work":       orDash(p.Fields["contract"]),
		"salary_expectations": "Lowest base: " + orDash(p.Fields["salary_floor"]) + " · Posting: " + orDash(compNotes),
		"twitter_or_x":        "Leave blank (never share X/Twitter).",
		"education":           "Leave optional education fields blank unless explicitly listed in Profile.",
		"demographics":        "Decline to self-identify unless choosing otherwise.",
	}
}

// ProfileText renders the profile as clean plain résumé text (on_resume entries only).
func ProfileText(p Profile) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(strings.TrimRight(s, " ") + "\n") }
	if p.Fields["name"] != "" {
		line(p.Fields["name"])
	}
	if p.Fields["headline"] != "" {
		line(p.Fields["headline"])
	}
	var contact []string
	for _, k := range []string{"location", "email", "phone", "website", "github", "linkedin"} {
		if v := strings.TrimSpace(p.Fields[k]); v != "" {
			contact = append(contact, v)
		}
	}
	if len(contact) > 0 {
		line(strings.Join(contact, " | "))
	}
	if s := strings.TrimSpace(p.Fields["summary"]); s != "" {
		line("\nSUMMARY")
		line(s)
	}
	section := func(title string, list []ProfileEntry, write func(ProfileEntry)) {
		first := true
		for _, e := range list {
			if !e.OnResume {
				continue
			}
			if first {
				line("\n" + title)
				first = false
			}
			write(e)
		}
	}
	section("EXPERIENCE", p.Experience, func(e ProfileEntry) {
		head := e.Title
		if e.Org != "" {
			head += ", " + e.Org
		}
		if e.Place != "" {
			head += " (" + e.Place + ")"
		}
		if d := dateRange(e.Start, e.End); d != "" {
			head += " | " + d
		}
		line(head)
		for _, l := range splitLines(e.Bullets) {
			line("- " + l)
		}
	})
	section("SKILLS", p.Skills, func(e ProfileEntry) {
		line(e.Title + ": " + strings.Join(splitItems(e.Bullets), ", "))
	})
	section("PROJECTS", p.Projects, func(e ProfileEntry) {
		head := e.Title
		if e.URL != "" {
			head += " (" + e.URL + ")"
		}
		line(head)
		for _, l := range splitLines(e.Bullets) {
			line("- " + l)
		}
	})
	section("EDUCATION AND TRAINING", p.Education, func(e ProfileEntry) {
		head := e.Title
		if e.Org != "" {
			head += ", " + e.Org
		}
		if d := dateRange(e.Start, e.End); d != "" {
			head += " | " + d
		}
		line(head)
	})
	return strings.TrimSpace(b.String())
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-•*"))
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func splitItems(s string) []string {
	var out []string
	depth := 0
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		return depth == 0 && (r == ',' || r == '\n' || r == '·')
	}) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseMonth(s string) (time.Time, bool, bool) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse("2006-01", s); err == nil && plausibleYear(t) {
		return t, true, true
	}
	if t, err := time.Parse("2006", s); err == nil && plausibleYear(t) {
		return t, false, true
	}
	return time.Time{}, false, false
}

func validMonth(s string) bool {
	if strings.TrimSpace(s) == "" {
		return true
	}
	_, _, ok := parseMonth(s)
	return ok
}

func fmtMonth(s string) string {
	t, hasMonth, ok := parseMonth(s)
	if !ok {
		return s
	}
	if hasMonth {
		return t.Format("Jan 2006")
	}
	return t.Format("2006")
}

func dateRange(start, end string) string {
	switch {
	case start == "" && end == "":
		return ""
	case end == "":
		return fmtMonth(start) + " – Present"
	case start == "":
		return fmtMonth(end)
	default:
		return fmtMonth(start) + " – " + fmtMonth(end)
	}
}

func linkFor(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " <>\"'") {
		return ""
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || !strings.Contains(u.Host, ".") {
		return ""
	}
	return s
}

// ParseUploadedResume extracts readable plain text from .txt, .md, .docx, or .pdf uploads.
func ParseUploadedResume(filename string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", InputError("The uploaded file is empty.")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".txt", ".md":
		return strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), nil
	case ".docx":
		return extractDOCXText(data)
	case ".pdf":
		return extractPDFText(data)
	default:
		// Sniff magic bytes
		if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
			return extractDOCXText(data)
		}
		if bytes.HasPrefix(data, []byte("%PDF-")) {
			return extractPDFText(data)
		}
		return "", InputError("Unsupported file format. Upload a .txt, .docx, or .pdf résumé.")
	}
}

func extractDOCXText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", InputError("Could not open DOCX archive.")
	}
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		defer rc.Close()
		dec := xml.NewDecoder(io.LimitReader(rc, 10<<20))
		var lines []string
		var cur strings.Builder
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", InputError("Could not parse DOCX document XML.")
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local == "tab" {
					cur.WriteString("  ")
				} else if t.Name.Local == "br" {
					lines = append(lines, strings.TrimSpace(cur.String()))
					cur.Reset()
				}
			case xml.CharData:
				cur.Write(t)
			case xml.EndElement:
				if t.Name.Local == "p" {
					lines = append(lines, strings.TrimSpace(cur.String()))
					cur.Reset()
				}
			}
		}
		if s := strings.TrimSpace(cur.String()); s != "" {
			lines = append(lines, s)
		}
		out := strings.TrimSpace(strings.Join(lines, "\n"))
		if out == "" {
			return "", InputError("No selectable text found in DOCX.")
		}
		return out, nil
	}
	return "", InputError("DOCX is missing word/document.xml.")
}

// extractPDFText extracts literal text operators from uncompressed PDF streams
// (including our own generated ATS PDFs) and falls back cleanly with guidance
// if a PDF uses compressed/image-only streams.
func extractPDFText(data []byte) (string, error) {
	text := extractRawPDFStrings(data)
	if strings.TrimSpace(text) != "" {
		return text, nil
	}
	return "", fmt.Errorf("%w", InputError("Could not extract plain text from this PDF (it may use compressed streams or scanned images). Upload a .docx or .txt file, or paste your résumé text directly."))
}

func extractRawPDFStrings(data []byte) string {
	var lines []string
	i := 0
	for i < len(data) {
		bt := bytes.Index(data[i:], []byte("BT"))
		if bt < 0 {
			break
		}
		start := i + bt + 2
		et := bytes.Index(data[start:], []byte("ET"))
		if et < 0 {
			break
		}
		block := data[start : start+et]
		i = start + et + 2
		var cur strings.Builder
		for j := 0; j < len(block); j++ {
			if block[j] != '(' {
				continue
			}
			j++
			depth := 1
			for j < len(block) && depth > 0 {
				b := block[j]
				if b == '\\' && j+1 < len(block) {
					j++
					switch block[j] {
					case 'n':
						cur.WriteByte('\n')
					case 'r':
						cur.WriteByte('\r')
					case 't':
						cur.WriteByte('\t')
					case '(', ')', '\\':
						cur.WriteByte(block[j])
					default:
						// Octal escape
						if block[j] >= '0' && block[j] <= '7' {
							val := int(block[j] - '0')
							for k := 0; k < 2 && j+1 < len(block) && block[j+1] >= '0' && block[j+1] <= '7'; k++ {
								j++
								val = val*8 + int(block[j]-'0')
							}
							if val == 0x95 {
								cur.WriteString("- ")
							} else if val == 0x96 || val == 0x97 {
								cur.WriteString(" - ")
							} else if val >= 32 && val <= 126 {
								cur.WriteByte(byte(val))
							}
						}
					}
					j++
					continue
				}
				if b == '(' {
					depth++
				} else if b == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
				if b >= 32 && b <= 126 {
					cur.WriteByte(b)
				}
				j++
			}
		}
		if s := strings.TrimSpace(cur.String()); s != "" {
			lines = append(lines, s)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
