package blog

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestChartSVG(t *testing.T) {
	for _, src := range []string{
		"type: bar\ntitle: A < B\n\nLabel, One, Two\nJan, 3, 4\nFeb, -2, \n",
		"type: bar\nstacked: yes\n\nLabel, One, Two\nJan, 3, 4\nFeb, 2, 9\n",
		"type: bar\nhorizontal: yes\nvalues: yes\n\nLabel, One\nJan, 3\n",
		"type: line\nunit: %\n\nLabel, One\nJan, 30\nFeb, \nMar, 40\n",
		"type: area\nstacked: yes\n\nLabel, One, Two\nJan, 30, 2\nFeb, 1, 3\n",
		"type: pie\n\nLabel, One\nJan, 30\nFeb, 3\n",
		"type: donut\n\nLabel, One\nJan, 30\n",
		"type: radar\n\nLabel, One\nA, 30\nB, 3\nC, 9\n",
		"type: line\n\nLabel, One\nJan, 5\n",
	} {
		c := ParseChart(src)
		if c.Error != "" {
			t.Fatal(src, c.Error)
		}
		s := c.SVG()
		if strings.Contains(s, "NaN") || strings.Contains(s, "Inf") {
			t.Errorf("%s: %s", src, s)
		}
		d := xml.NewDecoder(strings.NewReader(s))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(src, err)
			}
		}
	}
	if r := ParseChart("type: bar\n\nLabel, One\nJan, 3\nFeb, \n").Rows(); len(r) != 3 || r[1][1] != "3" || r[2][1] != "" {
		t.Error(r)
	}
}
