//go:build !js || !wasm

package jobs

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func field(t *testing.T, fields []FormField, name string) FormField {
	t.Helper()
	for _, f := range fields {
		if f.Field == name {
			return f
		}
	}
	t.Fatalf("no %s field in %+v", name, fields)
	return FormField{}
}

func TestAutofillContact(t *testing.T) {
	const resume = "Zoë Mason\nEngineer\nDover, DE | zoe+jobs@example.com | +1 202-555-0197 ext. 12\nSUMMARY\nBuilds tools."
	for _, tc := range []struct{ field, value, code, status string }{
		{"email", "ZOE+JOBS@example.com", "", FieldMatch}, {"email", "zoe@example.com", "", FieldDifferent},
		{"name", "  Zoë   Mason ", "", FieldMatch}, {"name", "Zoe Mason", "", FieldDifferent}, {"name", "Zoe\u0308 Mason", "", FieldMatch},
		{"name", "Zo\uFFFD Mason", "", FieldEncoding}, {"name", "ZoÃ« Mason", "", FieldEncoding}, {"name", "Zo&#235; Mason", "", FieldEscaped},
		{"phone", "+1 (202) 555-0197 x12", "", FieldMatch}, {"phone", "202-555-0197 x12", "", FieldVerifyCountry},
		{"phone", "2025550197 ext. 12", "+1", FieldMatch}, {"phone", "2025550197 x12", "+44", FieldDifferent},
		{"phone", "2025550197", "+1", FieldDifferent}, {"phone", "", "", FieldEmpty},
	} {
		in := ResumeAutofillIn{}
		switch tc.field {
		case "name":
			in.Name = &tc.value
		case "email":
			in.Email = &tc.value
		case "phone":
			in.Phone = &tc.value
			if tc.code != "" {
				in.CallingCode = &tc.code
			}
		}
		r, err := compareAutofill(resume, Profile{}, in)
		if err != nil {
			t.Fatal(err)
		}
		f := field(t, r.Fields, tc.field)
		if f.Status != tc.status || f.Source != "resume" || r.OK != (tc.status == FieldMatch) {
			t.Errorf("%s %q code %q: %+v", tc.field, tc.value, tc.code, f)
		}
		if tc.field == "name" && strings.Contains(f.Message, "Mason") {
			t.Errorf("message repeats the name: %s", f.Message)
		}
	}
}

func TestAutofillFallsBackToProfile(t *testing.T) {
	p := Profile{Fields: map[string]string{"name": "Sam Example", "email": "sam@example.com", "phone": "+44 20 7946 0018"}}
	const resume = "Sam Example\nsam.old@example.com\nEXPERIENCE\nAnalyst"
	r, err := compareAutofill(resume, p, ResumeAutofillIn{Phone: new("020 7946 0018"), CallingCode: new("+44"), Email: new("sam.old@example.com")})
	if err != nil {
		t.Fatal(err)
	}
	if f := field(t, r.Fields, "phone"); f.Status != FieldMatch || f.Source != "profile" {
		t.Error(f)
	}
	if f := field(t, r.Fields, "calling_code"); f.Status != FieldMatch || f.Expected != "+44" {
		t.Error(f)
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "email") {
		t.Error("the résumé's older email should be pointed out", r.Warnings)
	}
	r, _ = compareAutofill("Sam Example\nEXPERIENCE\nAnalyst", Profile{}, ResumeAutofillIn{Email: new("a@example.com"), CallingCode: new("1")})
	if field(t, r.Fields, "email").Status != FieldNoReference || field(t, r.Fields, "calling_code").Status != FieldNoReference {
		t.Error(r)
	}
	for _, in := range []ResumeAutofillIn{{}, {CallingCode: new("abc")}, {CallingCode: new("+0")}, {Name: new(strings.Repeat("x", 5000))}} {
		if _, err := compareAutofill(resume, p, in); !errors.As(err, new(InputError)) {
			t.Errorf("accepted %+v: %v", in, err)
		}
	}
}

func TestPhoneNumbersAcrossCountries(t *testing.T) {
	for _, tc := range []struct{ source, observed, code, status string }{
		{"+44 20 7946 0018", "020 7946 0018", "+44", FieldMatch},
		{"+44 20 7946 0018", "020 7946 0018", "", FieldVerifyCountry},
		{"+39 02 12345678", "02 12345678", "+39", FieldMatch},
		{"+39 02 12345678", "2 12345678", "+39", FieldDifferent},
		{"202-555-0197", "2025550197", "", FieldMatch},
		{"202-555-0197", "2025550197", "+1", FieldVerifyCountry},
		{"202-555-0197", "+1 202-555-0197", "", FieldVerifyCountry},
		{"+1 202-555-0197", "12025550197", "", FieldMatch},
		{"+1 202-555-0197", "1 202 555 0197", "+1", FieldMatch},
		{"+1 202-555-0197", "+1 202-555-0197", "+44", FieldDifferent},
		{"+1 202-555-0197", "202-555-0198", "+1", FieldDifferent},
		{"+7 912 345 67 89", "8 912 345 67 89", "+7", FieldMatch},
		{"+36 1 234 5678", "06 1 234 5678", "+36", FieldMatch},
		{"+370 612 34567", "8 612 34567", "+370", FieldMatch},
		{"+353 1 234 5678", "01 234 5678", "+353", FieldMatch},
		{"+1 202-555-0197", "call me", "+1", FieldDifferent},
	} {
		if got, _ := checkPhone(tc.source, tc.observed, tc.code); got != tc.status {
			t.Errorf("%q against %q with %q: %s, want %s", tc.observed, tc.source, tc.code, got, tc.status)
		}
	}
}

func TestCallingCodeAlone(t *testing.T) {
	for _, tc := range []struct{ reference, code, status string }{
		{"+1 202-555-0197", "+1", FieldMatch}, {"+1 202-555-0197", "44", FieldDifferent},
		{"+353 1 234 5678", "+353", FieldMatch}, {"202-555-0197", "+1", FieldVerifyCountry},
		{"+1 202-555-0197", "", FieldEmpty}, {"", "+1", FieldNoReference},
	} {
		if f := callingCodeField(tc.reference, tc.code); f.Status != tc.status {
			t.Errorf("%q with %q: %+v", tc.reference, tc.code, f)
		}
	}
}

const studyResume = "Sam Example\nsam@example.com\nEDUCATION\nSt. Mary’s College\n  Bachelor of Science (in progress)\nSep 2025 - Expected May 2028\nSt. Mary’s College\n  Bachelor of Arts\nMay 2021\nUniversité du Nord\n  - Undergraduate coursework in Statistics\nSKILLS\n- Tools: SQL"

func TestEducationFields(t *testing.T) {
	const school = "St. Mary’s College"
	for _, tc := range []struct {
		entry                      int
		field, value, status, want string
	}{
		{1, "school", "St. Maryâ\u0080\u0099s College", FieldEncoding, school},
		{1, "school", "St. Maryâ€™s College", FieldEncoding, school},
		{1, "school", "St. Mary&#x2019;s College", FieldEscaped, school},
		{1, "school", "St. Mary's College", FieldDifferent, school},
		{1, "school", "St. Mary’s", FieldPartial, school},
		{1, "school", "", FieldEmpty, school},
		{1, "school", "Bachelor of Science (in progress)", FieldOther, school},
		{1, "credential", "Bachelor of Science", FieldPartial, "Bachelor of Science (in progress)"},
		{2, "credential", "Bachelor of Science (in progress)", FieldDifferent, "Bachelor of Arts"},
		{2, "credential", school, FieldOther, "Bachelor of Arts"},
		{1, "dates", "2025-09 to anticipated 2028-05", FieldMatch, "Sep 2025 - Expected May 2028"},
		{1, "dates", "September 2025 – May 2028", FieldQualification, "Sep 2025 - Expected May 2028"},
		{2, "dates", "05/2021", FieldMatch, "May 2021"},
		{2, "dates", "Graduated May 2021", FieldQualification, "May 2021"},
		{2, "dates", "2021", FieldDifferent, "May 2021"},
		{3, "credential", "", FieldMatch, ""},
		{3, "credential", "Bachelor of Science", FieldNotListed, ""},
		{3, "dates", "2022", FieldNotListed, ""},
		{3, "school", "Universite\u0301 du Nord", FieldMatch, "Université du Nord"},
	} {
		in := ResumeEducationIn{Entry: tc.entry}
		switch tc.field {
		case "school":
			in.School = &tc.value
		case "credential":
			in.Credential = &tc.value
		case "dates":
			in.Dates = &tc.value
		}
		r, err := compareEducation(studyResume, Profile{}, in)
		if err != nil || len(r.Entries) != 3 {
			t.Fatal(r, err)
		}
		if f := field(t, r.Fields, tc.field); f.Status != tc.status || f.Expected != tc.want {
			t.Errorf("%+v: %+v", tc, f)
		}
	}
	for _, in := range []ResumeEducationIn{{Entry: 4, School: new("x")}, {Entry: -1}, {School: new(strings.Repeat("x", 4097))}} {
		if _, err := compareEducation(studyResume, Profile{}, in); !errors.As(err, new(InputError)) {
			t.Errorf("accepted entry %d: %v", in.Entry, err)
		}
	}
}

func TestEducationPicksTheEntryAndFlagsHiddenStudy(t *testing.T) {
	r, err := compareEducation(studyResume, Profile{}, ResumeEducationIn{Credential: new("Bachelor of Arts"), Dates: new("2021-05")})
	if err != nil || r.Selected != 2 || !r.OK {
		t.Fatal(r, err)
	}
	if r, _ = compareEducation(studyResume, Profile{}, ResumeEducationIn{}); len(r.Entries) != 3 || r.Selected != 0 || len(r.Fields) != 0 {
		t.Fatal("no fields should only list the entries", r)
	}
	if r, _ = compareEducation(studyResume, Profile{}, ResumeEducationIn{School: new("St. Mary’s College")}); len(r.Warnings) != 1 {
		t.Error("two entries share this school", r.Warnings)
	}

	hidden := Profile{Education: []ProfileEntry{{Title: "Diploma in Design", Org: "Elm Institute"}}}
	const noStudy = "Sam Example\nsam@example.com\nEXPERIENCE\nAnalyst, Elm | Jan 2020 – Present\n- Built reports."
	r, err = compareEducation(noStudy, hidden, ResumeEducationIn{School: new("Elm Institute"), Credential: new(""), Dates: new("2010")})
	if err != nil || r.OK {
		t.Fatal(r, err)
	}
	if f := field(t, r.Fields, "school"); f.Status != FieldUnexpected || !strings.Contains(f.Message, "keeps") {
		t.Error(f)
	}
	if f := field(t, r.Fields, "credential"); f.Status != FieldMatch {
		t.Error("a blank field is right when the résumé lists no education", f)
	}
	if f := field(t, r.Fields, "dates"); f.Status != FieldUnexpected {
		t.Error(f)
	}
	if r, _ = compareEducation(studyResume+"\nEDUCATION\nElm Institute\n  Diploma in Design", hidden, ResumeEducationIn{}); len(r.Warnings) == 0 {
		t.Error("the résumé prints an entry the profile keeps off", r)
	}

	shown := Profile{Education: []ProfileEntry{{Title: "Diploma in Design", Org: "Elm Institute", Start: "2018-09", End: "2020-06", OnResume: true}}}
	r, _ = compareEducation(noStudy, shown, ResumeEducationIn{School: new("Elm Institute"), Dates: new("09/2018 - 06/2020")})
	if r.Source != "profile" || !r.OK {
		t.Error(r)
	}
}

func jobsProfile() Profile {
	return Profile{Fields: map[string]string{"name": "Sam Example"}, Experience: []ProfileEntry{
		{Title: "Senior Analyst", Org: "Maple Dispatch", Start: "2022-04", OnResume: true, Bullets: "Built Go services."},
		{Title: "Analyst", Org: "Maple Dispatch", Start: "2019-01", End: "2022-03", OnResume: true, Bullets: "Wrote SQL reports."},
		{Title: "Clerk", Org: "Oak, Inc.", Start: "2016-01", End: "2018-12"},
	}}
}

const workResume = "Sam Example\nsam@example.com\nEXPERIENCE\nSenior Analyst, Maple Dispatch (Platform) | Apr 2022 – Present\n- Built Go services.\nAnalyst, Maple Dispatch | Jan 2019 – Mar 2022\n- Wrote SQL reports.\nClerk, Oak, Inc. | 2016 – 2018\n- Filed forms.\nSKILLS\nTools: SQL"

func TestEmploymentFields(t *testing.T) {
	type row struct{ title, employer, dates string }
	for _, tc := range []struct {
		name     string
		in       row
		selected int
		want     row
	}{
		{"exact", row{"Analyst", "Maple Dispatch", "01/2019 to 03/2022"}, 2, row{FieldMatch, FieldMatch, FieldMatch}},
		{"swapped", row{"Maple Dispatch", "Analyst", "Jan 2019 – Mar 2022"}, 2, row{FieldOther, FieldOther, FieldMatch}},
		{"team left out", row{"Senior Analyst", "Maple Dispatch", "Apr 2022 - Current"}, 1, row{FieldMatch, FieldPartial, FieldMatch}},
		{"years only", row{"Analyst", "Maple Dispatch", "2019 – 2022"}, 2, row{FieldMatch, FieldMatch, FieldPrecision}},
		{"employer with a comma", row{"Clerk", "Oak, Inc.", ""}, 3, row{FieldMatch, FieldMatch, FieldEmpty}},
		{"wrong end", row{"Clerk", "Oak, Inc.", "2016 – 2019"}, 3, row{FieldMatch, FieldMatch, FieldDifferent}},
		{"unknown job", row{"Pilot", "Sky", "2001 – 2002"}, 0, row{FieldNotListed, FieldNotListed, FieldNotListed}},
	} {
		r, err := compareEmployment(workResume, jobsProfile(), ResumeEmploymentIn{JobTitle: &tc.in.title, Employer: &tc.in.employer, Dates: &tc.in.dates})
		if err != nil || len(r.Entries) != 3 || r.Selected != tc.selected {
			t.Errorf("%s: %+v %v", tc.name, r, err)
			continue
		}
		got := row{field(t, r.Fields, "job_title").Status, field(t, r.Fields, "employer").Status, field(t, r.Fields, "dates").Status}
		if got != tc.want || r.OK != (tc.name == "exact") {
			t.Errorf("%s: %+v, want %+v (ok %v)", tc.name, got, tc.want, r.OK)
		}
		if tc.name == "swapped" && !strings.Contains(r.Message, "swapped") {
			t.Error(r.Message)
		}
	}
}

func TestEmploymentAgainstTheProfile(t *testing.T) {
	p := jobsProfile()
	r, err := compareEmployment(strings.Replace(workResume, "Jan 2019", "Jan 2018", 1), p, ResumeEmploymentIn{Entry: 2, JobTitle: new("Analyst")})
	if err != nil || !r.OK || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "profile says") {
		t.Fatal(r, err)
	}
	r, _ = compareEmployment(workResume, p, ResumeEmploymentIn{Entry: 3, JobTitle: new("Clerk")})
	if !slices.ContainsFunc(r.Warnings, func(w string) bool { return strings.Contains(w, "keeps this job off") }) {
		t.Error(r.Warnings)
	}
	r, _ = compareEmployment("Sam Example\nsam@example.com\nSKILLS\nSQL", p, ResumeEmploymentIn{Employer: new("Maple Dispatch"), JobTitle: new("Analyst")})
	if r.Source != "profile" || len(r.Entries) != 2 || r.Selected != 2 || !r.OK {
		t.Error("fall back to the jobs the profile puts on résumés", r)
	}
	if r, _ = compareEmployment(workResume, p, ResumeEmploymentIn{}); r.Selected != 0 || len(r.Fields) != 0 || len(r.Entries) != 3 {
		t.Error("no fields should only list the jobs", r)
	}
	for _, in := range []ResumeEmploymentIn{{Entry: 9}, {Entry: -2}, {JobTitle: new(strings.Repeat("x", 4097))}} {
		if _, err := compareEmployment(workResume, p, in); !errors.As(err, new(InputError)) {
			t.Error("accepted", in.Entry, err)
		}
	}
	if r, err := compareEmployment("Sam\nSKILLS\nSQL", Profile{}, ResumeEmploymentIn{JobTitle: new("Analyst")}); err != nil || r.OK || r.Entries == nil {
		t.Error(r, err)
	}
}

func TestResumeReferenceChoosesTheRightText(t *testing.T) {
	ctx, s := context.Background(), openTempStore(t)
	if _, err := s.LoadSampleData(ctx); err != nil {
		t.Fatal(err)
	}
	var jobID, otherID int64
	if err := s.conn().QueryRowContext(ctx, `SELECT min(id), max(id) FROM jobs`).Scan(&jobID, &otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn().ExecContext(ctx, `DELETE FROM application_documents`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.resumeReference(ctx, jobID, 0); !errors.As(err, new(InputError)) {
		t.Fatal("there is no text to compare with yet", err)
	}
	if err := s.SetBaseResume(ctx, workResume); err != nil {
		t.Fatal(err)
	}
	ref, _, err := s.resumeReference(ctx, jobID, 0)
	if err != nil || !ref.Base {
		t.Fatal(ref, err)
	}
	doc, err := s.SaveDocument(ctx, jobID, 0, "Resume", "Tailored", strings.Replace(workResume, "Go services", "Rust services", 1))
	if err != nil {
		t.Fatal(err)
	}
	letter, err := s.SaveDocument(ctx, jobID, 0, "Cover letter", "Letter", "Dear team")
	if err != nil {
		t.Fatal(err)
	}
	if ref, _, err = s.resumeReference(ctx, jobID, 0); err != nil || ref.Base || ref.DocumentID != doc || !strings.Contains(ref.text, "Rust") {
		t.Fatal(ref, err)
	}
	if ref, _, err = s.resumeReference(ctx, 0, doc); err != nil || ref.JobID != jobID {
		t.Fatal(ref, err)
	}
	if ref, _, err = s.resumeReference(ctx, 0, 0); err != nil || !ref.Base || ref.text != workResume {
		t.Fatal(ref, err)
	}
	for _, tc := range []struct {
		job, doc int64
		want     error
	}{{otherID, doc, ErrNotFound}, {999999, 0, ErrNotFound}, {jobID, 999999, ErrNotFound}} {
		if _, _, err := s.resumeReference(ctx, tc.job, tc.doc); !errors.Is(err, tc.want) {
			t.Errorf("job %d document %d: %v", tc.job, tc.doc, err)
		}
	}
	for _, id := range []int64{letter, -1} {
		if _, _, err := s.resumeReference(ctx, jobID, id); !errors.As(err, new(InputError)) {
			t.Errorf("document %d: %v", id, err)
		}
	}

	// Every engine reads the same résumé.
	want := strings.Replace(workResume, "Go services", "Rust services", 1)
	prev, err := s.CompareResumePreview(ctx, ResumePreviewIn{JobID: jobID, Text: want})
	if err != nil || prev.Status != PreviewMatch || prev.Resume.DocumentID != doc {
		t.Fatal(prev, err)
	}
	if _, err := s.CompareResumePreview(ctx, ResumePreviewIn{JobID: jobID, Text: strings.Repeat("x", previewByteLimit+1)}); !errors.As(err, new(InputError)) {
		t.Fatal(err)
	}
	fill, err := s.CompareResumeAutofill(ctx, ResumeAutofillIn{JobID: jobID, Name: new("Sam Example")})
	if err != nil || !fill.OK || fill.Resume.DocumentID != doc {
		t.Fatal(fill, err)
	}
	job, err := s.CompareResumeEmployment(ctx, ResumeEmploymentIn{JobID: jobID, JobTitle: new("Analyst"), Employer: new("Maple Dispatch")})
	if err != nil || job.Selected != 2 {
		t.Fatal(job, err)
	}
	if _, err := s.CompareResumeEducation(ctx, ResumeEducationIn{JobID: jobID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn().ExecContext(ctx, `UPDATE jobs SET responsibilities='Please send your resume in Word format only.', notes='Resume must be a PDF.' WHERE id=?`, jobID); err != nil {
		t.Fatal(err)
	}
	up, err := s.SelectResumeUpload(ctx, ResumeUploadIn{JobID: jobID})
	if err != nil || up.File == nil || up.File.Format != "docx" || up.Resume.DocumentID != doc || len(up.Files) != 3 {
		t.Fatal(up, err)
	}
	if !slices.ContainsFunc(up.Warnings, func(w string) bool { return strings.Contains(w, "Resume must be a PDF") }) {
		t.Error("notes are quoted and never decide the format", up.Warnings)
	}
	chk, err := s.CheckJobResume(ctx, jobID, want)
	if err != nil || chk.Pages != 1 {
		t.Fatal(chk, err)
	}
	if _, err := s.CheckJobResume(ctx, 999999, want); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
