package scene

import (
	"encoding/json"
	"os"
	"regexp"
	"rock3c_lvgl_hmi/backend/binding"
	"testing"
)

func TestNativeProperties(t *testing.T) {
	c, e := os.ReadFile("../../linux/lvgl-hmi/style_native.c")
	if e != nil {
		t.Fatal(e)
	}
	matches := regexp.MustCompile(`\{"(\w+)", LV_STYLE_\w+, \w+, (\w+)\}`).FindAllStringSubmatch(string(c), -1)
	if len(matches) < 70 {
		t.Fatal("incomplete property table")
	}
	for _, m := range matches {
		if !nativeProperty(m[1]) || nativeProperty(m[1]+"_pct") != (m[2] == "true") {
			t.Fatal(m)
		}
	}
}
func TestRejectScene(t *testing.T) {
	for _, markup := range []string{
		"<script>ignored()</script>", `<span id="t" onclick="fn()">x</span>`, `<span id="t"></span><span id="t"></span>`,
		`<div id="a" data-widget="view" data-view="1"></div>`, `<div id="a" data-widget="ring"></div>`,
		`<div id="a" data-widget="view" data-view="1"></div><div id="b" data-widget="view" data-view="2"></div>`,
		`<div id="a" data-widget="keyboard" data-input="missing"></div>`, `<div id="a" data-widget="unknown"></div>`,
	} {
		b, _ := json.Marshal(map[string]any{"scene_page": "home", "html": markup, "pages": map[string]any{"home": map[string]any{}}})
		src, e := Expand(b)
		if e == nil {
			_, e = Compile(src, binding.Document{})
		}
		if e == nil {
			t.Errorf("should reject %s", markup)
		}
	}
}
