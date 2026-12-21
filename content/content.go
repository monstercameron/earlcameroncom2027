// Package content holds the site's words and numbers, loaded from the JSON in
// data/. The JSON is exported from the design files; edit it there or here.
package content

import (
	"embed"
	"encoding/json"
)

//go:embed data/*.json
var data embed.FS

// Project is one entry in the Repertoire section.
type Project struct {
	Repo   string   `json:"r"`
	Name   string   `json:"name"`
	Href   string   `json:"href"`
	What   string   `json:"what"`
	Also   []string `json:"also"`
	Status []string `json:"status"` // kind, label, detail
	Role   string   `json:"role"`   // hero, support or extra
	Note   string   `json:"note"`
	Code   string   `json:"code"`
}

// Favorite is one write-up on the Encores page.
type Favorite struct {
	Repo        string   `json:"r"`
	Name        string   `json:"name"`
	Lang        string   `json:"lang"`
	Stars       int      `json:"stars"`
	Note        string   `json:"note"`
	Tagline     string   `json:"tagline"`
	DemoURL     string   `json:"demo_url"`
	Stack       []string `json:"stack"`
	HowItWorks  []string `json:"how_it_works"`
	Interesting []string `json:"interesting"`
	Status      string   `json:"status"`
	Created     string   `json:"created"`
	Code        string   `json:"code"`
	Image       *struct {
		Alt     string `json:"alt"`
		Caption string `json:"caption"`
		Tall    bool   `json:"tall"`
	} `json:"image"`
}

// CodeURL is the repository link, defaulting to Earl's account.
func (f Favorite) CodeURL() string {
	if f.Code != "" {
		return f.Code
	}
	return "https://github.com/monstercameron/" + f.Repo
}

// Title is the display name, falling back to the repo name.
func (f Favorite) Title() string {
	if f.Name != "" {
		return f.Name
	}
	return f.Repo
}

// Score is weekly commit counts for the projects drawn in the hero.
type Score struct {
	Start      string   `json:"start"`
	Fetched    string   `json:"fetched"`
	WeekStarts []string `json:"weekStarts"`
	Rows       []struct {
		Name  string `json:"name"`
		Weeks []int  `json:"weeks"`
	} `json:"rows"`
}

var (
	Work      = load[[]Project]("work.json")
	Favorites = load[[]Favorite]("favorites.json")
	Commits   = load[Score]("score.json")

	workES      = loadOr("work.es.json", Work)
	favoritesES = loadOr("favorites.es.json", Favorites)
)

// WorkIn is the Repertoire in language lang, English when there is no
// translation.
func WorkIn(lang string) []Project {
	if lang == "es" {
		return workES
	}
	return Work
}

// FavoritesIn is the Encores write-ups in language lang, English when there
// is no translation.
func FavoritesIn(lang string) []Favorite {
	if lang == "es" {
		return favoritesES
	}
	return Favorites
}

// loadOr loads a translation, falling back to the English when the file is
// missing. A translation that exists but does not parse still panics.
func loadOr[T any](name string, fallback T) T {
	if _, err := data.ReadFile("data/" + name); err != nil {
		return fallback
	}
	return load[T](name)
}

func load[T any](name string) T {
	var v T
	b, err := data.ReadFile("data/" + name)
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		panic("content/" + name + ": " + err.Error())
	}
	return v
}
