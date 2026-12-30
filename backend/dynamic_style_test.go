package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func dynamicProject(t *testing.T, kind, y string) project {
	t.Helper()
	raw, err := json.Marshal(editor.Document{Version: 4, CSS: ":root{--ink:#12345680;--space:3px 4px;--align:center;--outline:1px solid #abc;--shadow:0 2px 4px #1238}", Children: []editor.Element{{ID: "target", UID: "a", Type: kind, YAML: y}}})
	if err != nil {
		t.Fatal(err)
	}
	return project{Layout: raw}
}

func TestDynamicStyle(t *testing.T) {
	g := testGateway(t)
	const y = `entity: panel.ha_api_connected
text: Status
width: '[[[ return entity?.state ? "50%" : 90; ]]]'
styles:
  text:
    color: |-
      [[[
        if(entity?.state===true){return "#67CC96";}
        if(entity?.state===false){return "#F21212";}
        return "var(--ink)";
      ]]]
  container:
    padding: var(--space)
`
	for _, bad := range []string{y + "\nstyle: {opacity: '[[[ return ); ]]]'}", "styles: {text: {color: 'red;opacity:0'}}"} {
		p := dynamicProject(t, "label", bad)
		if err := g.compileStyles(&p); err == nil {
			t.Fatal(bad)
		}
	}
	p := dynamicProject(t, "label", y)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	ids := map[string]uint32{}
	for id, a := range plan.routes {
		ids[a.Property] = id
	}
	if len(ids) != 7 {
		t.Fatal(ids)
	}
	for i, want := range []uint32{0x123456, 0x67cc96, 0xf21212} {
		if i > 0 {
			snap.States[haConnectedEntity] = binding.Entity{State: i == 1}
		}
		f := plan.frame(snap, []string{haConnectedEntity})
		if f == nil || len(f.Errors) > 0 || f.Values[ids["text_color"]] != want {
			t.Fatal(i, f)
		}
		if i == 0 && (f.Values[ids["text_opa"]] != int32(128) || f.Values[ids["pad_left"]] != int32(4)) {
			t.Fatal(f)
		}
		for idx, id := range p.Scene.IDs {
			var n uint32
			switch v := plan.values[id].(type) {
			case int32:
				n = uint32(v)
			case uint32:
				n = v
			default:
				t.Fatal(id, v)
			}
			binary.Write(&out, binary.LittleEndian, []uint32{uint32(idx), 0, n})
		}
	}
	if path := os.Getenv("DYNAMIC_STYLE_SCENE"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	snap.CSS["--ink"] = "#fff"
	if f := plan.frame(snap, []string{"css:--ink"}); f != nil {
		t.Fatal("inactive branch", f)
	}
	snap.CSS["--space"] = "6px 8px 9px 10px"
	if f := plan.frame(snap, []string{"css:--space"}); f == nil || len(f.Values) != 4 || f.Values[ids["pad_left"]] != int32(10) {
		t.Fatal(f)
	}
	delete(snap.States, haConnectedEntity)
	if f := plan.frame(snap, []string{haConnectedEntity}); f == nil || f.Values[ids["text_color"]] != uint32(0xffffff) {
		t.Fatal(f)
	}
}

func TestSizeTransitionBindings(t *testing.T) {
	g := testGateway(t)
	p := dynamicProject(t, "blank", `entity: panel.ha_api_connected
width: '[[[ return entity?.state ? "50%" : 90; ]]]'
height: var(--space)
style:
  transition: width 300ms ease-out, height 150ms linear 30ms`)
	p.Layout = bytes.ReplaceAll(p.Layout, []byte("--space:3px 4px"), []byte("--space:40px"))
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"tr_width", "tr_height", "width_len"} {
		if !bytes.Contains(p.Scene.Blob, []byte(key)) {
			t.Fatal("missing size route", key)
		}
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	s := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
	for i, expected := range []int32{90, 1<<24 + 50, 90} {
		s.States[haConnectedEntity] = binding.Entity{State: i == 1, Available: true}
		s.CSS["--space"] = strconv.Itoa(40+i*20) + "px"
		f := plan.frame(s, []string{haConnectedEntity, "css:--space"})
		if f == nil || len(f.Errors) != 0 {
			t.Fatal(i, f)
		}
		want := map[string]int32{"width": expected, "height": int32(40 + i*20)}
		for id, a := range plan.routes {
			if plan.values[id] != want[a.Property] {
				t.Fatal(i, a.Property, plan.values[id])
			}
			delete(want, a.Property)
		}
		if len(want) != 0 {
			t.Fatal(want)
		}
	}
	bad := dynamicProject(t, "button", "text: hi\nstyles: {container: {default: {transition: width 200ms}}}")
	if err := g.compileStyles(&bad); err == nil || !strings.Contains(err.Error(), "控件本体") {
		t.Fatal(err)
	}
}

func TestPositionTransitionBindings(t *testing.T) {
	g := testGateway(t)
	for variant, transform := range []string{
		`'[[[ return entity?.state ? "translateY(-25%)" : "translateX(30px)"; ]]]'`,
		"var(--align)",
	} {
		p := dynamicProject(t, "blank", "entity: panel.ha_api_connected\nwidth: 420\nheight: 255\nx: 26\ny: 150\nstyle:\n  left: var(--space)\n  top: '[[[ return entity?.state ? 100 : 150; ]]]'\n  transition: transform 300ms ease-out, left 200ms, top 150ms\n  transform: "+transform)
		p.Layout = bytes.ReplaceAll(p.Layout, []byte("--space:3px 4px;--align:center"), []byte("--space:26px;--align:translateX(30px)"))
		if err := g.compileStyles(&p); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"tr_transform", "tr_left", "tr_top", "x_len", "y_len", "translate_x_len", "translate_y_len"} {
			if !bytes.Contains(p.Scene.Blob, []byte(key)) {
				t.Fatal("missing route", key)
			}
		}
		g.project = p
		plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
		if err != nil {
			t.Fatal(err)
		}
		s := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
		var scene bytes.Buffer
		scene.Write(p.Scene.Blob)
		for i, want := range []map[string]int32{
			{"x": 26, "y": 150, "translate_x": 30, "translate_y": 0},
			{"x": 1<<24 + 40, "y": 100, "translate_x": 0, "translate_y": 1<<24 - 25},
			{"x": 26, "y": 150, "translate_x": 30, "translate_y": 0},
		} {
			s.States[haConnectedEntity] = binding.Entity{State: i == 1, Available: true}
			if i == 1 {
				s.CSS["--space"] = "40%"
				s.CSS["--align"] = "translateY(-25%)"
			} else {
				s.CSS["--space"] = "26px"
				s.CSS["--align"] = "translateX(30px)"
			}
			f := plan.frame(s, []string{haConnectedEntity, "css:--space", "css:--align"})
			if f == nil || len(f.Errors) > 0 {
				t.Fatal(i, f)
			}
			for id, a := range plan.routes {
				if v, ok := want[a.Property]; ok {
					if plan.values[id] != v {
						t.Fatalf("step %d %s got %v, want %d", i, a.Property, plan.values[id], v)
					}
					delete(want, a.Property)
				}
			}
			if len(want) > 0 {
				t.Fatal(want)
			}
			for idx, id := range p.Scene.IDs {
				if err := binary.Write(&scene, binary.LittleEndian, []uint32{uint32(idx), 0, uint32(plan.values[id].(int32))}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if path := os.Getenv("POSITION_SCENE"); path != "" {
			if err := os.WriteFile(path+strconv.Itoa(variant), scene.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDynamicStyleParts(t *testing.T) {
	for kind, y := range map[string]string{
		"label": `text: Hello
styles:
  text:
    font-size: '[[[ return 21; ]]]'
    font-weight: '[[[ return "bold"; ]]]'
    letter-spacing: '[[[ return -1; ]]]'
    text-align: '[[[ return "center"; ]]]'
    color: '[[[ return cssVar("--ink"); ]]]'
  container:
    border: var(--outline)
    box-shadow: var(--shadow)
    border-radius: '[[[ return "4px 6px"; ]]]'
    transform: '[[[ return "scale(0.8)"; ]]]'
    opacity: '[[[ return 0.75; ]]]'`,
		"switch": `styles:
  knob:
    default:
      padding: '[[[ return "-4px"; ]]]'
      border-radius: '[[[ return 26; ]]]'
  track:
    checked:
      background: '[[[ return "var(--ink)"; ]]]'`,
		"line": `points: [{x: 0, y: 0}, {x: 90, y: 0}]
styles:
  line:
    stroke: '[[[ return "#abc8"; ]]]'
    stroke-width: '[[[ return 2; ]]]'
    stroke-linecap: '[[[ return "round"; ]]]'`,
		"button": `text: Room
text2: Status
styles:
  container:
    default:
      background: '[[[ return "#112233"; ]]]'
      padding: '[[[ return "2px 5px"; ]]]'
      box-shadow: '[[[ return "var(--shadow)"; ]]]'
  text:
    default:
      font-size: '[[[ return 21; ]]]'
      align-self: var(--align)
  text2:
    pressed:
      color: '[[[ return helpers.cssVar("--ink"); ]]]'`,
		"blank": `style:
  display: grid
  grid-template-columns: 1fr
  grid-template-rows: 1fr
  gap: '[[[ return "4px 5px"; ]]]'
  justify-content: var(--align)
  align-content: '[[[ return "end"; ]]]'`,
	} {
		t.Run(kind, func(t *testing.T) {
			g := testGateway(t)
			p := dynamicProject(t, kind, y)
			if err := g.compileStyles(&p); err != nil {
				t.Fatal(err)
			}
			g.project = p
			plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
			if err != nil {
				t.Fatal(err)
			}
			f := plan.frame(binding.Snapshot{CSS: p.Styles.Variables()}, nil)
			if f == nil || len(f.Errors) != 0 || len(f.Values) < 2 {
				t.Fatal(f)
			}
		})
	}
}

func TestDynamicStyleSheet(t *testing.T) {
	g := testGateway(t)
	raw, _ := json.Marshal(editor.Document{Version: 4, CSS: `/* color: [[[ ignored ]]]; */
 .status {color: [[[ if (entity?.state) {return "#12345680";} return "#abcdef"; ]]];}
 .status {padding: [[[ const x=Math.floor(Math.random()*20)+(entity.state?20:0);return x+"px"; ]]];}`,
		Children: []editor.Element{
			{UID: "a", ID: "a", Type: "label", YAML: "class: status\nentity: panel.a\ntext: A"},
			{UID: "b", ID: "b", Type: "label", YAML: "class: status\nentity: panel.b\ntext: B"},
		}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	// Reload the serialized projections so this covers shared JS evaluation
	// even if the slot pointers have changed.
	saved, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(saved, &g.project); err != nil {
		t.Fatal(err)
	}
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{States: map[string]binding.Entity{"panel.a": {State: true}, "panel.b": {State: false}}}
	f := plan.frame(snap, nil)
	if f == nil || len(f.Errors) > 0 || len(f.Values) != 12 {
		t.Fatal(f)
	}
	pads := map[string]any{}
	for id, a := range plan.routes {
		got := f.Values[id]
		switch a.Property {
		case "text_color":
			if got != map[string]uint32{"a": 0x123456, "b": 0xabcdef}[a.Widget] {
				t.Fatal(a, got)
			}
		case "text_opa":
			if got != map[string]int32{"a": 128, "b": 255}[a.Widget] {
				t.Fatal(a, got)
			}
		default:
			if prev, ok := pads[a.Widget]; ok && prev != got {
				t.Fatal("inconsistent padding", a, got, prev)
			}
			pads[a.Widget] = got
		}
	}
	snap.States["panel.b"] = binding.Entity{State: true}
	f = plan.frame(snap, []string{"panel.b"})
	if f == nil || len(f.Values) != 6 {
		t.Fatal(f)
	}
	for id := range f.Values {
		if plan.routes[id].Widget != "b" {
			t.Fatal(id)
		}
	}
}

func TestGradientBinding(t *testing.T) {
	for _, value := range []string{
		"linear-gradient(136deg, var(--ink) 20%, #abcdef 75%)",
		"linear-gradient(var(--angle, 136deg), var(--ink) 20%, #abcdef 75%)",
		"[[[ return entity?.state ? '#ff000080' : 'linear-gradient(136deg, var(--ink) 20%, #abcdef 75%)'; ]]]",
	} {
		g := testGateway(t)
		p := dynamicProject(t, "blank", "entity: panel.ha_api_connected\nstyle: {background-color: red}\nstyles:\n  container:\n    background: |-\n      "+value)
		if err := g.compileStyles(&p); err != nil {
			t.Fatal(err)
		}
		g.project = p
		plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
		if err != nil {
			t.Fatal(err)
		}
		snap := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{haConnectedEntity: {State: false, Available: true}}}
		frame := func(change string, want map[string]any) {
			t.Helper()
			f := plan.frame(snap, []string{change})
			if f == nil || len(f.Errors) != 0 {
				t.Fatal(value, change, f)
			}
			got := map[string]any{}
			for _, s := range p.Styles.Slots {
				if s.Expr != "" {
					continue
				}
				switch v := s.Value.(type) {
				case int:
					got[s.Property] = int32(v)
				case string:
					if s.Type == "color" {
						n, err := strconv.ParseUint(strings.TrimPrefix(v, "#"), 16, 32)
						if err != nil {
							t.Fatal(err)
						}
						got[s.Property] = uint32(n)
					}
				}
			}
			for id, a := range plan.routes {
				got[a.Property] = plan.values[id]
			}
			for k, v := range want {
				if got[k] != v {
					t.Fatalf("%s %s %s expected %#v got %#v", value, change, k, v, got)
				}
			}
		}
		frame("*", map[string]any{"bg_grad_dir": int32(3), "bg_grad_angle": int32(136000), "bg_color": uint32(0x123456), "bg_opa": int32(255), "bg_main_opa": int32(128), "bg_grad_color": uint32(0xabcdef), "bg_main_stop": int32(51), "bg_grad_stop": int32(191)})
		snap.CSS["--ink"] = "#123abc"
		frame("css:--ink", map[string]any{"bg_color": uint32(0x123abc), "bg_main_opa": int32(255)})
		if strings.Contains(value, "var(--angle") {
			snap.CSS["--angle"] = "-90deg"
			frame("css:--angle", map[string]any{"bg_grad_dir": int32(2), "bg_color": uint32(0xabcdef), "bg_grad_color": uint32(0x123abc), "bg_grad_stop": int32(204)})
		}
		if value[0] == '[' {
			snap.States[haConnectedEntity] = binding.Entity{State: true, Available: true}
			frame(haConnectedEntity, map[string]any{"bg_grad_dir": int32(0), "bg_color": uint32(0xff0000), "bg_opa": int32(128)})
			snap.States[haConnectedEntity] = binding.Entity{State: false, Available: true}
			frame(haConnectedEntity, map[string]any{"bg_grad_dir": int32(3), "bg_grad_angle": int32(136000), "bg_color": uint32(0x123abc), "bg_opa": int32(255)})
		}
	}
}
