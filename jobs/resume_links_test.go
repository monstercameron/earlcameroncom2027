//go:build !js || !wasm

package jobs

import "testing"

func TestResumeWebAddresses(t *testing.T) {
	for visible, want := range map[string]string{
		"www.example.test/work":                             "https://www.example.test/work",
		"https://portfolio.test:8443/a(b)?a=a%20b&v=2#work": "https://portfolio.test:8443/a(b)?a=a%20b&v=2#work",
		"https://café.test/résumé?label=été#résumé":         "https://xn--caf-dma.test/r%C3%A9sum%C3%A9?label=%C3%A9t%C3%A9#r%C3%A9sum%C3%A9",
		"https://[2001:db8::1]:8080/work":                   "https://[2001:db8::1]:8080/work",
		"candidate@site.test":                               "", "https://name@site.test/x": "", "ftp://site.test/x": "", "file:///sample.docx": "", "//site.test/x": "", "2024.01": "", "Node.js": "", "https://site.test/%Q1": "", "https://site.test/?v=%xy": "",
	} {
		if got := webLinkTarget(visible); got != want {
			t.Errorf("%q: %q, want %q", visible, got, want)
		}
	}
}

func TestContactDomainsAndProfessionalHeadlines(t *testing.T) {
	for _, text := range []string{"folio-example.design", "example.github.io", "Portfolio:folio-example.ai", "Website: asp.net", "café-example.fr", "GitHub: https://user.example.test"} {
		if !isResumeContactLine(text) || len(resumeWebLinks(text)) != 1 {
			t.Errorf("missed contact %q", text)
		}
	}
	for _, text := range []string{"ASP.NET Developer", "Engineer | ASP.NET", "ASP.NET/C# Developer", "Software engineer working on example.com services", "Node.js", "2024.01"} {
		if isResumeContactLine(text) {
			t.Errorf("professional text classified as contact: %q", text)
		}
	}
	if title, details := projectFields("Service (ASP.NET)"); title != "Service (ASP.NET)" || details != "" {
		t.Fatal("technology qualifier treated as an address")
	}
	const field = "Portfolio:folio-example.design"
	links := resumeWebLinks(field)
	if len(links) != 1 || field[links[0].start:links[0].end] != "folio-example.design" {
		t.Fatal("link included its field label", links)
	}
}
