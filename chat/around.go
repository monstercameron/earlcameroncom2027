//go:build !js || !wasm

package chat

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// Pictures anyone may use (Openverse), and places with a map
// (OpenStreetMap).

var (
	picsAPI   = "https://api.openverse.org/v1/images/"
	aroundAPI = "https://nominatim.openstreetmap.org/search"
	tileAPI   = "https://tile.openstreetmap.org/%d/%d/%d.png"
)

// openPic is a picture found on the web, free to use.
type openPic struct {
	Name, Page, By, Licence string
	Data                    []byte
}

func (w *Web) fetch(ctx context.Context, addr, kind string, most int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GlimmerChat/1.0 (personal reader)")
	res, err := w.do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), kind) {
		return nil, fmt.Errorf("%s answered %s", Host(addr), res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if err == nil && int64(len(b)) > most {
		err = errors.New("it is too big")
	}
	return b, err
}

// Pictures finds up to n pictures of something.
func (w *Web) Pictures(ctx context.Context, q string, n int) ([]openPic, error) {
	var out struct {
		Results []struct {
			Title, URL, Creator, License, Thumbnail string
			Version                                 string `json:"license_version"`
			Page                                    string `json:"foreign_landing_url"`
			Width, Height                           int
			Mature                                  bool
		}
	}
	if err := w.getJSON(ctx, "The picture search", picsAPI, url.Values{"q": {q}, "page_size": {"20"}, "mature": {"false"}}, &out); err != nil {
		return nil, err
	}
	l := make([]openPic, len(out.Results))
	var wg sync.WaitGroup
	gate := make(chan struct{}, 4)
	for i, r := range out.Results[:min(len(out.Results), n+3)] { // a few to spare: some are gone
		if r.Mature {
			continue
		}
		wg.Go(func() {
			gate <- struct{}{}
			defer func() { <-gate }()
			src := r.Thumbnail
			if max(r.Width, r.Height) <= 2600 && r.Width > 0 {
				src = r.URL
			}
			b, err := w.fetch(ctx, src, "image/", 12<<20)
			if err != nil && src != r.Thumbnail {
				b, err = w.fetch(ctx, r.Thumbnail, "image/", 12<<20)
			}
			if err != nil {
				return
			}
			if _, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil {
				return
			}
			lic := strings.ToUpper(strings.TrimSpace(r.License + " " + r.Version))
			if r.License != "cc0" && r.License != "pdm" {
				lic = "CC " + lic
			} else if r.License == "pdm" {
				lic = "public domain"
			}
			l[i] = openPic{cmp.Or(clip(strings.TrimSpace(r.Title), 90), "Untitled"), r.Page, cmp.Or(clip(r.Creator, 60), "an unknown author"), lic, b}
		})
	}
	wg.Wait()
	var got []openPic
	for _, p := range l {
		if p.Data != nil && len(got) < n {
			got = append(got, p)
		}
	}
	return got, ctx.Err()
}

// findPictures puts pictures from the web in the reply.
func (t *toolSet) findPictures(ctx context.Context, call *Call, q string, n int) error {
	if !onSites(t.sites, "https://openverse.org") {
		return errors.New("the owner wants you to look only at " + strings.Join(t.sites, ", "))
	}
	if strings.TrimSpace(q) == "" {
		return errors.New("say what to look for")
	}
	if n < 1 {
		n = 4
	}
	l, err := t.c.Web.Pictures(ctx, q, min(n, 8))
	if err != nil {
		return err
	}
	if len(l) == 0 {
		call.Result = "No pictures were found. Try fewer or plainer words."
		return nil
	}
	var b strings.Builder
	for _, p := range l {
		f, err := t.c.attachPicture(ctx, p.Name+" - "+p.By+" ("+p.Licence+").jpg", p.Data)
		if err != nil {
			continue
		}
		s := t.source(p.Page, p.Name, "A picture by "+p.By+", "+p.Licence, "")
		call.Sources, call.Files, t.files = append(call.Sources, s), append(call.Files, f.ID), append(t.files, f)
		t.pics = append(t.pics, t.c.picture(ctx, f.ID)...)
		fmt.Fprintf(&b, "[%d] %s, by %s, %s. In Markdown it is ![%s](/chat/file/%s)\n", s.N, p.Name, p.By, p.Licence, strings.NewReplacer("[", "", "]", "").Replace(p.Name), f.ID)
	}
	call.Result = b.String() + "The pictures follow in this order. The reader already sees them all in your reply, with their names, so don't show them again; use the Markdown only in a document. Cite one by its number, and say so if any isn't what was asked for."
	return nil
}

// Places finds places by name or by kind.
func (w *Web) Places(ctx context.Context, q string) ([]cards.Place, error) {
	var out []struct {
		Name     string
		Display  string `json:"display_name"`
		Category string
		Type     string
		Lat, Lon string
		OsmType  string `json:"osm_type"`
		OsmID    int64  `json:"osm_id"`
		Address  map[string]string
		Tags     map[string]string `json:"extratags"`
	}
	if err := w.getJSON(ctx, "OpenStreetMap", aroundAPI, url.Values{"q": {q}, "format": {"jsonv2"}, "limit": {"10"}, "extratags": {"1"}, "addressdetails": {"1"}, "accept-language": {"en"}}, &out); err != nil {
		return nil, err
	}
	l := []cards.Place{}
	seen := map[string]bool{}
	for _, r := range out {
		lat, err1 := strconv.ParseFloat(r.Lat, 64)
		lon, err2 := strconv.ParseFloat(r.Lon, 64)
		a, tag := r.Address, func(k string) string { return cmp.Or(r.Tags[k], r.Tags["contact:"+k]) }
		p := cards.Place{Name: r.Name, Kind: strings.ReplaceAll(r.Type, "_", " "), Lat: lat, Lon: lon, Phone: clip(tag("phone"), 40), Hours: clip(tag("opening_hours"), 160), Cuisine: strings.NewReplacer("_", " ", ";", ", ").Replace(clip(r.Tags["cuisine"], 80)), About: clip(cmp.Or(r.Tags["description:en"], r.Tags["description"]), 200),
			Link: fmt.Sprintf("https://www.openstreetmap.org/%s/%d", r.OsmType, r.OsmID)}
		if p.Kind == "yes" || p.Kind == "administrative" {
			p.Kind = strings.ReplaceAll(cmp.Or(r.Tags["linked_place"], r.Category), "_", " ")
		}
		if u, err := url.Parse(tag("website")); err == nil && checkURL(u) == nil {
			p.Web = u.String()
		}
		street := strings.TrimSpace(cmp.Or(a["road"], a["square"], a["pedestrian"]) + " " + a["house_number"])
		for _, s := range []string{street, cmp.Or(a["suburb"], a["neighbourhood"]), cmp.Or(a["city"], a["town"], a["village"], a["county"]), a["country"]} {
			if s != "" && s != r.Name && !strings.Contains(p.Where, s) {
				p.Where += map[bool]string{true: ", "}[p.Where != ""] + s
			}
		}
		if p.Name == "" {
			p.Name, _, _ = strings.Cut(r.Display, ",")
		}
		if k := p.Name + p.Where; err1 != nil || err2 != nil || seen[k] {
			continue
		} else {
			seen[k] = true
		}
		l = append(l, p)
	}
	return l, nil
}

func placeWords(l []cards.Place) string {
	var b strings.Builder
	for i, p := range l {
		fmt.Fprintf(&b, "%d. %s", i+1, p.Name)
		for _, s := range [][2]string{{"", p.Kind}, {"", p.Cuisine}, {"", p.Where}, {"open: ", p.Hours}, {"phone: ", p.Phone}, {"website: ", p.Web}, {"note: ", p.About}} {
			if s[1] != "" {
				b.WriteString("; " + s[0] + s[1])
			}
		}
		fmt.Fprintf(&b, "; at %.5f, %.5f\n", p.Lat, p.Lon)
	}
	return b.String() + "The reader sees these on a map with the same numbers and details, so say only which suit them and why. The data is OpenStreetMap's: it has no reviews or prices, and opening hours can be out of date."
}

// tiles are the squares of the map that were lately seen. The browser keeps
// them for two weeks as well, as OpenStreetMap asks.
type tiles struct {
	sync.Mutex
	m map[[3]int][]byte
}

// Tile is a square of the map.
func (w *Web) Tile(ctx context.Context, z, x, y int) ([]byte, error) {
	if z < 0 || z > 19 || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		return nil, ErrNotFound
	}
	k := [3]int{z, x, y}
	w.tiles.Lock()
	b := w.tiles.m[k]
	w.tiles.Unlock()
	if b != nil {
		return b, nil
	}
	b, err := w.fetch(ctx, fmt.Sprintf(tileAPI, z, x, y), "image/png", 1<<20)
	if err != nil {
		return nil, err
	}
	w.tiles.Lock()
	defer w.tiles.Unlock()
	if w.tiles.m == nil || len(w.tiles.m) > 800 {
		w.tiles.m = map[[3]int][]byte{}
	}
	w.tiles.m[k] = b
	return b, nil
}
