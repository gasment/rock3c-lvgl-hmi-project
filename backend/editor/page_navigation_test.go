package editor

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMatrixPageGroup(t *testing.T) {
	const nav = "page_group: slides\none_checked: true\nchecked_button: var(--page)\nrows: [[{id: a, text: A}, {id: b, text: B}], [{id: c, text: C}, {id: d, text: D}]]"
	const show = "visibilityGroup: slides\nvisibilityMode: exclusive\nenterEffect: left\nexitEffect: left\nshow_container: {variable: --page, equals: "
	var doc = Document{Version: 4, CSS: ":root{--page:a;}"}
	for _, k := range []string{"c", "d", "b", "a"} {
		doc.Children = append(doc.Children, Element{ID: k, UID: k, Type: "label", YAML: "text: " + k + "\n" + show + k + "}"})
	}
	doc.Children = append(doc.Children, Element{ID: "nav", UID: "nav", Type: "buttonmatrix", YAML: nav})
	d := new(Draft)
	check := func(mode int32, ranks ...int32) {
		t.Helper()
		raw, _ := json.Marshal(doc)
		a, err := LowerRuntime(raw)
		if err != nil {
			t.Fatal(err)
		}
		b, err := d.Lower(doc)
		if err != nil {
			t.Fatal(err)
		}
		for _, out := range []Result{a, b} {
			for i, r := range ranks {
				o := out.Nodes[i].Options
				if o[23] != mode || o[26] != r {
					t.Fatalf("%d: got %v, want mode %d, rank %d", i, o, mode, r)
				}
			}
		}
	}
	check(3, 3, 4, 2, 1)
	check(3, 3, 4, 2, 1)
	doc.Children[4].YAML = strings.NewReplacer("id: a", "id: d", "id: d", "id: a").Replace(nav)
	check(3, 3, 1, 2, 4)
	doc.Children[4].YAML = strings.TrimPrefix(nav, "page_group: slides\n")
	check(1, 0, 0, 0, 0)
	for _, bad := range []string{strings.Replace(nav, "slides", "missing", 1), strings.Replace(nav, "--page", "--other", 1), strings.Replace(nav, "true", "false", 1), strings.Replace(nav, "var(--page)", "a", 1), strings.Replace(nav, "id: a", "id: z", 1)} {
		doc.Children[4].YAML = bad
		if _, err := d.Lower(doc); err == nil {
			t.Fatal(bad)
		}
	}
	doc.Children[4].YAML = nav
	check(3, 3, 4, 2, 1)
	doc.Children = append(doc.Children, Element{ID: "extra", UID: "extra", Type: "buttonmatrix", YAML: nav})
	if _, err := d.Lower(doc); err == nil {
		t.Fatal("duplicate owner")
	}
	doc.Children[5] = Element{ID: "other", UID: "other", Type: "blank", YAML: "page_group: slides"}
	if _, err := d.Lower(doc); err == nil {
		t.Fatal("non-matrix owner")
	}
}
