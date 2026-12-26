//go:build !js || !wasm

package jobs

import (
	"context"
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Capture reply details as values, leaving labels, punctuation and URL paths intact.
var replyEmail = regexp.MustCompile("(?i)[\\pL\\pN.!#$%&'*+/=?^_`{}~-]+@[\\pL\\pN-]+(?:\\.[\\pL\\pN-]+)+")

var replyValue = regexp.MustCompile("(?i)(" + replyEmail.String() + ")|(?:" + phoneRe.String() + ")(?:[ \\t]*(?:ext(?:ension)?\\.?|x|#)[ \\t]*[0-9]+)?")

type replySpan struct {
	kind       string
	start, end int
}

func replySpans(line string) []replySpan {
	var fields []replySpan
	links := resumeWebLinks(line)
	for _, loc := range replyValue.FindAllStringSubmatchIndex(line, -1) {
		if slices.ContainsFunc(links, func(l resumeWebLink) bool { return loc[0] < l.end && loc[1] > l.start }) {
			continue
		}
		kind := "phone"
		if loc[2] >= 0 {
			kind = "email"
		}
		fields = append(fields, replySpan{kind, loc[0], loc[1]})
	}
	return fields
}

// Compare formatting separately from digits. Extension digits retain their own boundary.
var replyExtension = regexp.MustCompile(`(?i)[ \t]*(?:ext(?:ension)?\.?|x|#)[ \t]*([0-9]+)$`)

var phoneSeparators = strings.NewReplacer(" ", "", "\t", "", "(", "", ")", "", "-", "", ".", "")

func sameReplyValue(kind, a, b string) bool {
	if kind == "email" {
		return strings.EqualFold(a, b)
	}
	normalize := func(v string) string {
		return phoneSeparators.Replace(replyExtension.ReplaceAllString(v, "x${1}"))
	}
	return normalize(a) == normalize(b)
}

func profileReply(p Profile, key string) string {
	value := norm.NFC.String(strings.TrimSpace(p.Fields[key]))
	if value == "" || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	if key == "name" {
		if isResumeContactLine(value) {
			return ""
		}
		return value
	}
	spans := replySpans(value)
	if len(spans) == 1 && spans[0] == (replySpan{key, 0, len(value)}) {
		return value
	}
	return ""
}

var callingCodeForm = regexp.MustCompile(`^\+?[1-9][0-9]{0,2}$`)

var phoneDigits = regexp.MustCompile(`^[0-9]+$`)

func phoneParts(value string) (digits, extension string, international bool) {
	value = strings.TrimSpace(value)
	if loc := replyExtension.FindStringSubmatchIndex(value); loc != nil {
		extension = value[loc[2]:loc[3]]
		value = value[:loc[0]]
	}
	international = strings.HasPrefix(value, "+")
	digits = phoneSeparators.Replace(strings.TrimPrefix(value, "+"))
	if !phoneDigits.MatchString(digits) {
		digits = ""
	}
	return
}

// ResumeAutofillIn holds the contact fields an application form filled in from
// an upload. Leave a field nil when the form has no such field; an empty string
// means the form left it blank.
type ResumeAutofillIn struct {
	JobID      int64   `json:"jobId"`
	DocumentID int64   `json:"documentId,omitempty"` // a saved résumé; blank means the job's newest
	Name       *string `json:"name,omitempty"`
	Email      *string `json:"email,omitempty"`
	Phone      *string `json:"phone,omitempty"`
	// CallingCode is the country code chosen in the form's own menu, such as "+1".
	CallingCode *string `json:"callingCode,omitempty"`
}

// Form field statuses shared by the autofill, education and employment checks.
const (
	FieldMatch         = "match"
	FieldDifferent     = "different"
	FieldEmpty         = "empty"
	FieldNoReference   = "no_reference"   // neither the résumé nor the profile has it
	FieldVerifyCountry = "verify_country" // the number agrees and the country is unproven
	FieldOther         = "other_field"    // the value belongs in a neighbouring field
	FieldPartial       = "partial"        // only part of the value
	FieldEncoding      = "encoding"       // é came out as Ã©
	FieldEscaped       = "escaped"        // & came out as &amp;
	FieldNotListed     = "not_listed"     // the entry has no such value
	FieldUnexpected    = "unexpected"     // the profile keeps this off the résumé
	FieldPrecision     = "precision_differs"
	FieldQualification = "qualification_differs" // expected against completed
)

// FormField is the result for one field of an application form.
type FormField struct {
	Field    string `json:"field"`
	Status   string `json:"status"`
	Expected string `json:"expected,omitempty"`
	Observed string `json:"observed,omitempty"`
	Source   string `json:"source,omitempty"` // resume or profile
	Message  string `json:"message"`
}

// ResumeAutofill is the result of checking a form's contact fields.
type ResumeAutofill struct {
	OK       bool            `json:"ok"` // every checked field matches
	Fields   []FormField     `json:"fields"`
	Warnings []string        `json:"warnings"`
	Resume   ResumeReference `json:"resume"`
}

// CompareResumeAutofill checks the name, email, phone and calling code a form
// shows against the résumé, or against the profile where the résumé has none.
func (s *Store) CompareResumeAutofill(ctx context.Context, in ResumeAutofillIn) (ResumeAutofill, error) {
	ref, p, err := s.resumeReference(ctx, in.JobID, in.DocumentID)
	if err != nil {
		return ResumeAutofill{}, err
	}
	r, err := compareAutofill(ref.text, p, in)
	r.Resume = ref
	return r, err
}

func compareAutofill(text string, p Profile, in ResumeAutofillIn) (ResumeAutofill, error) {
	r := ResumeAutofill{OK: true, Fields: []FormField{}, Warnings: []string{}}
	if in.Name == nil && in.Email == nil && in.Phone == nil && in.CallingCode == nil {
		return ResumeAutofill{}, InputError("Give at least one field from the form: name, email, phone or calling code.")
	}
	for _, v := range []*string{in.Name, in.Email, in.Phone} {
		if v != nil && len(*v) > 4096 {
			return ResumeAutofill{}, InputError("Each form field must be 4 KB or less.")
		}
	}
	code := ""
	if in.CallingCode != nil {
		code = strings.TrimSpace(*in.CallingCode)
	}
	if code != "" && !callingCodeForm.MatchString(code) {
		return ResumeAutofill{}, InputError("Give the calling code as one to three digits, such as +1.")
	}
	printed := resumeContacts(text, p)
	reference := func(key string) (string, string) {
		if v := printed[key]; v != "" {
			return v, "resume"
		}
		if v := profileReply(p, key); v != "" {
			return v, "profile"
		}
		return "", ""
	}
	add := func(f FormField) {
		r.Fields = append(r.Fields, f)
		r.OK = r.OK && f.Status == FieldMatch
	}
	for _, f := range []struct {
		key   string
		value *string
	}{{"name", in.Name}, {"email", in.Email}, {"phone", in.Phone}} {
		if f.value == nil {
			continue
		}
		expected, source := reference(f.key)
		field := autofillField(f.key, expected, *f.value, code)
		field.Source = source
		add(field)
	}
	if in.CallingCode != nil {
		expected, source := reference("phone")
		field := callingCodeField(expected, code)
		field.Source = source
		add(field)
	}
	for _, key := range []string{"name", "email", "phone"} {
		now, was := profileReply(p, key), printed[key]
		if now == "" || was == "" {
			continue
		}
		same := sameReplyValue(key, now, was)
		if key == "name" {
			same = equalResumeText(strings.Join(strings.Fields(now), " "), strings.Join(strings.Fields(was), " "))
		}
		if !same {
			r.Warnings = append(r.Warnings, "The "+key+" on this résumé differs from the profile. Check which one this application should use.")
		}
	}
	return r, nil
}

// resumeContacts reads the name, email and phone from the top of a résumé.
func resumeContacts(text string, p Profile) map[string]string {
	out := map[string]string{}
	for _, l := range parseResumeFields(text, p) {
		if l.Kind == "heading" {
			break
		}
		if l.Kind == "name" && !isResumeContactLine(l.Text) {
			out["name"] = l.Text
			continue
		}
		if l.Kind != "contact" && l.Kind != "name" {
			continue
		}
		for _, span := range replySpans(l.Text) {
			if out[span.kind] == "" {
				out[span.kind] = strings.TrimSpace(l.Text[span.start:span.end])
			}
		}
	}
	return out
}

// Messages never repeat the value: they can end up in a log or a chat.
func autofillField(key, expected, observed, code string) FormField {
	f := FormField{Field: key, Expected: expected, Observed: strings.TrimSpace(observed)}
	set := func(status, message string) FormField { f.Status, f.Message = status, message; return f }
	clean := func(s string) string { return strings.Join(strings.Fields(norm.NFC.String(s)), " ") }
	want, got := clean(expected), clean(observed)
	switch {
	case want == "":
		return set(FieldNoReference, "Neither the résumé nor the profile has a "+key+" to compare with.")
	case got == "":
		return set(FieldEmpty, "The form left the "+key+" blank.")
	case strings.Contains(got, replacementChar) && !strings.Contains(want, replacementChar), incorrectlyDecodedField(want, got):
		return set(FieldEncoding, "Text conversion changed the "+key+". Copy it from the résumé.")
	case key == "phone":
		status, message := checkPhone(want, got, code)
		return set(status, message)
	case strings.EqualFold(want, got):
		return set(FieldMatch, "The "+key+" matches.")
	case html.UnescapeString(got) == want:
		return set(FieldEscaped, "The "+key+" shows an escaped character. Copy it from the résumé.")
	}
	return set(FieldDifferent, "The "+key+" differs from the résumé.")
}

func checkPhone(reference, observed, selector string) (status, message string) {
	want, ext, international := phoneParts(reference)
	got, gotExt, explicit := phoneParts(observed)
	match := func() (string, string) { return FieldMatch, "The phone number matches." }
	wrong := func() (string, string) {
		return FieldDifferent, "The phone number differs. Check the number, calling code and extension."
	}
	if got == "" || want == "" || ext != gotExt {
		return wrong()
	}
	code := strings.TrimPrefix(selector, "+")
	if !international && !explicit && code == "" {
		if want == got {
			return match()
		}
		return wrong()
	}
	// An international number on either side says which country to compare in.
	cc := code
	if international || explicit {
		full := want
		if !international {
			full = got
		}
		cc = callingCodeOf(full)
		if cc == "" || code != "" && code != cc {
			return wrong()
		}
	}
	national := func(digits string, isInternational bool) string {
		if isInternational {
			rest, ok := strings.CutPrefix(digits, cc)
			if !ok {
				return ""
			}
			digits = rest
		}
		return stripTrunk(cc, digits)
	}
	a, b := national(want, international), national(got, explicit)
	if international && !explicit && want == got {
		return match() // the form only lost the plus sign
	}
	if len(a) < 4 || a != b {
		return wrong()
	}
	if international && (explicit || code != "") {
		return match()
	}
	return FieldVerifyCountry, "The number matches. Check the country calling code in the form."
}

// callingCodeField checks the form's country menu on its own.
func callingCodeField(reference, code string) FormField {
	f := FormField{Field: "calling_code", Observed: code}
	digits, _, international := phoneParts(reference)
	want := ""
	if international {
		if want = callingCodeOf(digits); want != "" {
			f.Expected = "+" + want
		}
	}
	switch {
	case digits == "":
		f.Status, f.Message = FieldNoReference, "Neither the résumé nor the profile has a phone number to compare with."
	case code == "":
		f.Status, f.Message = FieldEmpty, "The form has no country calling code chosen."
	case want == "":
		f.Status, f.Message = FieldVerifyCountry, "The phone number is written without a country code. Check that the chosen one is right."
	case strings.TrimPrefix(code, "+") == want:
		f.Status, f.Message = FieldMatch, "The calling code matches."
	default:
		f.Status, f.Message = FieldDifferent, "The calling code differs from the phone number's."
	}
	return f
}

// callingCodeOf returns the country calling code at the start of an
// international number. The one- and two-digit codes are a closed list from the
// ITU; every other assigned code has three digits.
func callingCodeOf(digits string) string {
	if len(digits) < 4 || digits[0] == '0' {
		return ""
	}
	if digits[0] == '1' || digits[0] == '7' {
		return digits[:1]
	}
	switch digits[:2] {
	case "20", "27", "30", "31", "32", "33", "34", "36", "39", "40", "41", "43", "44", "45", "46", "47", "48", "49",
		"51", "52", "53", "54", "55", "56", "57", "58", "60", "61", "62", "63", "64", "65", "66",
		"81", "82", "84", "86", "90", "91", "92", "93", "94", "95", "98":
		return digits[:2]
	}
	return digits[:3]
}

// stripTrunk removes the prefix people dial inside a country. Most use a zero.
// Italy and a few others keep the zero as part of the number, so dropping it
// there would accept a wrong number.
func stripTrunk(code, national string) string {
	cut := func(prefix string) string { return strings.TrimPrefix(national, prefix) }
	switch code {
	case "39", "225", "241", "242", "378", "229":
		return national
	case "1":
		if len(national) == 11 {
			return cut("1")
		}
		return national
	case "7":
		if len(national) == 11 {
			return cut("8")
		}
		return national
	case "36":
		return cut("06")
	case "370":
		if len(national) == 9 {
			return strings.TrimLeft(national[:1], "80") + national[1:]
		}
		return national
	}
	return cut("0")
}
