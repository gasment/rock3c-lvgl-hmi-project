package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestTextFlow(t *testing.T) {
	g := testGateway(t)
	for _, y := range []string{"styles: {text: {text-overflow: dots}}", "styles: {text: {white-space: squash}}", "styles: {text: {overflow-wrap: always}}"} {
		p := dynamicProject(t, "label", y)
		if err := g.compileStyles(&p); err == nil {
			t.Fatal(y)
		}
	}
	doc := editor.Document{Version: 4, CSS: ":root{--treatment:ellipsis;}"}
	add := func(kind, id, y string) {
		doc.Children = append(doc.Children, editor.Element{ID: id, UID: id, Type: kind, YAML: y})
	}
	add("label", "caption", `width: 96
height: 80
long_mode: scroll_circular
text: abcdefghijklmnopqrstuvwxyz0123456789
styles:
  text:
    white-space: nowrap
    text-overflow: var(--treatment)`)
	add("button", "btn", `x: 150
width: 110
height: 65
entity: panel.ha_api_connected
text: abcdefghijklmnopqrstuvwxyz
text2: 80%
styles:
  layout: {display: flex, gap: 4px}
  text:
    default:
      white-space: nowrap
      text-overflow: '[[[ return entity?.state ? "scroll" : "ellipsis"; ]]]'
  text2:
    default: {white-space: normal, overflow-wrap: anywhere}`)
	add("buttonmatrix", "mat", `x: 310
width: 160
height: 60
rows:
  - - id: key
      text: abcdefghijklmnopqrstuvwxyz
      text2: Short
      layout_item: {text: name, text2: value}
styles:
  items:
    layout:
      display: grid
      grid-template-columns: 1fr 60px
      grid-template-rows: 1fr
      grid-template-areas: '"name value"'
    text:
      default: {text-overflow: scroll-circular}
    text2:
      default: {text-overflow: ellipsis}`)
	raw, _ := json.Marshal(doc)
	p := project{Layout: raw, Revision: 1}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	for i, v := range []string{"ellipsis", "clip", "scroll-circular"} {
		snap.CSS["--treatment"] = v
		snap.States[haConnectedEntity] = binding.Entity{State: i == 1, Available: true}
		f := plan.frame(snap, []string{"*"})
		if f == nil || len(f.Errors) > 0 {
			t.Fatal(f)
		}
		for idx, id := range p.Scene.IDs {
			n, ok := plan.values[id].(int32)
			if !ok {
				t.Fatal(plan.routes[id], plan.values[id])
			}
			binary.Write(&out, binary.LittleEndian, []uint32{uint32(idx), 0, uint32(n)})
		}
	}
	if path := os.Getenv("TEXT_FLOW_SCENE"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
