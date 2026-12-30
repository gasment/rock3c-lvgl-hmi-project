package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

func TestImageTintCodec(t *testing.T) {
	for s, w := range map[string]uint32{"none": 0, "transparent": 1, "#0000": 1, "black": 0xff000000, "white": 0xffffffff, "rgba(36,122,222,0.5)": 0x80247ade} {
		v, e := csslv.Convert("image_tint", s)
		if e != nil || uint32(v.(int)) != w {
			t.Fatal(s, v, e)
		}
	}
	g := testGateway(t)
	for _, p := range []project{dynamicProject(t, "label", "text: ok\nstyle: {image-color: red}"), dynamicProject(t, "image", "src: none\nstyle: {image-color: bogus}")} {
		if g.compileStyles(&p) == nil {
			t.Fatal(string(p.Layout))
		}
	}
}

// The animated stripe overlaps an opaque body. Weighting layers instead
// of complete frames produces a wrong color even at the center of the icon.
func mixedSVG(color string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="white"/><g><rect x="0" width="16" height="16" fill="` + color + `"/><animateTransform attributeName="transform" type="translate" values="0 0;3 0;0 0" dur="1s" repeatCount="indefinite"/></g></svg>`
}

func TestImageTint(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("resource importer")
	}
	g, dir := resourceTestGateway(t)
	if err := os.WriteFile(dir+"/still.svg", []byte(stillKeySVG), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/red.svg", []byte(strings.Replace(stillKeySVG, "blue", "red", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	for id, color := range map[string]string{"hot": "red", "cold": "blue"} {
		if err := os.WriteFile(filepath.Join(dir, id+".svg"), []byte(mixedSVG(color)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeMovieMixAssets(t, dir)
	d := editor.Document{Version: 4, Resources: "resources: {pair: {path: pair.gif}, three: {path: three.webp}, tiles: {path: tiles.webp, type: sprite, frame_width: 2, frame_height: 2, frame_count: 4, fps: 10}, still: {path: still.svg}, red: {path: red.svg}, hot: {path: hot.svg}, cold: {path: cold.svg}}", CSS: ":root { --ink: #ff0000; --pic: still; --frame: still; --wall: linear-gradient(136deg,red,red); --fade: 1; }"}
	add := func(id, kind, cfg string) {
		d.Children = append(d.Children, editor.Element{ID: id, UID: id, Type: kind, YAML: "width: 64\nheight: 64\ny: 0\n" + cfg})
	}
	add("pic", "image", `x: 0
src: still
style: {image-color: var(--ink), transition: image-color 200ms linear}`)
	add("btn", "button", `x: 64
image: {src: still, width: 24, height: 24}
styles:
  container: {default: {padding: 0px, background: black}}
  image:
    default: {transition: 'image-color 200ms linear, background-image 200ms', image-color: '#00ff0080'}
    pressed: {image-color: none}`)
	add("keys", "buttonmatrix", `x: 128
rows: [[{id: a, checkable: true, image: {src: still, width: 24, height: 24}, styles: {image: {default: {image-color: '#ffff00'}}}}]]
styles:
  items:
    image:
      default: {image-color: red, transition: image-color 200ms linear}
      checked: {image-color: none}`)
	add("list", "dynamic_buttonmatrix", `x: 192
entity: panel.wifi_scan
items_path: entity.attributes.networks
max_rows: 2
common_row:
  image: {src: still, width: 16, height: 16}
styles:
  container: {padding: 0px}
  items:
    container:
      default: {padding: 0px, background: 'var(--wall)', transition: background 200ms linear}
    image:
      default:
        transition: image-color 200ms linear
        image-color: '[[[ return item.signal > 60 ? "#ff00ff" : "#00ffff"; ]]]'`)
	add("swap", "image", `x: 256
src: '[[[ return cssVar("--pic"); ]]]'
style: {transition: background-image 200ms linear}`)
	add("wall", "blank", `x: 320
style: {background: var(--wall), transition: background 200ms linear}`)
	add("fade", "blank", `x: 384
style: {background: white, opacity: var(--fade), transition: opacity 200ms linear}`)
	const image = "{src: '[[[ return cssVar(\"--frame\"); ]]]', width: 24, height: 24}"
	const rule = "image: {default: {transition: background-image 200ms linear}}"
	add("motion", "image", "x: 448\nsrc: '[[[ return cssVar(\"--frame\"); ]]]'\nstyle: {transition: background-image 200ms linear}")
	add("motion_btn", "button", "x: 512\nimage: "+image+"\nstyles: {"+rule+"}")
	add("motion_keys", "buttonmatrix", "x: 576\nrows: [[{id: b, image: "+image+"}]]\nstyles: {items: {"+rule+"}}")
	add("motion_list", "dynamic_buttonmatrix", "x: 640\nentity: panel.wifi_scan\nitems_path: entity.attributes.networks\nmax_rows: 2\ncommon_row:\n  image: "+image+"\nstyles: {container: {padding: 0px}, items: {container: {default: {padding: 0px}}, "+rule+"}}")
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw, Revision: 1}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
	var packet bytes.Buffer
	packet.Write(p.Scene.Blob)
	for i, ink := range []string{"#ff0000", "transparent", "none", "#247ade80"} {
		snap.CSS["--frame"] = []string{"still", "hot", "cold", "red"}[i]
		snap.CSS["--ink"] = ink
		snap.CSS["--pic"] = []string{"still", "red"}[i%2]
		snap.CSS["--wall"] = []string{"linear-gradient(136deg,red,red)", "linear-gradient(200deg,blue,blue)"}[i%2]
		snap.CSS["--fade"] = []string{"1", "0"}[i%2]
		first, second := 80, 51
		if i%2 != 0 {
			first, second = second, first
		}
		snap.States["panel.wifi_scan"] = binding.Entity{Available: true, State: "ready", Attributes: map[string]any{
			"networks": []any{map[string]any{"signal": first}, map[string]any{"signal": second}},
		}}
		f := plan.frame(snap, []string{"css:--frame", "css:--ink", "css:--pic", "css:--wall", "css:--fade", "panel.wifi_scan"})
		if f == nil || len(f.Errors) > 0 {
			t.Fatal(i, f)
		}
		got := map[uint32]bool{}
		for id, a := range plan.routes {
			if a.Property == "image_tint" {
				if v, ok := plan.values[id].(int32); ok {
					got[uint32(v)] = true
				}
			}
		}
		for _, v := range []uint32{[]uint32{0xffff0000, 1, 0, 0x80247ade}[i], 0xffff00ff, 0xff00ffff} {
			if !got[v] {
				t.Fatalf("%d missing %x in %v", i, v, got)
			}
		}
		appendImageTestFrame(t, &packet, p, f)
	}
	exportImageTestScene(t, g, p, &packet, os.Getenv("HMI_TINT_DIR"))
}

func appendImageTestFrame(t *testing.T, packet *bytes.Buffer, p project, f *wireFrame) {
	t.Helper()
	var body bytes.Buffer
	count := uint32(0)
	for slot, id := range p.Scene.IDs {
		v, ok := f.Values[id]
		if !ok {
			continue
		}
		count++
		write := func(n ...uint32) {
			if err := binary.Write(&body, binary.LittleEndian, n); err != nil {
				t.Fatal(err)
			}
		}
		switch x := v.(type) {
		case nil:
			write(uint32(slot), ^uint32(0))
		case string:
			write(uint32(slot), uint32(len(x)+1))
			body.WriteString(x)
		case int32:
			write(uint32(slot), 0, uint32(x))
		case uint32:
			write(uint32(slot), 0, x)
		case bool:
			var n uint32
			if x {
				n = 1
			}
			write(uint32(slot), 0, n)
		default:
			t.Fatalf("%v %T", v, v)
		}
	}
	if err := binary.Write(packet, binary.LittleEndian, count); err != nil {
		t.Fatal(err)
	}
	packet.Write(body.Bytes())
}

func exportImageTestScene(t *testing.T, g *gateway, p project, packet *bytes.Buffer, out string) {
	t.Helper()
	if out != "" {
		if err := os.MkdirAll(out, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "scene.bin"), packet.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		for _, a := range p.Scene.Resources {
			data, err := os.ReadFile(filepath.Join(g.resourceDir(), a.Hash))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(out, a.Hash), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
