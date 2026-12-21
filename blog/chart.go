package blog

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Chart is a ```chart fence: a few settings, a blank line, then the data
// as a table with a header row, comma- or tab-separated or as a Markdown
// table (so it can be pasted from a spreadsheet):
//
//	```chart
//	type: bar
//	title: Cold build time
//	y: Seconds
//	unit: s
//
//	Project, Go, Rust
//	CLI, 1.2, 3.4
//	Server, 2.0, 5.1
//	```
//
// The first column holds the category labels and every other column is a
// series. Pie and donut charts use the first series only.
type Chart struct {
	Type       string // bar, line, area, pie, donut or radar
	Title      string
	Caption    string
	XTitle     string
	YTitle     string
	Unit       string // after each value, such as "s" or "%"
	Labels     []string
	Series     []ChartSeries
	Stacked    bool
	Horizontal bool
	Values     bool   // print values on bars, percentages on pies
	Curve      string // "", "smooth" or "step"
	Min, Max   float64
	HasDomain  bool
	Error      string // why the chart can't be drawn; the source is shown instead
	Source     string
}

// ChartSeries is one column of a chart's table. A missing value is NaN.
type ChartSeries struct {
	Name   string
	Values []float64
}

// ChartTypes are the kinds a chart fence can draw.
var ChartTypes = []string{"bar", "line", "area", "pie", "donut", "radar"}

// ChartSettings are the settings a chart fence understands, for the error
// message.
const ChartSettings = "type, title, caption, x, y, unit, stacked, horizontal, values, curve, min, max"

const (
	maxChartRows   = 200
	maxChartSeries = 8 // the chart palette has eight colours
)

// ParseChart reads a chart fence. A chart it can't draw comes back with
// Error set and the source kept.
func ParseChart(src string) Chart {
	c := Chart{Type: "bar", Source: strings.TrimRight(src, "\n")}
	if err := c.parse(src); err != nil {
		c.Error = err.Error()
	}
	return c
}

func (c *Chart) parse(src string) error {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	i := 0
	// Settings: "key: value" lines until a blank line or the table.
	for ; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			i++
			break
		}
		key, val, ok := strings.Cut(l, ":")
		key = strings.ToLower(strings.TrimSpace(key))
		if !ok || strings.ContainsAny(key, ",\t|") {
			break // the table starts without a blank line
		}
		if err := c.set(key, strings.TrimSpace(val)); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
	}
	var rows [][]string
	var rowLine []int
	for ; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if l == "" || isTableRule(l) {
			continue
		}
		rows = append(rows, splitRow(l))
		rowLine = append(rowLine, i+1)
	}
	if len(rows) < 2 {
		return fmt.Errorf("add a table under the settings: a header row, then one row for each label")
	}
	head := rows[0]
	if len(head) < 2 {
		return fmt.Errorf("line %d: the header needs a label column and at least one series", rowLine[0])
	}
	if len(head)-1 > maxChartSeries {
		return fmt.Errorf("line %d: a chart can show at most %d series", rowLine[0], maxChartSeries)
	}
	if len(rows)-1 > maxChartRows {
		return fmt.Errorf("a chart can show at most %d rows", maxChartRows)
	}
	for _, name := range head[1:] {
		c.Series = append(c.Series, ChartSeries{Name: name})
	}
	for r, row := range rows[1:] {
		if len(row) > len(head) {
			return fmt.Errorf("line %d: %d values, but the header has %d series", rowLine[r+1], len(row)-1, len(head)-1)
		}
		c.Labels = append(c.Labels, row[0])
		for s := range c.Series {
			v := math.NaN()
			if s+1 < len(row) && row[s+1] != "" {
				n, err := number(row[s+1])
				if err != nil {
					return fmt.Errorf("line %d: “%s” isn't a number", rowLine[r+1], row[s+1])
				}
				v = n
			}
			c.Series[s].Values = append(c.Series[s].Values, v)
		}
	}
	if c.Type == "pie" || c.Type == "donut" {
		c.Series = c.Series[:1]
		for r, v := range c.Series[0].Values {
			if v < 0 {
				return fmt.Errorf("line %d: a pie can't show a negative value", rowLine[r+1])
			}
		}
	}
	if c.Type == "radar" && len(c.Labels) < 3 {
		return fmt.Errorf("a radar chart needs at least three rows")
	}
	return nil
}

func (c *Chart) set(key, val string) error {
	switch key {
	case "type":
		val = strings.ToLower(val)
		for _, t := range ChartTypes {
			if val == t {
				c.Type = val
				return nil
			}
		}
		return fmt.Errorf("“%s” isn't a chart type: use %s", val, strings.Join(ChartTypes, ", "))
	case "title":
		c.Title = val
	case "caption":
		c.Caption = val
	case "x":
		c.XTitle = val
	case "y":
		c.YTitle = val
	case "unit":
		c.Unit = val
	case "curve":
		val = strings.ToLower(val)
		if val != "smooth" && val != "step" && val != "straight" {
			return fmt.Errorf("curve is smooth, step or straight")
		}
		if val != "straight" {
			c.Curve = val
		}
	case "min", "max":
		n, err := number(val)
		if err != nil {
			return fmt.Errorf("%s needs a number", key)
		}
		if key == "min" {
			c.Min = n
		} else {
			c.Max = n
		}
		c.HasDomain = true
	case "stacked", "horizontal", "values":
		b, err := yesNo(val)
		if err != nil {
			return fmt.Errorf("%s is yes or no", key)
		}
		switch key {
		case "stacked":
			c.Stacked = b
		case "horizontal":
			c.Horizontal = b
		default:
			c.Values = b
		}
	default:
		return fmt.Errorf("“%s” isn't a chart setting: use %s", key, ChartSettings)
	}
	return nil
}

func yesNo(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "yes", "true", "on", "1", "":
		return true, nil
	case "no", "false", "off", "0":
		return false, nil
	}
	return false, fmt.Errorf("not yes or no")
}

// number reads 1200, 1_200, 12.5%, $40 or −3.
func number(s string) (float64, error) {
	s = strings.NewReplacer("_", "", "%", "", "$", "", "€", "", "£", "", "−", "-", " ", "").Replace(strings.TrimSpace(s))
	return strconv.ParseFloat(s, 64)
}

func isTableRule(l string) bool {
	return strings.Trim(l, "|-: \t") == "" && strings.Contains(l, "-")
}

func splitRow(l string) []string {
	var cells []string
	switch {
	case strings.HasPrefix(l, "|"):
		cells = strings.Split(strings.Trim(l, "|"), "|")
	case strings.Contains(l, "\t"):
		cells = strings.Split(l, "\t")
	default:
		cells = strings.Split(l, ",")
	}
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}
