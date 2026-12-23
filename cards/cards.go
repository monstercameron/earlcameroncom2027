// Package cards holds the interactive cards a chat reply can show: a tool
// call's arguments, checked on the server and drawn by the page.
package cards

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Questions are asked with answers to tap. The owner's answers come back as
// their next message.
type Questions struct {
	Questions []Question `json:"questions"`
}

type Question struct {
	Ask     string   `json:"ask"`
	Kind    string   `json:"kind"` // one, many, rank or text
	Options []string `json:"options,omitempty"`
}

// Plan is what deep research will do, for the owner to agree to.
type Plan struct {
	Title string   `json:"title"`
	Steps []string `json:"steps"`
}

// Look is a page for the browser to draw, so that the model can see it.
type Look struct {
	Doc   string `json:"doc"`
	Title string `json:"title"`
	Phone bool   `json:"phone,omitempty"`
}

// Work is a long job's list of steps, ticked off as they are done.
type Work struct {
	Steps []Todo `json:"steps"`
}

type Todo struct {
	Text string `json:"text"`
	Done bool   `json:"done,omitempty"`
}

type Quiz struct {
	Title     string     `json:"title"`
	Questions []QuizItem `json:"questions"`
}

// QuizItem has the text of the right option as its Answer.
type QuizItem struct {
	Ask     string   `json:"ask"`
	Options []string `json:"options"`
	Answer  string   `json:"answer"`
	Why     string   `json:"why"`
	Hint    string   `json:"hint,omitempty"`
}

type Deck struct {
	Title string  `json:"title"`
	Cards []Flash `json:"cards"`
}

type Flash struct {
	Front string `json:"front"`
	Back  string `json:"back"`
}

type Recipe struct {
	Title       string       `json:"title"`
	Serves      int          `json:"serves"`
	Time        string       `json:"time,omitempty"`
	Ingredients []Ingredient `json:"ingredients"`
	Steps       []Cook       `json:"steps"`
}

type Ingredient struct {
	Amount float64 `json:"amount,omitempty"`
	Unit   string  `json:"unit,omitempty"`
	Name   string  `json:"name"`
}

// Cook is a step of a recipe; Minutes gives it a timer.
type Cook struct {
	Text    string  `json:"text"`
	Minutes float64 `json:"minutes,omitempty"`
}

type Translation struct {
	Text   string   `json:"text"`
	Result string   `json:"result"`
	From   string   `json:"from"`          // language names, as the reader would say them
	To     string   `json:"to"`            //
	Lang   string   `json:"lang"`          // the code of To, such as fr or pt-BR
	Say    string   `json:"say,omitempty"` // how it is pronounced
	Note   string   `json:"note,omitempty"`
	Others []string `json:"others,omitempty"` // other ways to say it
}

type Weather struct {
	Place string  `json:"place"`
	Temp  float64 `json:"temp"` // °C
	Feels float64 `json:"feels"`
	Wind  float64 `json:"wind"` // km/h
	Damp  int     `json:"damp"` // % humidity
	Code  int     `json:"code"` // WMO weather code
	Days  []Day   `json:"days"`
}

// Places are what was looked for, on a map.
type Places struct {
	Query  string  `json:"query"`
	Places []Place `json:"places"`
}

type Place struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind,omitempty"`
	Where   string  `json:"where,omitempty"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Web     string  `json:"web,omitempty"` // http or https
	Phone   string  `json:"phone,omitempty"`
	Hours   string  `json:"hours,omitempty"`
	Cuisine string  `json:"cuisine,omitempty"`
	About   string  `json:"about,omitempty"`
	Link    string  `json:"link"` // on OpenStreetMap
}

type Day struct {
	Date string  `json:"date"`
	Code int     `json:"code"`
	Max  float64 `json:"max"`
	Min  float64 `json:"min"`
	Rain int     `json:"rain"` // % chance
}

// Approval is a connector's tool waiting for the owner's word.
type Approval struct {
	Connector string          `json:"connector"`
	Tool      string          `json:"tool"`
	Title     string          `json:"title"`
	Args      json.RawMessage `json:"args"`
}

// Form is what a connector asks the owner for, or a page to open.
type Form struct {
	Connector string  `json:"connector"`
	Message   string  `json:"message"`
	URL       string  `json:"url,omitempty"`
	Fields    []Field `json:"fields,omitempty"`
}

type Field struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	About    string   `json:"about,omitempty"`
	Kind     string   `json:"kind"` // text, number, integer, boolean or choice
	Options  []string `json:"options,omitempty"`
	Labels   []string `json:"labels,omitempty"` // of the options, when they differ
	Value    string   `json:"value,omitempty"`
	Required bool     `json:"required,omitempty"`
}

// Tools are the tools whose arguments are a card.
var Tools = []string{"ask_reader", "propose_plan", "make_quiz", "make_flashcards", "show_recipe", "show_translation", "show_events"}

// Read checks a card's arguments and returns them as the page wants them.
func Read(tool string, args []byte) (string, error) {
	switch tool {
	case "ask_reader":
		return check(args, func(v *Questions) error {
			v.Questions = v.Questions[:min(len(v.Questions), 6)]
			for i := range v.Questions {
				q := &v.Questions[i]
				if q.Options = tidy(q.Options); q.Kind == "text" || len(q.Options) == 0 {
					q.Kind, q.Options = "text", nil
				}
				if q.Ask == "" || q.Kind != "text" && len(q.Options) < 2 {
					return errors.New("each question needs its words, and at least two options unless its kind is text")
				}
				if !slices.Contains([]string{"one", "many", "rank", "text"}, q.Kind) {
					q.Kind = "one"
				}
			}
			return some(len(v.Questions), "questions")
		})
	case "propose_plan":
		return check(args, func(v *Plan) error { v.Steps = tidy(v.Steps); return some(len(v.Steps), "steps") })
	case "plan_work":
		return check(args, func(v *Work) error {
			v.Steps = slices.DeleteFunc(v.Steps, func(s Todo) bool { return strings.TrimSpace(s.Text) == "" })
			v.Steps = v.Steps[:min(len(v.Steps), 40)]
			return some(len(v.Steps), "steps")
		})
	case "make_quiz":
		return check(args, func(v *Quiz) error {
			for i := range v.Questions {
				q := &v.Questions[i]
				q.Options = tidy(q.Options)
				at := slices.IndexFunc(q.Options, func(o string) bool { return strings.EqualFold(o, strings.TrimSpace(q.Answer)) })
				if q.Ask == "" || len(q.Options) < 2 || at < 0 {
					return errors.New("each question needs its words, at least two options, and an answer that is exactly one of the options; this one doesn't: " + q.Ask)
				}
				q.Answer = q.Options[at]
			}
			return some(len(v.Questions), "questions")
		})
	case "make_flashcards":
		return check(args, func(v *Deck) error {
			v.Cards = slices.DeleteFunc(v.Cards, func(c Flash) bool { return c.Front == "" || c.Back == "" })
			return some(len(v.Cards), "cards")
		})
	case "show_recipe":
		return check(args, func(v *Recipe) error {
			v.Serves = min(max(v.Serves, 1), 200)
			return errors.Join(some(len(v.Ingredients), "ingredients"), some(len(v.Steps), "steps"))
		})
	case "show_events":
		return check(args, readEvents)
	case "show_translation":
		return check(args, func(v *Translation) error {
			if v.Text == "" || v.Result == "" {
				return errors.New("a translation needs text and result")
			}
			return nil
		})
	}
	return "", errors.New("there is no card with that name")
}

func check[T any](args []byte, fn func(*T) error) (string, error) {
	var v T
	if err := json.Unmarshal(args, &v); err != nil {
		return "", errors.New("the arguments don't have the right form: " + err.Error())
	}
	if err := fn(&v); err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func some(n int, what string) error {
	if n == 0 {
		return errors.New("there are no " + what)
	}
	return nil
}

func tidy(l []string) []string {
	out := []string{}
	for _, s := range l {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Sides are chats that a reply began, which work side by side.
type Sides struct {
	Batch string `json:"batch"`
	Chats []Side `json:"chats"`
}

type Side struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Parse reads a card on the page.
func Parse[T any](data string) (v T, ok bool) { return v, json.Unmarshal([]byte(data), &v) == nil }

// Sky is a weather code in words, with a picture.
func Sky(code int) (words, picture string) {
	switch {
	case code == 0:
		return "Clear", "☀️"
	case code == 1:
		return "Mostly clear", "🌤️"
	case code == 2:
		return "Partly cloudy", "⛅"
	case code == 3:
		return "Cloudy", "☁️"
	case code == 45 || code == 48:
		return "Fog", "🌫️"
	case code >= 51 && code <= 57:
		return "Drizzle", "🌦️"
	case code >= 61 && code <= 67:
		return "Rain", "🌧️"
	case code >= 71 && code <= 77 || code == 85 || code == 86:
		return "Snow", "🌨️"
	case code >= 80 && code <= 82:
		return "Showers", "🌦️"
	case code >= 95:
		return "Thunderstorms", "⛈️"
	}
	return "Unknown", "·"
}
