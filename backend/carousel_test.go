package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

func tcScene(t *testing.T, children []editor.Element, path string, states map[string]binding.Entity) map[string]string {
	t.Helper()
	g, _ := resourceTestGateway(t)
	raw, err := json.Marshal(editor.Document{Version: 4, Children: children})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{CSS: p.Styles.Variables(), States: states}
	if f := plan.frame(snap, []string{"*"}); f != nil && len(f.Errors) != 0 {
		t.Fatal(f.Errors)
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	result := map[string]string{}
	for i, id := range p.Scene.IDs {
		a := plan.routes[id]
		val := plan.values[id]
		var n uint32
		switch v := val.(type) {
		case string:
			result[a.Widget+"/"+a.Item+"/"+a.Property] = v
			binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(i), uint32(len(v) + 1)})
			out.WriteString(v)
			continue
		case bool:
			if v {
				n = 1
			}
		case int32:
			n = uint32(v)
		case uint32:
			n = v
		case nil:
			binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(i), ^uint32(0)})
			continue
		default:
			t.Fatalf("%s %T", a.Property, v)
		}
		binary.Write(&out, binary.LittleEndian, [3]uint32{uint32(i), 0, n})
	}
	if path != "" {
		if err = os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path+".meta", []byte(fmt.Sprintf("%d %d", len(p.Scene.Blob), len(p.Scene.IDs))), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestCarouselScene(t *testing.T) {
	c := `{carousel: {interval: 500, duration: 200, messages: [A, {text: 'not shown', show: false}, 'Longer caption']}}`
	entries := []editor.Element{
		{ID: "a", UID: "a", Type: "label", YAML: "x: 0\ny: 0\nwidth: auto\nheight: 42\ntext: " + c},
		{ID: "b", UID: "b", Type: "button", YAML: "x: 0\ny: 65\nwidth: auto\nheight: 52\ntext: fixed\nstyles:\n  layout: {display: grid, grid-template-columns: 30px 1fr, grid-template-rows: 1fr, grid-template-areas: '\"text text2\"'}\ntext2: " + c},
		{ID: "c", UID: "c", Type: "textarea", YAML: "x: 0\ny: 180\nwidth: 250\nheight: 48\nplaceholder: " + c},
		{ID: "d", UID: "d", Type: "roller", YAML: "x: 0\ny: 250\nwidth: 250\nheight: 150\nentity: panel.wifi_scan\nitems_path: entity.attributes.networks\ncommon_row: {id: '[[[return item.ssid;]]]', text: '[[[return item.ssid;]]]'}\nempty_text: " + c},
	}
	if path := os.Getenv("TC_SIZE_SCENE"); path != "" {
		timed := append([]editor.Element(nil), entries...)
		timed[0].YAML += "\nstyles: {container: {transition: width 200ms linear}}"
		timed[1].YAML = strings.Replace(timed[1].YAML, "x: 0", "x: 50%", 1) + "\nstyle: {transform: translateX(-50%), transition: width 200ms linear}"
		tcScene(t, timed, path, map[string]binding.Entity{})
	}
	vals := tcScene(t, entries, os.Getenv("TC_SCENE"), map[string]binding.Entity{})
	for _, k := range []string{"a//text", "b/b/text2", "c//input_hint", "d//roller_empty"} {
		if !strings.HasPrefix(vals[k], "\x1eTC1:1:3:200:1:0") || !strings.Contains(vals[k], "\x1f0\x1fnot shown") {
			t.Fatal(k, vals[k])
		}
	}
}
func TestCarouselSources(t *testing.T) {
	for _, m := range []string{"{}", "{messages: []}", "{messages: [abc], effect: xx}", "{messages: [{text: a, show: {bad: 1}}]}", "{messages: [a], interval: 0}", "{messages: [a], skip_empty: 10}", "{messages: [{id: a, text: x}, {id: a, text: y}]}"} {
		p := dynamicProject(t, "label", "text: {carousel: "+m+"}")
		if err := testGateway(t).compileStyles(&p); err == nil {
			t.Fatal(m)
		}
	}
	s := map[string]binding.Entity{wifiScanEntity: {State: "idle", Available: true, Attributes: object{"networks": wifiNetworks("Home:74\nOther:32")}}}
	vals := tcScene(t, []editor.Element{{ID: "m", UID: "m", Type: "dynamic_buttonmatrix", YAML: `entity: panel.wifi_scan
common_row:
  text: '[[[ return item.ssid; ]]]'
  text4:
    carousel:
      messages:
        - text: '[[[ return item.ssid+index; ]]]'
          show: '[[[ return item.signal>50; ]]]'
        - text: {entity: panel.wifi_scan}
          show: {entity: panel.wifi_scan, equals: idle}
        - text: '[[[ return null; ]]]'
empty_text: {carousel: {messages: [Loading, Waiting]}}`}}, "", s)
	if !strings.Contains(vals["m/0/text4"], "\x1f1\x1fHome0") || !strings.Contains(vals["m/1/text4"], "\x1f0\x1fOther1") || !strings.Contains(vals["m/1/text4"], "\x1f1\x1fidle") || !strings.HasSuffix(vals["m/0/text4"], "\x1f0\x1f") {
		t.Fatal(vals["m/0/text4"], vals["m/1/text4"])
	}
}
func TestCarouselBench(t *testing.T) {
	for _, name := range []string{"static", "sync", "stagger"} {
		var b strings.Builder
		b.WriteString(`x: 0
y: 0
width: 1280
height: 800
style: {padding: 12px, column-gap: 10px, row-gap: 10px, background: '#172338'}
styles:
  items:
    layout:
      display: grid
      grid-template-columns: 1fr
      grid-template-rows: 1fr 1fr
      grid-template-areas: '"top" "bottom"'
    container:
      default: {background: '#283F61', border-radius: 18px}
    text:
      default: {font-size: 24px, color: white, justify-self: center, align-self: center}
    text2:
      default: {font-size: 20px, color: '#96C7FB', justify-self: center, align-self: center}
rows:
`)
		for i := 0; i < 25; i++ {
			prefix := "    -"
			if i%5 == 0 {
				prefix = "  - -"
			}
			fmt.Fprintf(&b, "%s id: room%d\n      layout_item: {text: top, text2: bottom}\n", prefix, i)
			for j, k := range []string{"text", "text2"} {
				a := fmt.Sprintf("Room %02d", i+1)
				z := fmt.Sprintf("Zone %02d - AC", i+1)
				if j == 1 {
					a = fmt.Sprintf("Timer 0%d:35", i%9)
					z = fmt.Sprintf("Target %d C", 18+i%10)
				}
				delay := 0
				if name == "stagger" {
					delay = (i*2 + j) * 40
				}
				if name == "static" {
					fmt.Fprintf(&b, "      %s: '%s'\n", k, a)
				} else {
					fmt.Fprintf(&b, "      %s: {carousel: {interval: 1700, duration: 300, delay: %d, messages: ['%s', '%s']}}\n", k, delay, a, z)
				}
			}
		}
		path := ""
		if dir := os.Getenv("TC_BENCH"); dir != "" {
			path = dir + "/" + name
			os.WriteFile(path+".yaml", []byte(b.String()), 0600)
		}
		v := tcScene(t, []editor.Element{{UID: "bench", ID: "bench", Type: "buttonmatrix", YAML: b.String()}}, path, nil)
		if name != "static" && len(v) != 50 {
			t.Fatal(len(v))
		}
	}
}

func TestCarouselEvents(t *testing.T) {
	g := testGateway(t)
	p := dynamicProject(t, "slider", `mode: readwrite
width: 300
height: 20
bubble:
  text:
    carousel:
      messages:
        - text: '[[[return trigger.value+"%";]]]'
        - text: Target`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	rt := newAutomationRuntime(nil, "device", false)
	v := g.sliderBubble(rt, p.Actions["target"], "target", sliderEvent{Phase: 2, Value: 25})
	if !strings.Contains(v, "\x1f25%") || !strings.HasSuffix(v, "\x1fTarget") {
		t.Fatalf("bubble %q", v)
	}
	notify := automationProgram{automationRule: automationRule{ID: "notice", Mode: "single", Scope: "device"}}
	msg := map[string]any{"carousel": map[string]any{"messages": []any{"Alert", "Next"}}}
	if err := compileActionList(&notify, object{"action": "toast", "message": msg}); err != nil {
		t.Fatal(err)
	}
	x := actionExecution{g: g, rt: rt, p: notify, reads: notify.steps[0].reads}
	got, err := x.evaluate(notify.steps[0].fields["message"])
	if err != nil || !strings.Contains(fmt.Sprint(got), "\x1fAlert") || !strings.HasSuffix(fmt.Sprint(got), "\x1fNext") {
		t.Fatal(got, err)
	}
}

func TestCarouselTimerBadge(t *testing.T) {
	g := testGateway(t)
	p := dynamicProject(t, "button", `entity: timer.example
width: auto
height: 30
text: "\U000F0349"
text2:
  carousel:
    messages:
      - id: timer
        show: {entity: timer.example, equals: active}
        text: '[[[return "定时 " + cssVar("--remaining");]]]'
      - id: hint
        text: OK
styles:
  layout: {display: grid, grid-template-columns: 30px 1fr, grid-template-rows: 1fr, grid-template-areas: '"text text2"'}`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	id := "timer.example"
	for _, state := range []string{"idle", "active", "paused"} {
		snap := binding.Snapshot{CSS: map[string]string{"--remaining": "00:30"}, States: map[string]binding.Entity{id: {State: state, Available: true}}}
		if f := plan.frame(snap, []string{"*"}); f != nil && len(f.Errors) > 0 {
			t.Fatal(f.Errors)
		}
		found := false
		for k, r := range plan.routes {
			if r.Property != "text2" {
				continue
			}
			found = true
			want := "\x1f0\x1f定时 00:30"
			if state == "active" {
				want = "\x1f1\x1f定时 00:30"
			}
			if !strings.Contains(fmt.Sprint(plan.values[k]), want) {
				t.Fatal(state, plan.values[k])
			}
		}
		if !found {
			t.Fatal("missing text2")
		}
	}
}

func TestCarouselVisibility(t *testing.T) {
	const car = `{carousel: {empty_text: "fallback", messages: [{text: '[[[return entity?.state==="active"?"timer":"";]]]'}, {text: '[[[return states["sensor.watts"]?.state;]]]', show: {variable: --power, equals: enabled}}, {text: hidden, show: false}]}}`
	for _, tt := range []struct{ kind, yaml, ref string }{
		{"button", "text: icon\ntext2: " + car, "carousel: text2"},
		{"label", "text: " + car, "carousel: text"},
		{"buttonmatrix", "rows: [[{id: room, text: " + car + "}]]", "carousel: text, item: room"},
		{"textarea", "placeholder: " + car, "carousel: placeholder"},
	} {
		g := testGateway(t)
		for _, min := range []int{1, 2} {
			y := "entity: timer.test\n" + tt.yaml + fmt.Sprintf("\nshow_container: {all: [true, {%s, min_messages: %d}]}", tt.ref, min)
			p := dynamicProject(t, tt.kind, y)
			if err := g.compileStyles(&p); err != nil {
				t.Fatal(tt.kind, err)
			}
			g.project = p
			plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
			if err != nil {
				t.Fatal(err)
			}
			var slot uint32
			for id, a := range plan.routes {
				if a.Property == "visible" {
					slot = id
				}
			}
			if slot == 0 {
				t.Fatal("missing visibility")
			}
			for _, v := range []struct {
				state, css, power, changed string
				count                      int
			}{
				{"idle", "disabled", "12", "*", 0},
				{"active", "disabled", "12", "timer.test", 1},
				{"active", "enabled", "12", "css:--power", 2},
				{"active", "enabled", "  ", "sensor.watts", 1},
				{"idle", "enabled", "  ", "timer.test", 0},
				{"idle", "enabled", "0", "sensor.watts", 1},
			} {
				snap := binding.Snapshot{CSS: map[string]string{"--power": v.css}, States: map[string]binding.Entity{"timer.test": {Available: true, State: v.state}, "sensor.watts": {Available: true, State: v.power}}}
				if f := plan.frame(snap, []string{v.changed}); f != nil && len(f.Errors) > 0 {
					t.Fatal(f.Errors)
				}
				if plan.values[slot] != (v.count >= min) {
					t.Fatalf("%s min=%d %+v got %v", tt.kind, min, v, plan.values[slot])
				}
			}
		}
	}
	for _, bad := range []string{"carousel: text2", "carousel: text, min_messages: 0", "carousel: text, item: xx", "carousel: text, typo: 1"} {
		p := dynamicProject(t, "label", "text: "+car+"\nshow_container: {"+bad+"}")
		if err := testGateway(t).compileStyles(&p); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestCarouselListVisibility(t *testing.T) {
	for _, tc := range []struct{ kind, fields string }{
		{"dynamic_buttonmatrix", `common_row: {text: {carousel: {messages: ['[[[return item.ssid;]]]']}}}
show_container: {carousel: text, item: '0'}`},
		{"roller", `common_row: {id: '[[[return item.ssid;]]]',text: '[[[return item.ssid;]]]'}
empty_text: {carousel: {messages: [{text: Waiting, show: '[[[return !entity.attributes.networks.length;]]]'}]}}
show_container: {not: {carousel: empty_text}}`},
	} {
		g := testGateway(t)
		p := dynamicProject(t, tc.kind, "entity: panel.wifi_scan\nitems_path: entity.attributes.networks\n"+tc.fields)
		if err := g.compileStyles(&p); err != nil {
			t.Fatal(tc.kind, err)
		}
		g.project = p
		plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
		if err != nil {
			t.Fatal(err)
		}
		var slot uint32
		for id, a := range plan.routes {
			if a.Property == "visible" {
				slot = id
			}
		}
		for _, visible := range []bool{false, true, false} {
			rows := []any{}
			if visible {
				rows = append(rows, map[string]any{"ssid": "Home"})
			}
			s := binding.Snapshot{States: map[string]binding.Entity{wifiScanEntity: {State: "idle", Available: true, Attributes: object{"networks": rows}}}}
			if f := plan.frame(s, []string{wifiScanEntity}); f != nil && len(f.Errors) > 0 {
				t.Fatal(f.Errors)
			}
			if plan.values[slot] != visible {
				t.Fatal(tc.kind, visible, plan.values[slot])
			}
		}
	}
}
