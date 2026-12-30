package layout

import (
	"strings"
	"testing"
)

func TestNamedAreas(t *testing.T) {
	style := map[string]any{"grid-template-areas": "\"图标 标题 标题\"\n'图标 . ...'"}
	p, err := New(nil, style, false, true)
	if err != nil {
		t.Fatal(err)
	}
	cells, err := p.Place([]Item{{ID: "auto"}, {ID: "a", Area: "图标"}, {ID: "b", Area: "标题"}, {ID: "overlay", Absolute: true, Area: "图标"}})
	if err != nil || cells[0].Column != 2 || cells[0].Row != 2 || cells[1].Rows != 2 || cells[2].Columns != 2 || cells[3].Column != 0 || style["grid-template-columns"] != "repeat(3,1fr)" || style["grid-template-rows"] != "repeat(2,auto)" {
		t.Fatal(cells, style, err)
	}
	for _, bad := range [][]Item{{{Area: "未知"}}, {{Area: "标题", Row: "1"}}, {{Area: "标题"}, {Area: "标题"}}} {
		if _, err := p.Place(bad); err == nil {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{"", "abc", "'a b' 'b'", "'a . a'", "'a a' 'a .'", "'a' 'a", "'auto'", "'1name'", strings.Repeat("'a'", 65)} {
		if _, err := New(nil, map[string]any{"grid-template-areas": bad}, false, false); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := New(nil, map[string]any{"grid-template-areas": "'a b'", "grid-template-columns": "1fr"}, false, false); err == nil {
		t.Fatal("missing tracks")
	}
}
