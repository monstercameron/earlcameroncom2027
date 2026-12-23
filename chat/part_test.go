package chat

import (
	"context"
	"strings"
	"testing"
)

const cubeOBJ = "v 0 0 0\nv 10 0 0\nv 10 20 0\nv 0 20 0\nv 0 0 30\nv 10 0 30\nv 10 20 30\nv 0 20 30\nf 4 3 2 1\nf 5 6 7 8\nf 1 2 6 5\nf 2 3 7 6\nf 3 4 8 7\nf -5 1 5 -1\n"

func TestPrintParts(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	s, err := readSolid("cube.obj", []byte(cubeOBJ))
	if err != nil || len(s.pts) != 36 {
		t.Fatal(err, len(s.pts))
	}
	stl := s.stl()
	mesh := `<vertices><vertex x="0" y="0" z="0"/><vertex x="1" y="0" z="0"/><vertex x="0" y="1" z="0"/><vertex x="0" y="0" z="1"/></vertices><triangles><triangle v1="0" v2="2" v3="1"/><triangle v1="0" v2="1" v3="3"/><triangle v1="0" v2="3" v3="2"/><triangle v1="1" v2="2" v3="3"/></triangles>`
	z := newZip()
	z.add("3D/Objects/a.model", `<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02"><resources><object id="7"><mesh>`+mesh+`</mesh></object></resources><build/></model>`)
	z.add("3D/3dmodel.model", `<model unit="centimeter" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" xmlns:p="http://schemas.microsoft.com/3dmanufacturing/production/2015/06"><resources><object id="1"><components><component p:path="/3D/Objects/a.model" objectid="7" transform="1 0 0 0 1 0 0 0 2 0 0 0"/></components></object></resources><build><item objectid="1" transform="1 0 0 0 1 0 0 0 1 5 0 0"/></build></model>`)
	pack := z.bytes()
	for _, v := range []struct {
		name string
		data []byte
		want string
	}{
		{"cube.obj", []byte(cubeOBJ), "OBJ, 12 triangles), 10 × 20 × 30 mm, from (0, 0, 0) to (10, 20, 30). Volume 6 cm³, surface 22 cm². Its surface is closed."},
		{"cube.stl", stl, "STL, 12 triangles), 10 × 20 × 30 mm"},
		{"bit.STL", []byte("solid x\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid"), "3 edges are open"},
		{"two.3mf", pack, "3MF, 4 triangles), 10 × 10 × 20 mm, from (50, 0, 0) to (60, 10, 20). Volume 0.33 cm³"},
	} {
		f, err := c.Attach(ctx, v.name, v.data)
		if err != nil || !strings.Contains(f.Text, v.want) {
			t.Errorf("%s: %v %q", v.name, err, f.Text)
			continue
		}
		o, err := c.Open(ctx, f)
		if err != nil || o.Kind != "html" || !strings.Contains(o.Content, FilePrefix+f.ID) {
			t.Errorf("%s: %v %+v", v.name, err, o)
		}
		if page := c.Carried(ctx, o.Content); (v.name == "cube.stl" || v.name == "two.3mf") && !strings.Contains(page, `"data:model/stl;base64,`) {
			t.Error(v.name, page)
		}
	}
	for name, data := range map[string]string{"x.stl": strings.Repeat("\x01", 90), "x.3mf": "PK\x03\x04", "x.obj": "v 0 0 0\nf 1 2 9\n"} {
		if f, err := c.Attach(ctx, name, []byte(data)); err == nil {
			t.Errorf("%s: %q", name, f.Text)
		}
	}
	if p := Runnable("html", partPage("a <b>", "x")); !strings.Contains(p, "three.js") || !strings.Contains(p, "glimmerPart = async") || strings.Contains(p, "glimmer-part.js") {
		t.Error(p[:min(len(p), 600)])
	}
}

func Test3MFMirroredAndHuge(t *testing.T) {
	model := func(in string) []byte {
		return parted("3D/3dmodel.model", `<model><resources><object id="1"><mesh>`+in+`</mesh></object></resources><build><item objectid="1"/><item objectid="1" transform="-1 0 0 0 1 0 0 0 1 -5 0 0"/></build></model>`)
	}
	s, err := readSolid("x.3mf", model(`<vertices><vertex x="0" y="0" z="0"/><vertex x="10" y="0" z="0"/><vertex x="0" y="10" z="0"/><vertex x="0" y="0" z="60"/></vertices><triangles><triangle v1="0" v2="2" v3="1"/><triangle v1="0" v2="1" v3="3"/><triangle v1="0" v2="3" v3="2"/><triangle v1="1" v2="2" v3="3"/></triangles>`))
	if err != nil || !strings.Contains(s.about("x"), "Volume 2 cm³") {
		t.Error("a part and its mirror image:", err, s.about("x"))
	}
	for name, in := range map[string]string{
		"parts":    strings.Repeat(`<component/>`, 300_000),
		"one name": `<vertices><vertex x="` + strings.Repeat("1", 20<<20) + `"/></vertices>`,
	} {
		b := model(in)
		if _, err := readSolid("x.3mf", b); err == nil {
			t.Errorf("%s: a file of %d bytes was read", name, len(b))
		}
	}
}
