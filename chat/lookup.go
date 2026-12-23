//go:build !js || !wasm

package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Lookups that need no key: Wikipedia, the weather and places (Open-Meteo),
// and exchange rates (the European Central Bank's, through Frankfurter).

var (
	wikiAPI    = "https://%s.wikipedia.org/w/api.php"
	placeAPI   = "https://geocoding-api.open-meteo.com/v1/search"
	weatherAPI = "https://api.open-meteo.com/v1/forecast"
	townAPI    = "https://nominatim.openstreetmap.org/reverse"
	ratesAPI   = "https://api.frankfurter.dev/v1/"
)

func (w *Web) getJSON(ctx context.Context, what, addr string, q url.Values, to any) error {
	return w.get(ctx, what, addr, q, func(b []byte) error { return json.Unmarshal(b, to) })
}

func (w *Web) get(ctx context.Context, what, addr string, q url.Values, read func([]byte) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "GlimmerChat/1.0 (personal reader)")
	req.Header.Set("Accept", "application/json, */*;q=0.5")
	res, err := w.do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == ErrLockdown {
			return err
		}
		return errors.New(what + " couldn't be reached")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", what, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil || read(b) != nil {
		return errors.New(what + " sent something unreadable")
	}
	return nil
}

// Wikipedia searches it in a language, such as en or es.
func (w *Web) Wikipedia(ctx context.Context, q, lang string) ([]Result, error) {
	if len(lang) < 2 || len(lang) > 12 || strings.Trim(lang, "abcdefghijklmnopqrstuvwxyz-") != "" {
		lang = "en"
	}
	type page struct {
		Index                   int
		Title, Extract, FullURL string
		Touched                 string
	}
	var out struct {
		Query struct{ Pages []page }
	}
	base := wikiAPI
	if strings.Contains(base, "%s") {
		base = fmt.Sprintf(base, lang)
	}
	err := w.getJSON(ctx, "Wikipedia", base, url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "generator": {"search"}, "gsrsearch": {q}, "gsrlimit": {"6"},
		"prop": {"extracts|info"}, "exintro": {"1"}, "explaintext": {"1"}, "exlimit": {"6"}, "exchars": {"900"}, "inprop": {"url"}}, &out)
	if err != nil {
		return nil, err
	}
	ps := out.Query.Pages
	slices.SortFunc(ps, func(a, b page) int { return a.Index - b.Index })
	rs := []Result{}
	for _, p := range ps {
		date, _, _ := strings.Cut(p.Touched, "T")
		rs = append(rs, Result{URL: p.FullURL, Title: p.Title + " (Wikipedia)", Snippet: strings.TrimSpace(p.Extract), Date: date})
	}
	return rs, nil
}

// place is somewhere on Earth.
type place struct {
	Name, Country, Admin1, Timezone string
	Latitude, Longitude             float64
	Population                      int
}

func (p place) String() string {
	out := p.Name
	if p.Admin1 != "" && p.Admin1 != p.Name {
		out += ", " + p.Admin1
	}
	if p.Country != "" && p.Country != p.Name {
		out += ", " + p.Country
	}
	return out
}

// findPlace finds a place by name. What follows a comma tells places of the
// same name apart.
func (w *Web) findPlace(ctx context.Context, q string) (place, error) {
	name, rest, _ := strings.Cut(q, ",")
	var out struct{ Results []place }
	if err := w.getJSON(ctx, "The place finder", placeAPI, url.Values{"name": {strings.TrimSpace(name)}, "count": {"20"}, "language": {"en"}}, &out); err != nil {
		return place{}, err
	}
	if len(out.Results) == 0 {
		return place{}, errors.New("there is no place called " + q)
	}
	best, most := out.Results[0], -1
	for _, p := range out.Results {
		n := 0
		for _, w := range searchWords(strings.ToLower(rest)) {
			if in := strings.ToLower(p.Admin1 + " " + p.Country); strings.Contains(in, w) || len(w) <= 3 && initials(p.Country) == w || len(w) == 2 && usState[w] == strings.ToLower(p.Admin1) {
				n++
			}
		}
		if n > most {
			best, most = p, n
		}
	}
	return best, nil
}

// Town is the town at a point.
func (w *Web) Town(ctx context.Context, lat, lon float64) (string, error) {
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return "", errors.New("there is no such place")
	}
	var out struct {
		Address struct{ City, Town, Village, Municipality, County, State, Country string }
	}
	n := func(v float64) []string { return []string{strconv.FormatFloat(v, 'f', 2, 64)} }
	if err := w.getJSON(ctx, "OpenStreetMap", townAPI, url.Values{"lat": n(lat), "lon": n(lon), "format": {"jsonv2"}, "zoom": {"10"}, "accept-language": {"en"}}, &out); err != nil {
		return "", err
	}
	a := out.Address
	p := place{Name: cmp.Or(a.City, a.Town, a.Village, a.Municipality, a.County), Admin1: a.State, Country: a.Country}
	if p.Name == "" {
		return "", errors.New("there is no town there; type one instead")
	}
	return p.String(), nil
}

func initials(s string) string {
	out := ""
	for _, w := range strings.Fields(strings.ToLower(s)) {
		if w != "of" && w != "and" && w != "the" {
			out += w[:1]
		}
	}
	return out
}

var usState = func() map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split("al alabama,ak alaska,az arizona,ar arkansas,ca california,co colorado,ct connecticut,de delaware,fl florida,ga georgia,hi hawaii,id idaho,il illinois,in indiana,ia iowa,ks kansas,ky kentucky,la louisiana,me maine,md maryland,ma massachusetts,mi michigan,mn minnesota,ms mississippi,mo missouri,mt montana,ne nebraska,nv nevada,nh new hampshire,nj new jersey,nm new mexico,ny new york,nc north carolina,nd north dakota,oh ohio,ok oklahoma,or oregon,pa pennsylvania,ri rhode island,sc south carolina,sd south dakota,tn tennessee,tx texas,ut utah,vt vermont,va virginia,wa washington,wv west virginia,wi wisconsin,wy wyoming", ",") {
		out[l[:2]] = l[3:]
	}
	return out
}()

// Weather is a place's weather now and for a week, as a card.
func (w *Web) Weather(ctx context.Context, where string) (cards.Weather, error) {
	p, err := w.findPlace(ctx, where)
	if err != nil {
		return cards.Weather{}, err
	}
	var f struct {
		Current struct {
			Temp  float64 `json:"temperature_2m"`
			Feels float64 `json:"apparent_temperature"`
			Damp  int     `json:"relative_humidity_2m"`
			Code  int     `json:"weather_code"`
			Wind  float64 `json:"wind_speed_10m"`
		}
		Daily struct {
			Time []string
			Code []int     `json:"weather_code"`
			Max  []float64 `json:"temperature_2m_max"`
			Min  []float64 `json:"temperature_2m_min"`
			Rain []int     `json:"precipitation_probability_max"`
		}
	}
	if err := w.getJSON(ctx, "The weather service", weatherAPI, url.Values{"latitude": {fmt.Sprintf("%.4f", p.Latitude)}, "longitude": {fmt.Sprintf("%.4f", p.Longitude)}, "timezone": {"auto"}, "forecast_days": {"7"},
		"current": {"temperature_2m,apparent_temperature,relative_humidity_2m,weather_code,wind_speed_10m"}, "daily": {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max"}}, &f); err != nil {
		return cards.Weather{}, err
	}
	out := cards.Weather{Place: p.String(), Temp: f.Current.Temp, Feels: f.Current.Feels, Wind: f.Current.Wind, Damp: f.Current.Damp, Code: f.Current.Code}
	d := f.Daily
	for i, t := range d.Time {
		if i < len(d.Code) && i < len(d.Max) && i < len(d.Min) {
			v := cards.Day{Date: t, Code: d.Code[i], Max: d.Max[i], Min: d.Min[i]}
			if i < len(d.Rain) {
				v.Rain = d.Rain[i]
			}
			out.Days = append(out.Days, v)
		}
	}
	return out, nil
}

// weatherWords is a forecast as the model reads it.
func weatherWords(v cards.Weather) string {
	var b strings.Builder
	sky, _ := cards.Sky(v.Code)
	f := func(c float64) float64 { return c*9/5 + 32 }
	fmt.Fprintf(&b, "%s now: %s, %.0f °C (%.0f °F), feels like %.0f °C, wind %.0f km/h, humidity %d%%.\n", v.Place, sky, v.Temp, f(v.Temp), v.Feels, v.Wind, v.Damp)
	for _, d := range v.Days {
		sky, _ := cards.Sky(d.Code)
		fmt.Fprintf(&b, "%s: %s, %.0f to %.0f °C (%.0f to %.0f °F), %d%% chance of rain.\n", d.Date, sky, d.Min, d.Max, f(d.Min), f(d.Max), d.Rain)
	}
	return b.String() + "The reader sees this as a card with every day on it, so say only what matters for their question."
}

// Rate converts money, and draws the rate over the last months.
func (w *Web) Rate(ctx context.Context, from, to string, amount float64) (text, chart string, err error) {
	from, to = strings.ToUpper(strings.TrimSpace(from)), strings.ToUpper(strings.TrimSpace(to))
	if len(from) != 3 || len(to) != 3 {
		return "", "", errors.New("currencies are given by their three-letter codes, such as USD")
	}
	if amount == 0 {
		amount = 1
	}
	if from == to {
		return fmt.Sprintf("%g %s", amount, to), "", nil
	}
	var out struct {
		Rates map[string]map[string]float64
	}
	if err := w.getJSON(ctx, "The rates service", ratesAPI+time.Now().AddDate(0, 0, -180).Format("2006-01-02")+"..", url.Values{"base": {from}, "symbols": {to}}, &out); err != nil {
		return "", "", err
	}
	var days []string
	for d := range out.Rates {
		days = append(days, d)
	}
	if len(days) == 0 {
		return "", "", errors.New("there is no rate for " + from + " to " + to)
	}
	slices.Sort(days)
	last := out.Rates[days[len(days)-1]][to]
	chart = "type: line\ntitle: One " + from + " in " + to + "\n\nDay, " + to
	step := max(1, len(days)/26)
	for i := (len(days) - 1) % step; i < len(days); i += step {
		chart += "\n" + days[i] + ", " + strconv.FormatFloat(out.Rates[days[i]][to], 'f', -1, 64)
	}
	first := out.Rates[days[0]][to]
	return fmt.Sprintf("%g %s = %.4g %s at the European Central Bank's rate of %s (1 %s = %g %s). Six months ago it was %g. The reader sees a chart of it.", amount, from, amount*last, to, days[len(days)-1], from, last, to, first), chart, nil
}

// Clock is the time in a place or an IANA zone.
func (w *Web) Clock(ctx context.Context, where string, now time.Time) (string, error) {
	zone, name := where, where
	loc, err := time.LoadLocation(where)
	if err != nil || where == "" {
		p, err := w.findPlace(ctx, where)
		if err != nil {
			return "", err
		}
		zone, name = p.Timezone, p.String()
		if loc, err = time.LoadLocation(zone); err != nil {
			return "", errors.New("the zone of " + name + " isn't known")
		}
	}
	t := now.In(loc)
	return fmt.Sprintf("In %s it is %s (%s, %s).", name, t.Format("15:04 on Monday 2 January 2006"), zone, t.Format("UTC-07:00")), nil
}
