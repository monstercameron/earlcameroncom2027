//go:build !js || !wasm

package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Work on PDFs that exist: putting pages together, picking and turning them,
// and filling in forms.

var pdfSetup = sync.OnceFunc(api.DisableConfigDir) // it would write to the home directory

// onPDF runs fn, which must not take the server down with a broken file.
func onPDF(ctx context.Context, fn func(ctx context.Context, w io.Writer, conf *model.Configuration) error) (out []byte, err error) {
	pdfSetup()
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("that PDF can't be worked on")
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var b bytes.Buffer
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	if err := fn(ctx, &b, conf); err != nil {
		return nil, fmt.Errorf("the PDF couldn't be changed: %s", clip(err.Error(), 300))
	}
	return b.Bytes(), nil
}

func mergePDF(ctx context.Context, in [][]byte) ([]byte, error) {
	if len(in) < 2 {
		return nil, errors.New("mergePDF needs two files or more")
	}
	return onPDF(ctx, func(ctx context.Context, w io.Writer, conf *model.Configuration) error {
		var l []io.ReadSeeker
		for _, b := range in {
			l = append(l, bytes.NewReader(b))
		}
		return api.MergeRaw(ctx, l, w, false, conf)
	})
}

// pagesPDF keeps some pages, in the order given, such as 3,1-2.
func pagesPDF(ctx context.Context, data []byte, pages string) ([]byte, error) {
	return onPDF(ctx, func(ctx context.Context, w io.Writer, conf *model.Configuration) error {
		return api.Collect(ctx, bytes.NewReader(data), w, strings.FieldsFunc(pages, func(r rune) bool { return r == ',' || r == ' ' }), conf)
	})
}

func rotatePDF(ctx context.Context, data []byte, by int, pages string) ([]byte, error) {
	return onPDF(ctx, func(ctx context.Context, w io.Writer, conf *model.Configuration) error {
		return api.Rotate(ctx, bytes.NewReader(data), w, by, strings.FieldsFunc(pages, func(r rune) bool { return r == ',' || r == ' ' }), conf)
	})
}

// FormField is a field of a PDF form.
type FormField struct {
	Name    string   `json:"name"`
	Label   string   `json:"label,omitempty"`
	Kind    string   `json:"kind"`
	Value   any      `json:"value"`
	Options []string `json:"options,omitempty"`
}

// exported is a form as pdfcpu writes and reads it.
type exported struct {
	Header json.RawMessage  `json:"header"`
	Forms  []map[string]any `json:"forms"`
}

// each gives every field of the form, and its kind.
func (f exported) each(fn func(kind string, v map[string]any)) {
	for _, form := range f.Forms {
		for kind, l := range form {
			if l, ok := l.([]any); ok && formKinds[kind] != "" {
				for _, v := range l {
					if v, ok := v.(map[string]any); ok {
						fn(kind, v)
					}
				}
			}
		}
	}
}

func formOf(ctx context.Context, data []byte) (exported, error) {
	b, err := onPDF(ctx, func(ctx context.Context, w io.Writer, conf *model.Configuration) error {
		return api.ExportFormJSON(ctx, bytes.NewReader(data), w, "form.pdf", conf)
	})
	if err != nil {
		return exported{}, errors.New("this PDF has no form that can be filled in")
	}
	var f exported
	return f, json.Unmarshal(b, &f)
}

var formKinds = map[string]string{"textfield": "text", "datefield": "date", "checkbox": "checkbox", "radiobuttongroup": "choice", "combobox": "choice", "listbox": "list"}

func pdfFields(ctx context.Context, data []byte) ([]FormField, error) {
	f, err := formOf(ctx, data)
	if err != nil {
		return nil, err
	}
	out := []FormField{}
	f.each(func(kind string, v map[string]any) {
		s := func(k string) string { s, _ := v[k].(string); return s }
		ff := FormField{Name: s("name"), Label: s("altname"), Kind: formKinds[kind], Value: v["value"]}
		if ff.Name == "" {
			ff.Name = s("id")
		}
		if kind == "listbox" {
			ff.Value = v["values"]
		}
		if o, ok := v["options"].([]any); ok {
			for _, x := range o {
				ff.Options = append(ff.Options, fmt.Sprint(x))
			}
		}
		out = append(out, ff)
	})
	slices.SortFunc(out, func(a, b FormField) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// fillPDF fills in a form by the names of its fields.
func fillPDF(ctx context.Context, data []byte, values map[string]any) ([]byte, error) {
	f, err := formOf(ctx, data)
	if err != nil {
		return nil, err
	}
	left := map[string]bool{}
	for k := range values {
		left[k] = true
	}
	f.each(func(kind string, v map[string]any) {
		for _, key := range []string{"name", "id", "altname"} {
			k, _ := v[key].(string)
			to, ok := values[k]
			if k == "" || !ok {
				continue
			}
			delete(left, k)
			switch kind {
			case "checkbox":
				on, isBool := to.(bool)
				if !isBool {
					s := strings.ToLower(fmt.Sprint(to))
					on = s != "" && s != "no" && s != "false" && s != "0" && s != "off"
				}
				v["value"] = on
			case "listbox":
				if l, ok := to.([]any); ok {
					v["values"] = l
				} else {
					v["values"] = []any{fmt.Sprint(to)}
				}
			default:
				v["value"] = fmt.Sprint(to)
			}
			return
		}
	})
	if len(left) > 0 {
		names := []string{}
		for k := range left {
			names = append(names, k)
		}
		slices.Sort(names)
		return nil, errors.New("the form has no field named " + strings.Join(names, ", ") + "; formFields(name) lists them")
	}
	j, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	return onPDF(ctx, func(ctx context.Context, w io.Writer, conf *model.Configuration) error {
		return api.FillForm(ctx, bytes.NewReader(data), bytes.NewReader(j), w, conf)
	})
}
