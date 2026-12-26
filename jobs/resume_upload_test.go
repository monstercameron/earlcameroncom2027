//go:build !js || !wasm

package jobs

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestEmployerUploadInstructions(t *testing.T) {
	for _, tc := range []struct {
		name, text         string
		field              bool
		allowed, preferred []string
		max                int64
		check              bool
	}{
		{name: "Mochi posting", text: "Submit your resume as a PDF.", allowed: []string{"pdf"}},
		{name: "Procom posting", text: "Create Word templates.\nPlease send your resume in Word format only.", allowed: []string{"docx"}},
		{name: "scoped field", text: "Résumé / CV\nAccepted file types: .pdf, .docx, .txt\nMax size 2 MiB\nCover letter: PDF required", allowed: []string{"pdf", "docx", "txt"}, max: 2097152},
		{name: "case and strict size", text: "Upload your CV (DOCX, under 3 KB)", allowed: []string{"docx"}, max: 2999},
		{name: "follow-up size", text: "Submit your résumé as a DOCX.\nMaximum file size 1 KB", allowed: []string{"docx"}, max: 1000},
		{name: "skills with leading dot", text: "Show your experience with .NET on your resume."},
		{name: "mixed instructions and skills", text: "Send your resume as PDF with an example of your Word skills.", check: true},
		{name: "unknown named format", text: "Your résumé must be in XPS format.", check: true},
		{name: "plural", text: "Résumés must be sent as a PDF.", allowed: []string{"pdf"}},
		{name: "irrelevant skills", text: "Submit a résumé describing your Microsoft Word skills. PDF rendering is required.\nUpload your cover letter as a PDF."},
		{name: "both skills", text: "Your resume should demonstrate both teamwork and leadership."},
		{name: "legacy Word", text: "Submit your résumé in Microsoft Word (.doc) format.", allowed: []string{"doc"}},
		{name: "preference", text: "PDF preferred, but DOCX accepted", field: true, allowed: []string{"pdf", "docx"}, preferred: []string{"pdf"}},
		{name: "alternatives", text: "Upload your résumé as PDF or Word (Word preferred).", allowed: []string{"pdf", "docx"}, preferred: []string{"docx"}},
		{name: "soft Word", text: "Word preferred", field: true, preferred: []string{"docx"}},
		{name: "combined packet", text: "Upload your resume and cover letter as one PDF.", check: true},
		{name: "prohibition", text: "Do not upload a PDF résumé.", check: true},
		{name: "multiple attachments", text: "Send your resume in PDF and Word.", check: true},
		{name: "unsupported", text: "Submit your CV as RTF.", allowed: []string{"rtf"}},
		{name: "unknown type", text: "Submit your CV in .xps format.", check: true},
		{name: "worded limit", text: "Maximum file size: two megabytes", field: true, check: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p uploadLimits
			p.readInstructions(tc.text, "Fixture", tc.field)
			var a []string
			for _, group := range p.allowed {
				a = append(a, group...)
			}
			var max int64
			if p.maxBytes != nil {
				max = *p.maxBytes
			}
			if !reflect.DeepEqual(a, tc.allowed) || !reflect.DeepEqual(p.preferred, tc.preferred) || max != tc.max || p.unresolved != tc.check {
				t.Fatalf("allowed=%v preferred=%v max=%d check=%v evidence=%v", a, p.preferred, max, p.unresolved, p.evidence)
			}
		})
	}
}

func TestUploadFieldTypesAndSize(t *testing.T) {
	out, err := allowedUploadFormats(" .PDF, application/pdf, application/msword, APPLICATION/VND.OPENXMLFORMATS-OFFICEDOCUMENT.WORDPROCESSINGML.DOCUMENT, text/plain ")
	if err != nil || !reflect.DeepEqual(out, []string{"pdf", "application/msword", "docx", "txt"}) {
		t.Fatal(out, err)
	}
	if _, err := allowedUploadFormats(".docx .pdf"); err == nil {
		t.Fatal("ambiguous list parsed")
	}
	for text, want := range map[string]int64{"1 KB": 1000, "1 KiB": 1024, "<0.5 KiB": 511, "<=512 bytes": 512, "0.0015 KB": 1, "<1.1 B": 1} {
		if got, err := uploadSize(text); err != nil || got != want {
			t.Errorf("%s: %d %v", text, got, err)
		}
	}
	for _, text := range []string{"", "0", "-5", "five MB", "<<2 KB", "<=<20 B", "2 MB + 1"} {
		if _, err := uploadSize(text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestChooseResumeUpload(t *testing.T) {
	const plain = "Sam Example\nsam@example.com\nEXPERIENCE\nAnalyst, Elm | Jan 2020 – Present\n- Built reports.\nSKILLS\nTools: SQL"
	accented := strings.Replace(plain, "Sam", "Zoë", 1)
	garbled := strings.Replace(accented, "Zoë", "ZoÃ«", 1)
	long := strings.Replace(plain, "Analyst, Elm", "Principal Analyst for Regional Transportation Systems, Elm Research Institute for Public Infrastructure (Northeast Campus)", 1)
	noSkills, _, _ := strings.Cut(plain, "\nSKILLS")
	greek := strings.Replace(plain, "Sam", "Σοφία", 1)
	for _, tc := range []struct {
		name, text, posting string
		in                  ResumeUploadIn
		status, format      string
	}{
		{"nothing said", plain, "", ResumeUploadIn{}, UploadDefault, "pdf"},
		{"field types", plain, "", ResumeUploadIn{Accept: ".doc,.docx"}, UploadSelected, "docx"},
		{"any type", plain, "", ResumeUploadIn{Accept: "*/*"}, UploadSelected, "pdf"},
		{"any document type", plain, "", ResumeUploadIn{Accept: "image/*, application/*"}, UploadSelected, "pdf"},
		{"posting wins over the field", plain, "Please send your resume in Word format only.", ResumeUploadIn{Accept: ".pdf,.docx"}, UploadSelected, "docx"},
		{"conflict", plain, "Please send your resume in Word format only.", ResumeUploadIn{Accept: ".pdf"}, UploadNoMatch, ""},
		{"old Word only", plain, "", ResumeUploadIn{Accept: "application/msword"}, UploadNoMatch, ""},
		{"size in bytes", plain, "", ResumeUploadIn{MaxBytes: 1}, UploadNoMatch, ""},
		{"size in words", plain, "", ResumeUploadIn{MaxSize: "1 KB"}, UploadSelected, "txt"},
		{"unclear", plain, "", ResumeUploadIn{Instructions: "Upload your resume and cover letter as one PDF."}, UploadCheckInstructions, ""},
		{"preference", plain, "", ResumeUploadIn{Accept: ".pdf,.docx", Instructions: "Word preferred"}, UploadSelected, "docx"},
		{"damaged preview", accented, "", ResumeUploadIn{Accept: ".pdf,.docx,.txt", PreviewFormat: "PDF", PreviewText: garbled}, UploadSelected, "txt"},
		{"damaged preview, employer prefers Word", accented, "", ResumeUploadIn{Accept: ".pdf,.docx,.txt", Instructions: "Word preferred", PreviewFormat: "pdf", PreviewText: garbled}, UploadSelected, "docx"},
		{"clean preview", accented, "", ResumeUploadIn{Accept: ".pdf,.txt", PreviewFormat: "pdf", PreviewText: accented}, UploadSelected, "pdf"},
		{"section left out", plain, "", ResumeUploadIn{Accept: ".pdf,.docx", PreviewFormat: "pdf", PreviewText: noSkills}, UploadSelected, "docx"},
		{"section left out, PDF only", plain, "", ResumeUploadIn{Accept: ".pdf", PreviewFormat: "pdf", PreviewText: noSkills}, UploadSelected, "pdf"},
		{"long job line", long, "", ResumeUploadIn{Accept: ".pdf,.docx"}, UploadSelected, "docx"},
		{"long job line, nothing said", long, "", ResumeUploadIn{}, UploadDefault, "pdf"},
		{"long job line, PDF only", long, "", ResumeUploadIn{Accept: ".pdf"}, UploadSelected, "pdf"},
		{"letters the PDF can't draw", greek, "", ResumeUploadIn{}, UploadDefault, "docx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := resumeUploadFiles(tc.text, "Sam Example")
			if err != nil {
				t.Fatal(err)
			}
			got, err := chooseResumeUpload(tc.text, tc.posting, files, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			format := ""
			if got.File != nil {
				format = got.File.Format
				if got.File.Filename != "Sam-Example-Resume."+format || got.File.ContentType != uploadTypes[format] || got.File.SizeBytes == 0 {
					t.Errorf("%+v", got.File)
				}
			}
			if got.Status != tc.status || format != tc.format || got.Reason == "" || got.Warnings == nil || got.Evidence == nil {
				t.Errorf("%+v", got)
			}
			if tc.name == "long job line, PDF only" && len(got.Warnings) != 1 {
				t.Error(got.Warnings)
			}
		})
	}
	files, _ := resumeUploadFiles(plain, "Sam Example")
	for _, in := range []ResumeUploadIn{{Accept: ".pdf .docx"}, {MaxSize: "big"}, {MaxBytes: -1}, {PreviewFormat: "rtf"}, {Instructions: strings.Repeat("x", 4097)}, {PreviewText: strings.Repeat("x", previewByteLimit+1)}} {
		if _, err := chooseResumeUpload(plain, "", files, in); !errors.As(err, new(InputError)) {
			t.Errorf("accepted %.60v: %v", in, err)
		}
	}
	// The size limit is exact.
	size := int64(files[1].SizeBytes)
	for limit, want := range map[int64]string{size: UploadSelected, size - 1: UploadNoMatch} {
		if got, _ := chooseResumeUpload(plain, "", files, ResumeUploadIn{Accept: ".docx", MaxBytes: limit}); got.Status != want {
			t.Errorf("limit %d: %+v", limit, got)
		}
	}
}
