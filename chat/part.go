//go:build !js || !wasm

package chat

import (
	"archive/zip"
	"bufio"
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
)

// Parts for a 3D printer. A page shows one with the kit (kit/part.js), which
// also measures it, cuts it open and saves it. A 3MF file goes to a page as an
// STL file, which is all that the page has to know.

//go:embed kit/part.js
var partJS string

const partTag = `<script src="glimmer-part.js"></script>`

var partKit = `<script>` + kitComment.ReplaceAllString(partJS, "") + `</script>`

type point [3]float64

// solid is the triangles of a part, three points each.
type solid struct {
	pts  []point
	kind string
}

const mostPoints = 6_000_000

func isPart(name string, data []byte) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".stl":
		return len(data) > 84 || bytes.HasPrefix(bytes.TrimSpace(data), []byte("solid"))
	case ".3mf":
		return bytes.HasPrefix(data, []byte("PK\x03\x04"))
	case ".obj":
		return bytes.Contains(data[:min(len(data), 1<<20)], []byte("\nv ")) || bytes.HasPrefix(data, []byte("v "))
	}
	return false
}

func readSolid(name string, data []byte) (solid, error) {
	s := solid{kind: strings.ToUpper(strings.TrimPrefix(path.Ext(name), "."))}
	var err error
	switch s.kind {
	case "STL":
		s.pts, err = readSTL(data)
	case "3MF":
		s.pts, err = read3MF(data)
	default:
		s.pts, err = readOBJ(data)
	}
	if err == nil && (len(s.pts) < 3 || len(s.pts) > mostPoints) {
		err = ErrFileKind
	}
	for _, p := range s.pts {
		for _, v := range p {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return s, ErrFileKind
			}
		}
	}
	return s, err
}

func readSTL(data []byte) ([]point, error) {
	if len(data) >= 84 {
		if n := int(binary.LittleEndian.Uint32(data[80:])); n > 0 && n <= (len(data)-84)/50 {
			out := make([]point, 0, n*3)
			for i := range n {
				at := data[84+i*50+12:]
				for k := range 3 {
					var p point
					for a := range 3 {
						p[a] = float64(math.Float32frombits(binary.LittleEndian.Uint32(at[k*12+a*4:])))
					}
					out = append(out, p)
				}
			}
			return out, nil
		}
	}
	var out []point
	in := bufio.NewScanner(bytes.NewReader(data))
	for in.Scan() {
		if f := strings.Fields(in.Text()); len(f) == 4 && strings.EqualFold(f[0], "vertex") {
			out = append(out, pointOf(f[1:]))
		}
	}
	return out[:len(out)/3*3], in.Err()
}

func pointOf(f []string) (p point) {
	for i := range p {
		v, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			v = math.NaN()
		}
		p[i] = v
	}
	return
}

func readOBJ(data []byte) ([]point, error) {
	var at, out []point
	in := bufio.NewScanner(bytes.NewReader(data))
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		f := strings.Fields(in.Text())
		switch {
		case len(f) >= 4 && f[0] == "v":
			at = append(at, pointOf(f[1:4]))
		case len(f) >= 4 && f[0] == "f":
			var face []point
			for _, w := range f[1:] {
				w, _, _ = strings.Cut(w, "/")
				n, _ := strconv.Atoi(w)
				if n < 0 {
					n += len(at) + 1
				}
				if n < 1 || n > len(at) {
					return nil, ErrFileKind
				}
				face = append(face, at[n-1])
			}
			for i := 2; i < len(face); i++ {
				out = append(out, face[0], face[i-1], face[i])
			}
		}
		if len(out) > mostPoints {
			return nil, ErrFileKind
		}
	}
	return out, in.Err()
}

type model3MF struct {
	Unit    string `xml:"unit,attr"`
	Objects []struct {
		ID       string `xml:"id,attr"`
		Vertices []struct {
			X float64 `xml:"x,attr"`
			Y float64 `xml:"y,attr"`
			Z float64 `xml:"z,attr"`
		} `xml:"mesh>vertices>vertex"`
		Triangles []struct {
			A int `xml:"v1,attr"`
			B int `xml:"v2,attr"`
			C int `xml:"v3,attr"`
		} `xml:"mesh>triangles>triangle"`
		Parts []item3MF `xml:"components>component"`
	} `xml:"resources>object"`
	Items []item3MF `xml:"build>item"`
}

type item3MF struct {
	Object string `xml:"objectid,attr"`
	Path   string `xml:"path,attr"` // in another file of the package
	Move   string `xml:"transform,attr"`
}

// xml3MF reads a model's XML, and gives up on one that would fill the memory:
// a small file can unpack to a great many things, or to one that never ends.
type xml3MF struct {
	r            io.Reader
	d            *xml.Decoder
	room         int // for the thing it's reading now
	things, rare int
}

func (x *xml3MF) Read(b []byte) (int, error) {
	if x.room <= 0 {
		return 0, ErrFileKind
	}
	n, err := x.r.Read(b)
	x.room -= n
	return n, err
}

func (x *xml3MF) Token() (xml.Token, error) {
	x.room = 8 << 20
	t, err := x.d.RawToken()
	if s, ok := t.(xml.StartElement); ok {
		if x.things++; s.Name.Local != "vertex" && s.Name.Local != "triangle" {
			x.rare++
		}
		if x.things > mostPoints || x.rare > 200_000 {
			return nil, ErrFileKind
		}
	}
	return t, err
}

func read3MF(data []byte) ([]point, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrFileKind
	}
	files, room := map[string]*model3MF{}, int64(400<<20)
	first := ""
	x := &xml3MF{}
	for _, f := range z.File {
		name := strings.ToLower(strings.TrimPrefix(f.Name, "/"))
		if !strings.HasSuffix(name, ".model") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, ErrFileKind
		}
		in := &io.LimitedReader{R: r, N: room}
		m := &model3MF{}
		x.r, x.d = in, xml.NewDecoder(x)
		err = xml.NewTokenDecoder(x).Decode(m)
		r.Close()
		if room = in.N; err != nil || room <= 0 {
			return nil, ErrFileKind
		}
		if files[name] = m; first == "" || len(m.Items) > 0 && len(files[first].Items) == 0 {
			first = name
		}
	}
	if first == "" {
		return nil, ErrFileKind
	}
	size, ok := map[string]float64{"": 1, "millimeter": 1, "micron": 0.001, "centimeter": 10, "inch": 25.4, "foot": 304.8, "meter": 1000}[files[first].Unit]
	if !ok {
		return nil, ErrFileKind
	}
	var out []point
	steps := 0
	var add func(file string, it item3MF, on func(point) point, mirrored bool, deep int) error
	add = func(file string, it item3MF, on func(point) point, mirrored bool, deep int) error {
		if it.Path != "" {
			file = strings.ToLower(strings.TrimPrefix(it.Path, "/"))
		}
		m := files[file]
		if steps++; m == nil || deep > 8 || steps > 100_000 {
			return ErrFileKind
		}
		move, turned, err := matrix(it.Move)
		if err != nil {
			return err
		}
		mirrored = mirrored != turned
		to := func(p point) point { return on(move(p)) }
		for _, o := range m.Objects {
			if o.ID != it.Object {
				continue
			}
			for _, t := range o.Triangles {
				if mirrored { // or its outside would be in
					t.B, t.C = t.C, t.B
				}
				for _, n := range []int{t.A, t.B, t.C} {
					if n < 0 || n >= len(o.Vertices) || len(out) > mostPoints {
						return ErrFileKind
					}
					v := o.Vertices[n]
					out = append(out, to(point{v.X, v.Y, v.Z}))
				}
			}
			for _, p := range o.Parts {
				if err := add(file, p, to, mirrored, deep+1); err != nil {
					return err
				}
			}
			return nil
		}
		return ErrFileKind
	}
	scale := func(p point) point { return point{p[0] * size, p[1] * size, p[2] * size} }
	for _, it := range files[first].Items {
		if err := add(first, it, scale, false, 0); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// matrix is how a part is moved, and whether that also mirrors it.
func matrix(s string) (move func(point) point, mirrors bool, err error) {
	if strings.TrimSpace(s) == "" {
		return func(p point) point { return p }, false, nil
	}
	f := strings.Fields(s)
	if len(f) != 12 {
		return nil, false, ErrFileKind
	}
	var m [12]float64
	for i := range f {
		v, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return nil, false, ErrFileKind
		}
		m[i] = v
	}
	turn := m[0]*(m[4]*m[8]-m[5]*m[7]) - m[1]*(m[3]*m[8]-m[5]*m[6]) + m[2]*(m[3]*m[7]-m[4]*m[6])
	return func(p point) (out point) {
		for i := range out {
			out[i] = p[0]*m[i] + p[1]*m[3+i] + p[2]*m[6+i] + m[9+i]
		}
		return
	}, turn < 0, nil
}

// stl is the part as a binary STL file.
func (s solid) stl() []byte {
	var b bytes.Buffer
	b.Grow(84 + len(s.pts)/3*50)
	b.Write(make([]byte, 80))
	le := binary.LittleEndian
	b.Write(le.AppendUint32(nil, uint32(len(s.pts)/3)))
	for i := 0; i+2 < len(s.pts); i += 3 {
		row := make([]byte, 0, 50)
		n, l := s.normal(i)
		for _, v := range n {
			row = le.AppendUint32(row, math.Float32bits(float32(v/max(l, 1e-30))))
		}
		for _, p := range s.pts[i : i+3] {
			for _, v := range p {
				row = le.AppendUint32(row, math.Float32bits(float32(v)))
			}
		}
		b.Write(append(row, 0, 0))
	}
	return b.Bytes()
}

// normal of the triangle that begins at i, and its length: twice the area.
func (s solid) normal(i int) (point, float64) {
	a, b, c := s.pts[i], s.pts[i+1], s.pts[i+2]
	u, v := point{b[0] - a[0], b[1] - a[1], b[2] - a[2]}, point{c[0] - a[0], c[1] - a[1], c[2] - a[2]}
	n := point{u[1]*v[2] - u[2]*v[1], u[2]*v[0] - u[0]*v[2], u[0]*v[1] - u[1]*v[0]}
	return n, math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
}

// about says what the part is like, for the model.
func (s solid) about(name string) string {
	lo, hi := s.pts[0], s.pts[0]
	area, vol := 0.0, 0.0
	ids := map[[3]int64]int{}
	id := func(p point) int {
		k := [3]int64{int64(math.Round(p[0] * 1e4)), int64(math.Round(p[1] * 1e4)), int64(math.Round(p[2] * 1e4))}
		n, ok := ids[k]
		if !ok {
			n = len(ids)
			ids[k] = n
		}
		return n
	}
	edges := map[[2]int]int{}
	check := len(s.pts) <= 1_500_000
	for i := 0; i+2 < len(s.pts); i += 3 {
		n, l := s.normal(i)
		area += l / 2
		for k := range 3 {
			vol += s.pts[i][k] * n[k] / 6
			for _, p := range s.pts[i : i+3] {
				lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
			}
		}
		if !check {
			continue
		}
		t := [3]int{id(s.pts[i]), id(s.pts[i+1]), id(s.pts[i+2])}
		if t[0] == t[1] || t[1] == t[2] || t[0] == t[2] {
			continue
		}
		for k := range 3 {
			if a, b := t[k], t[(k+1)%3]; a < b {
				edges[[2]int{a, b}]++
			} else {
				edges[[2]int{b, a}]--
			}
		}
	}
	open := 0
	for _, n := range edges {
		open += btoi(n != 0)
	}
	closed := ""
	switch {
	case !check:
	case open == 0:
		closed = " Its surface is closed."
	default:
		closed = fmt.Sprintf(" Its surface isn't closed: %d edges are open or turned the wrong way.", open)
	}
	n := func(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }
	return fmt.Sprintf("A 3D part (%s, %d triangles), %s × %s × %s mm, from (%s, %s, %s) to (%s, %s, %s). Volume %s cm³, surface %s cm².%s\nA page can show it with the part kit: glimmerPart(\"#part\", {src: \"chatfile:%s\"}). fetch(\"chatfile:%s\") gives its bytes%s.",
		s.kind, len(s.pts)/3, n(hi[0]-lo[0]), n(hi[1]-lo[1]), n(hi[2]-lo[2]), n(lo[0]), n(lo[1]), n(lo[2]), n(hi[0]), n(hi[1]), n(hi[2]), n(math.Abs(vol)/1000), n(area/100), closed,
		name, name, map[bool]string{true: ", as a binary STL file"}[s.kind == "3MF"])
}

func partDoc(name string, data []byte) (Doc, error) {
	s, err := readSolid(name, data)
	if err != nil {
		return Doc{}, errors.New("chat: this 3D file can't be read")
	}
	return Doc{Text: s.about(name)}, nil
}

// partPage is a page that shows a part.
func partPage(title, src string) string {
	return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + html.EscapeString(title) + `</title>` + partTag + `
<style>body { margin: 0 } #part > div { min-height: 100vh }</style></head>
<body><main id="part"></main>
<script>glimmerPart("#part", { src: "` + src + `" })</script>
</body></html>
`
}
