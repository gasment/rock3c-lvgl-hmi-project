package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestImageAnimationValidation(t *testing.T) {
	g := testGateway(t)
	for _, p := range []project{
		dynamicProject(t, "label", "text: ok\nstyle: {image-animation: pulse 1s infinite}"),
		dynamicProject(t, "button", "text: ok\nstyles: {text: {default: {image-animation: none}}}"),
		dynamicProject(t, "image", "src: none\nstyle: {image-animation: spin 1s infinite}"),
	} {
		if err := g.compileStyles(&p); err == nil || !strings.Contains(err.Error(), "image-animation") {
			t.Fatal(string(p.Layout), err)
		}
	}
}

// Exercise both envelopes and tint on an entity-only change, without a
// project reload, CSS edits or a full binding refresh.
func TestImageAnimationEntity(t *testing.T) {
	g := testGateway(t)
	p := dynamicProject(t, "image", `entity: vacuum.room
src: none
style:
  image-color: '[[[ return entity?.state === "error" ? "red" : "var(--ink)"; ]]]'
  animation: '[[[ return entity?.state === "cleaning" ? "breathe 2s linear infinite" : "none"; ]]]'
  image-animation: |
    [[[
      switch (entity?.state) {
        case "cleaning": return "pulse 2s ease-in-out infinite";
        case "error": return "blink 1s infinite";
        default: return "none";
      }
    ]]]`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
	for _, c := range []struct {
		state     string
		bg, image int32
		tint      uint32
	}{
		{"idle", 0, 0, 0x80123456},
		{"cleaning", 2000 | 1<<19, 2000 | 3<<16 | 2<<19, 0x80123456},
		{"error", 0, 1000 | 4<<16 | 3<<19, 0xffff0000},
		{"docked", 0, 0, 0x80123456},
	} {
		snap.States["vacuum.room"] = binding.Entity{Available: true, State: c.state}
		f := plan.frame(snap, []string{"vacuum.room"})
		if f == nil || len(f.Errors) > 0 {
			t.Fatal(c.state, f)
		}
		got := map[string]any{}
		for id, a := range plan.routes {
			got[a.Property] = plan.values[id]
		}
		if got["anim_bg"] != c.bg || got["anim_image"] != c.image || got["image_tint"] != int32(c.tint) {
			t.Fatal(c.state, got)
		}
	}
}

func TestImageAnimation(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("resource importer")
	}
	g, dir := resourceTestGateway(t)
	for color, svg := range map[string]string{"blue": stillKeySVG, "red": mixedSVG("red")} {
		if err := os.WriteFile(dir+"/"+color+".svg", []byte(svg), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := editor.Document{Version: 4, Resources: "resources: {blue: {path: blue.svg}, red: {path: red.svg}}", CSS: `:root { --loop: breathe 1s linear infinite; --btn: none; --pic: blue; }`}
	add := func(id, kind, cfg string) {
		d.Children = append(d.Children, editor.Element{ID: id, UID: id, Type: kind, YAML: "width: 64\nheight: 64\ny: 0\n" + cfg})
	}
	add("pic", "image", `x: 0
src: '[[[ return cssVar("--pic"); ]]]'
style: {image-animation: var(--loop)}`)
	add("btn", "button", `x: 64
image: {src: '[[[ return cssVar("--pic"); ]]]', width: 16, height: 16}
styles:
  container:
    default:
      padding: 0px
      background: white
      animation: '[[[ return cssVar("--btn"); ]]]'
  image:
    default: {image-animation: '[[[ return cssVar("--loop") === "none" ? "var(--btn)" : "var(--loop)"; ]]]'}`)
	add("keys", "buttonmatrix", `x: 128
rows: [[{id: a, checkable: true, image: {src: blue, width: 16, height: 16}, styles: {image: {default: {image-animation: var(--loop)}}}}]]
styles:
  container: {padding: 0px}
  items:
    container: {default: {padding: 0px, background: white}}
    image:
      default: {image-animation: blink 1s linear infinite}
      checked: {image-animation: none}`)
	add("list", "dynamic_buttonmatrix", `x: 192
entity: panel.wifi_scan
items_path: entity.attributes.networks
max_rows: 2
common_row:
  image: {src: blue, width: 16, height: 16}
styles:
  container: {padding: 0px}
  items:
    container: {default: {padding: 0px, background: white}}
    image:
      default:
        image-animation: '[[[ return item.signal > 60 ? "breathe 1s linear infinite" : "none"; ]]]'
      pressed:
        animation: '[[[ return index === 0 ? "pulse 1s linear infinite" : "none"; ]]]'`)
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw, Revision: 1}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	defs := previewDefinitions(p.EditorBindings, p.Styles)
	web, err := p.compileDisplay(binding.Document{Version: binding.Version, Bindings: defs}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var packet bytes.Buffer
	packet.Write(p.Scene.Blob)
	const loop = "breathe 1s linear infinite"
	const breathe = int32(1000 | 1<<19)
	snap := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
	for i, signals := range [][2]int{{80, 10}, {10, 80}, {10, 10}, {10, 10}} {
		switch i {
		case 1:
			snap.CSS["--loop"] = "none"
		case 2:
			snap.CSS["--btn"] = loop
		case 3:
			snap.CSS["--pic"] = "red"
		}
		snap.States["panel.wifi_scan"] = binding.Entity{Available: true, State: "ready", Attributes: object{
			"networks": []any{object{"signal": signals[0]}, object{"signal": signals[1]}},
		}}
		f := plan.frame(snap, []string{"css:--loop", "css:--btn", "css:--pic", "panel.wifi_scan"})
		if f == nil || len(f.Errors) > 0 {
			t.Fatal(i, f)
		}
		got := map[string]any{}
		for id, a := range plan.routes {
			got[previewAddress(a)] = plan.values[id]
		}
		preview := map[string]any{}
		for _, r := range web.Evaluate(snap, "*") {
			if r.Error != "" {
				t.Fatal(r)
			}
			a := defs[r.ID-1].Target
			preview[previewAddress(a)] = r.Value
		}
		for addr, want := range map[string]int32{
			"pic/anim_image":                   []int32{breathe, 0, 0, 0}[i],
			"btn/anim_image:image:default/btn": []int32{breathe, 0, breathe, breathe}[i],
			"keys/anim_image:image:default/a":  []int32{breathe, 0, 0, 0}[i],
			"list/anim_image:image:default/0":  []int32{breathe, 0, 0, 0}[i],
			"list/anim_image:image:default/1":  []int32{0, breathe, 0, 0}[i],
		} {
			if got[addr] != want || preview[addr] != want {
				t.Errorf("frame %d %s native=%v preview=%v want=%v", i, addr, got[addr], preview[addr], want)
			}
		}
		if preview["keys/anim_image:image:checked"] != int32(0) || preview["keys/anim_image:image:default"] != int32(1000|3<<19) {
			t.Errorf("state overrides: %v", preview)
		}
		if got["btn/anim_bg:container:default/btn"] != []int32{0, 0, breathe, breathe}[i] || got["list/anim_bg:image:pressed/0"] != int32(1000|2<<19) || got["list/anim_bg:image:pressed/1"] != int32(0) {
			t.Errorf("background routes: %v", got)
		}
		appendImageTestFrame(t, &packet, p, f)
	}
	exportImageTestScene(t, g, p, &packet, os.Getenv("HMI_ANIMATION_SCENE"))
	snap.CSS["--loop"] = "pulse 77ms infinite"
	f := plan.frame(snap, []string{"css:--loop"})
	if f == nil || len(f.Errors) != 3 {
		t.Fatal("expected CSS, JS and key-local errors", f)
	}
	for id := range f.Errors {
		if plan.routes[id].Property != "anim_image" || f.Values[id] != int32(0) {
			t.Fatal("failed animation should stop", f)
		}
	}
	snap.CSS["--loop"] = loop
	f = plan.frame(snap, []string{"css:--loop"})
	if f == nil || len(f.Errors) != 0 || len(f.Values) != 3 {
		t.Fatal("animation recovery", f)
	}
}
