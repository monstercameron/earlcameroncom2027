//go:build !js || !wasm

package chat

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"
)

// dress is how one sheet of an Excel file is to look.
type dress struct {
	Styles  map[string]cellStyle `json:"styles"`  // by range, such as A1:D1
	Widths  map[string]float64   `json:"widths"`  // by column, such as A or B:D
	Freeze  string               `json:"freeze"`  // the first cell that scrolls, such as A2
	Filter  string               `json:"filter"`  // a range with a header row
	Merge   []string             `json:"merge"`   // ranges
	Choices map[string][]string  `json:"choices"` // what cells of a range can hold
	Scale   map[string][]string  `json:"scale"`   // two or three colours, from low to high
	Bars    map[string]string    `json:"bars"`    // a colour for bars in the cells
	Charts  []sheetChart         `json:"charts"`
	when    []SheetWhen
}

type cellStyle struct {
	Bold, Italic, Wrap, Border bool
	Color, Fill, Align, Format string
	Size                       float64
}

type sheetChart struct {
	Type, At, Title, Labels string
	Series                  map[string]string // names and ranges
	Width, Height           uint
}

var chartTypes = map[string]excelize.ChartType{"": excelize.Col, "col": excelize.Col, "column": excelize.Col, "bar": excelize.Bar, "line": excelize.Line, "pie": excelize.Pie, "donut": excelize.Doughnut, "area": excelize.Area,
	"scatter": excelize.Scatter, "radar": excelize.Radar, "stacked": excelize.ColStacked}

func hexOf(s string) string {
	c := hue(cmp.Or(s, "black"))
	return fmt.Sprintf("%02X%02X%02X", c.R, c.G, c.B)
}

// listSheet is hidden, and holds the lists that are too long for a rule.
const listSheet = "zz lists"

func keepList(f *excelize.File, l []string) (string, error) {
	if i, _ := f.GetSheetIndex(listSheet); i < 0 {
		if _, err := f.NewSheet(listSheet); err != nil {
			return "", err
		}
		if err := f.SetSheetVisible(listSheet, false); err != nil {
			return "", err
		}
	}
	cols, err := f.GetCols(listSheet)
	if err != nil {
		return "", err
	}
	name := colName(len(cols))
	for i, v := range l {
		if err := f.SetCellStr(listSheet, fmt.Sprintf("%s%d", name, i+1), v); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("'%s'!$%s$1:$%s$%d", listSheet, name, name, len(l)), nil
}

var cellIn = regexp.MustCompile(`\$?([A-Z]{1,3})\$?(\d+)`)

// pinned is a range that stays the same in every cell of a rule.
func pinned(ref string) string {
	tab, at, ok := strings.Cut(ref, "!")
	if !ok {
		tab, at = "", ref
	} else {
		tab += "!"
	}
	return tab + cellIn.ReplaceAllString(strings.ToUpper(at), "$$$1$$$2")
}

// styleXLSX changes how a workbook looks, and leaves what is in it alone.
func styleXLSX(data []byte, sheets map[string]dress) ([]byte, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 300 << 20})
	if err != nil {
		return nil, ErrFileKind
	}
	defer f.Close()
	ends := func(r string) (string, string) {
		a, b, ok := strings.Cut(r, ":")
		if !ok {
			b = a
		}
		return a, b
	}
	for name, d := range sheets {
		if i, _ := f.GetSheetIndex(name); i < 0 {
			return nil, errors.New("there is no sheet named " + name + "; there are " + strings.Join(f.GetSheetList(), ", "))
		}
		abs := func(r string) string { // a range as formulas write it
			if strings.Contains(r, "!") {
				return r
			}
			a, b := ends(r)
			fix := func(s string) string {
				c, n, err := excelize.SplitCellName(s)
				if err != nil {
					return s
				}
				return fmt.Sprintf("$%s$%d", c, n)
			}
			return "'" + strings.ReplaceAll(name, "'", "''") + "'!" + fix(a) + ":" + fix(b)
		}
		for r, s := range d.Styles {
			st := &excelize.Style{Font: &excelize.Font{Bold: s.Bold, Italic: s.Italic, Size: s.Size}, Alignment: &excelize.Alignment{Horizontal: s.Align, WrapText: s.Wrap, Vertical: "top"}}
			if s.Color != "" {
				st.Font.Color = hexOf(s.Color)
			}
			if s.Fill != "" {
				st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{hexOf(s.Fill)}}
			}
			if s.Format != "" {
				st.CustomNumFmt = &s.Format
			}
			if s.Border {
				for _, side := range []string{"left", "right", "top", "bottom"} {
					st.Border = append(st.Border, excelize.Border{Type: side, Color: "BFBFBF", Style: 1})
				}
			}
			id, err := f.NewStyle(st)
			if err != nil {
				return nil, err
			}
			a, b := ends(r)
			had := map[string][]string{} // cells whose numbers have a format already, by it
			if in, ok := areaOf(r); ok && s.Format == "" && (in.r1-in.r0+1)*(in.c1-in.c0+1) < 50_000 {
				for row := in.r0; row <= in.r1; row++ {
					for col := in.c0; col <= in.c1; col++ {
						at := area{row, col, row, col}.String()
						if o, err := f.GetCellStyle(name, at); err == nil && o > 0 {
							if v, err := f.GetStyle(o); err == nil && v.CustomNumFmt != nil {
								had[*v.CustomNumFmt] = append(had[*v.CustomNumFmt], at)
							}
						}
					}
				}
			}
			if err := f.SetCellStyle(name, a, b, id); err != nil {
				return nil, fmt.Errorf("styles %s: %w", r, err)
			}
			for format, cells := range had {
				st.CustomNumFmt = &format
				if id, err = f.NewStyle(st); err != nil {
					return nil, err
				}
				for _, at := range cells {
					if err := f.SetCellStyle(name, at, at, id); err != nil {
						return nil, err
					}
				}
			}
		}
		for c, w := range d.Widths {
			a, b := ends(c)
			if err := f.SetColWidth(name, a, b, min(max(w, 1), 200)); err != nil {
				return nil, fmt.Errorf("widths %s: %w", c, err)
			}
		}
		for _, r := range d.Merge {
			a, b := ends(r)
			if err := f.MergeCell(name, a, b); err != nil {
				return nil, fmt.Errorf("merge %s: %w", r, err)
			}
		}
		if d.Freeze != "" {
			col, row, err := excelize.CellNameToCoordinates(d.Freeze)
			if err != nil {
				return nil, fmt.Errorf("freeze: %w", err)
			}
			pane := "bottomRight"
			if col == 1 {
				pane = "bottomLeft"
			} else if row == 1 {
				pane = "topRight"
			}
			if err := f.SetPanes(name, &excelize.Panes{Freeze: true, XSplit: col - 1, YSplit: row - 1, TopLeftCell: d.Freeze, ActivePane: pane}); err != nil {
				return nil, err
			}
		}
		if d.Filter != "" {
			if err := f.AutoFilter(name, d.Filter, nil); err != nil {
				return nil, fmt.Errorf("filter: %w", err)
			}
		}
		for r, l := range d.Choices {
			v := excelize.NewDataValidation(true)
			v.SetSqref(r)
			if len(l) == 1 && strings.HasPrefix(l[0], "=") {
				v.SetSqrefDropList(pinned(l[0][1:]))
			} else if err := v.SetDropList(l); err != nil { // more than a rule can hold
				from, err := keepList(f, l)
				if err != nil {
					return nil, fmt.Errorf("choices %s: %w", r, err)
				}
				v = excelize.NewDataValidation(true)
				v.SetSqref(r)
				v.SetSqrefDropList(from)
			}
			if err := f.AddDataValidation(name, v); err != nil {
				return nil, err
			}
		}
		for r, l := range d.Scale {
			if len(l) < 2 {
				return nil, errors.New("scale needs two or three colours")
			}
			o := excelize.ConditionalFormatOptions{Type: "2_color_scale", Criteria: "=", MinType: "min", MaxType: "max", MinColor: "#" + hexOf(l[0]), MaxColor: "#" + hexOf(l[len(l)-1])}
			if len(l) > 2 {
				o.Type, o.MidType, o.MidValue, o.MidColor = "3_color_scale", "percentile", "50", "#"+hexOf(l[1])
			}
			if err := f.SetConditionalFormat(name, r, []excelize.ConditionalFormatOptions{o}); err != nil {
				return nil, fmt.Errorf("scale %s: %w", r, err)
			}
		}
		if err := applyWhen(f, name, d.when); err != nil {
			return nil, err
		}
		for r, c := range d.Bars {
			if err := f.SetConditionalFormat(name, r, []excelize.ConditionalFormatOptions{{Type: "data_bar", Criteria: "=", MinType: "min", MaxType: "max", BarColor: "#" + hexOf(c)}}); err != nil {
				return nil, fmt.Errorf("bars %s: %w", r, err)
			}
		}
		for _, c := range d.Charts {
			kind, ok := chartTypes[strings.ToLower(c.Type)]
			if !ok {
				return nil, errors.New("a chart in Excel is col, bar, line, pie, donut, area, scatter, radar or stacked")
			}
			if len(c.Series) == 0 {
				return nil, errors.New(`a chart needs series, such as {"Sales": "B2:B9"}`)
			}
			ch := &excelize.Chart{Type: kind, Dimension: excelize.ChartDimension{Width: cmp.Or(c.Width, 560), Height: cmp.Or(c.Height, 320)}, Legend: excelize.ChartLegend{Position: "bottom"}}
			if c.Title != "" {
				ch.Title = excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: c.Title}}}
			}
			names := []string{}
			for n := range c.Series {
				names = append(names, n)
			}
			slices.SortFunc(names, func(a, b string) int { return strings.Compare(c.Series[a], c.Series[b]) })
			for _, n := range names {
				s := excelize.ChartSeries{Name: `"` + strings.ReplaceAll(n, `"`, `""`) + `"`, Values: abs(c.Series[n])}
				// Excel would rather have the heading above the numbers.
				first, _ := ends(c.Series[n])
				if col, row, err := excelize.CellNameToCoordinates(first); err == nil && row > 1 {
					up, _ := excelize.CoordinatesToCellName(col, row-1)
					if v, _ := f.GetCellValue(name, up); v == n {
						s.Name = strings.Split(abs(up), ":")[0]
					}
				}
				if c.Labels != "" {
					s.Categories = abs(c.Labels)
				}
				ch.Series = append(ch.Series, s)
			}
			if err := f.AddChart(name, cmp.Or(c.At, "H2"), ch); err != nil {
				return nil, fmt.Errorf("the chart %s: %w", c.Title, err)
			}
		}
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
