package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"rock3c_lvgl_hmi/backend/editor"
)

func TestEditPreviewRevisionAndParity(t *testing.T) {
	g := testGateway(t)
	saved := bytes.Clone(g.project.Layout)
	request := func(data any, owner string, want int) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/styles/preview", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if owner != "" {
			r.Header.Set("X-Editor-Draft", "1")
			r.AddCookie(&http.Cookie{Name: adminCookie, Value: owner})
		}
		w := httptest.NewRecorder()
		g.previewStyles(w, r)
		if w.Code != want {
			t.Fatalf("status %d want %d: %.300s", w.Code, want, w.Body.String())
		}
		return w
	}
	doc := editor.Document{Version: 4, CSS: ":root{--accent:#245566}", Children: []editor.Element{
		{Type: "blank", UID: "u1", ID: "panel", YAML: "layoutMode: grid\nlayout: {columns: 2}\nwidth: 400\nheight: 100", Children: []editor.Element{
			{Type: "label", UID: "u2", ID: "caption", YAML: "text: one\nstyles: {text: {color: 'var(--accent)'}}"},
			{Type: "label", UID: "u3", ID: "meter", YAML: "entity: sensor.meter\ntext: '[[[ return entity.state; ]]]'\nshow_container: {entity: sensor.meter, equals: ok}"},
		}},
	}}
	w := request(object{"layout": doc}, "A", 200)
	id := w.Header().Get("X-Edit-Session")
	if id == "" || w.Header().Get("X-Edit-Base") != "1" {
		t.Fatal("missing session")
	}
	s := g.editors.active[id]
	compare := func() {
		t.Helper()
		fresh := request(object{"layout": doc}, "", 200)
		var ref editFrame
		if err := json.Unmarshal(fresh.Body.Bytes(), &ref); err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(ref)
		b, _ := json.Marshal(s.last)
		if !bytes.Equal(a, b) {
			t.Fatalf("full preview differs from draft at revision %d\n%s\n%s", s.version, a, b)
		}
	}
	compare()
	patch := func(base uint64, edit ...object) object { return object{"session": id, "base": base, "edits": edit} }
	yaml := func(src string) object { return object{"uid": "u2", "yaml": src} }
	request(patch(1, yaml("text: bad")), "B", 409)
	request(patch(0), "A", 409)
	request(patch(1, yaml("text: [")), "A", 400)
	request(patch(1, yaml("text: '[[[ return ; } ]]]'")), "A", 400)
	request(patch(1, object{"uid": "missing", "yaml": "text: x"}), "A", 400)
	if s.version != 1 {
		t.Fatal("invalid draft consumed base")
	}
	compare()
	doc.Children[0].Children[0].YAML = "text: two"
	g.remote = map[string]entity{"sensor.meter": {State: "ok"}}
	w = request(patch(1, yaml("text: two")), "A", 200)
	var diff struct {
		Delta    bool
		Resolved map[string]struct{ Value any }
		Visible  map[string]struct{ Value any }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &diff); err != nil || !diff.Delta || diff.Resolved["caption/text"].Value != "two" || diff.Resolved["meter/text"].Value != "ok" || diff.Visible["meter"].Value != true {
		t.Fatal(w.Body.String())
	}
	compare()
	request(patch(1, yaml("text: stale")), "A", 409)
	added := editor.Element{Type: "label", ID: "extra", UID: "u4", YAML: "text: three"}
	doc.Children[0].Children = append(doc.Children[0].Children, added)
	request(patch(2, object{"parent": "u1", "add": added}), "A", 200)
	compare()
	g.remote = nil
	request(patch(3), "A", 200)
	compare()
	if !bytes.Equal(saved, g.project.Layout) {
		t.Fatal("draft changed saved layout")
	}
	for range 4 {
		g.editors.get("", "A")
	}
	request(patch(4), "A", 409)
}
