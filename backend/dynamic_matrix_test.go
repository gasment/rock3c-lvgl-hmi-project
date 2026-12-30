package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
)

func TestDynamicMatrixCapacity(t *testing.T) {
	g := testGateway(t)
	const base = `entity: sensor.ap
items_path: entity.attributes.devices
max_rows: 2
common_row:
  text: '[[[ return key + "/" + Object.keys(list).length; ]]]'
  tap_action: {action: delay, duration: 1}
styles:
  items:
    text:
      default: {color: '[[[ return item.online ? "#11aa22" : "#bb2233"; ]]]'}
`
	makeNode := func(id, options string) editor.Element {
		return editor.Element{UID: id, ID: id, Type: "dynamic_buttonmatrix", YAML: base + options}
	}
	for _, bad := range []string{"0", "-1", "65", "1.5", "null", "'2'", "true", "[2]"} {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{makeNode("ap", "capacity: "+bad)}})
		if err := g.compileStyles(&project{Layout: raw}); err == nil || !strings.Contains(err.Error(), "capacity") {
			t.Fatalf("capacity %s: %v", bad, err)
		}
	}
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
		makeNode("small", "capacity: 1"),
		makeNode("tall", "capacity: 3\nrow_height: 72\noverflow_y: auto"),
		makeNode("legacy", ""),
	}})
	p := project{Layout: raw}
	var preview []scene.Node
	if err := g.compileScene(&p, &preview); err != nil {
		t.Fatal(err)
	}
	caps := map[string]int{"small": 1, "tall": 3, "legacy": 64}
	matrices := map[string]*scene.ButtonMatrix{}
	for _, node := range preview {
		matrices[node.ID] = node.ButtonMatrix
	}
	for id, want := range caps {
		m := matrices[id]
		if m == nil || len(m.Keys) != want || len(m.Rows) != want || m.VisibleRows != 2 || m.ScrollY != 2 || (id == "tall") != (m.RowHeight == 72) {
			t.Fatalf("%s: invalid matrix or viewport", id)
		}
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	devices := object{"AP10": object{}, "AP1": object{"online": true}, "AP2": object{}, "AP3": object{}}
	snap := binding.Snapshot{States: map[string]binding.Entity{"sensor.ap": {Available: true, Attributes: object{"devices": devices}}}}
	counts := map[string]int{}
	for _, r := range engine.Evaluate(snap, "*") {
		if r.Error != "" {
			t.Fatal(r)
		}
		d := doc.Bindings[r.ID-1]
		if d.Row == nil {
			continue
		}
		target := d.Target
		if d.Row.Index >= caps[target.Widget] {
			t.Fatalf("unexpected binding %+v", target)
		}
		counts[target.Widget+"/"+target.Property]++
		if target.Property == "text" && d.Row.Index == 0 && r.Value != "AP1/4" {
			t.Fatalf("lost original collection: %v", r)
		}
	}
	revision := p.lists.capture(snap, nil, true)
	for id, want := range caps {
		for _, property := range []string{"text", "hidden", "text_color"} {
			if n := counts[id+"/"+property]; n != want {
				t.Fatalf("%s/%s got %d bindings, want %d", id, property, n, want)
			}
		}
		if len(p.Actions[id].Buttons) != want {
			t.Fatalf("%s action count", id)
		}
	}
	event := &matrixGesture{Revision: revision}
	if _, err := p.matrixEvent("small", 2, event); err == nil {
		t.Fatal("out-of-capacity action")
	}
	if b, err := p.matrixEvent("tall", 3, event); err != nil || b.Key != "AP3" {
		t.Fatal(b, err)
	}
}

func TestOptimisticMatrixScene(t *testing.T) {
	g := testGateway(t)
	const options = `optimistic: true
sync_timeout: 300
width: 300
height: 120
x: 0
tap_action: {action: delay, duration: 1}
`
	const single = `one_checked: true
checked_button: '[[[ return "0"; ]]]'
transition: {checked: {effect: move, duration: 120}}
`
	const list = `entity: panel.wifi_scan
row_height: 60
empty_text: ""
common_row:
  text: '[[[ return item.ssid; ]]]'
`
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
		{UID: "a", ID: "a", Type: "buttonmatrix", YAML: options + single + `y: 0
rows: [[{id: '0', text: A}, {id: '1', text: B, hold_action: {action: delay, duration: 1}}, {id: '2', text: C}]]`},
		{UID: "b", ID: "b", Type: "buttonmatrix", YAML: options + `y: 140
rows: [[{id: '0', text: A, checked: '[[[ return true; ]]]'}, {id: '1', text: B, checked: '[[[ return false; ]]]'}]]`},
		{UID: "c", ID: "c", Type: "dynamic_buttonmatrix", YAML: options + single + "y: 280\n" + list},
		{UID: "d", ID: "d", Type: "dynamic_buttonmatrix", YAML: options + "y: 420\none_checked: false\n" + list + "  checked: '[[[ return item.signal > 60; ]]]'"},
	}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{States: map[string]binding.Entity{wifiScanEntity: {State: "idle", Available: true, Attributes: object{"networks": wifiNetworks("A:90\nB:50")}}}}
	values := map[int]any{}
	for _, r := range engine.Evaluate(snap, "*") {
		if r.Error != "" {
			t.Fatal(r)
		}
		values[int(r.ID)] = r.Value
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	emit := func(i int, v any) {
		switch x := v.(type) {
		case bool:
			var bit uint32
			if x {
				bit = 1
			}
			binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), 0, bit})
		case string:
			binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), uint32(len(x) + 1)})
			out.WriteString(x)
		default:
			t.Fatalf("%d: %T", i, v)
		}
	}
	index := map[string]int{}
	for i, id := range p.Scene.IDs {
		a := doc.Bindings[id-1].Target
		index[a.Widget+"/"+a.Property+"/"+a.Item] = i
		v := values[int(id)]
		if a.Widget == "d" && a.Property == "checked" && v != (a.Item == "0") {
			t.Fatal(a, v)
		}
		emit(i, v)
	}
	for _, update := range []struct {
		key   string
		value any
	}{
		{"a/checked_button/", "0"}, {"a/checked_button/", "1"}, {"a/checked_button/", "2"},
		{"b/checked/1", true}, {"d/checked/0", false}, {"c/text/1", "New"}, {"d/hidden/1", true},
	} {
		i, ok := index[update.key]
		if !ok {
			t.Fatal(update.key)
		}
		emit(i, update.value)
	}
	if path := os.Getenv("MATRIX_OPT_SCENE"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDynamicButtonMatrix(t *testing.T) {
	g := testGateway(t)
	makeProject := func(y string) project {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "net", UID: "net", Type: "dynamic_buttonmatrix", YAML: y}}})
		return project{Layout: raw}
	}
	readme, err := os.ReadFile("editor/dynamic_buttonmatrix/README.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := strings.Split(string(readme), "```")
	example := makeProject(strings.TrimPrefix(blocks[1], "yaml") + strings.TrimPrefix(blocks[3], "yaml"))
	if err := g.compileStyles(&example); err != nil {
		t.Fatal(err)
	}
	const cfg = `entity: panel.wifi_scan
reset_on_hide: true
show_container: '[[[ return states["panel.wifi_scan"]?.state !== "hidden"; ]]]'
width: 300
height: 180
max_rows: 2
empty_text: '[[[ return entity.state === "scanning" ? "Scanning" : "No networks"; ]]]'
row_height: 86
overflow_y: auto
show_scrollbar: '[[[ return entity.attributes.networks.length < 4; ]]]'
transition:
  checked: {effect: [fade, scale], duration: 300, easing: ease-in-out, scale: 0.85}
common_row:
  text: '[[[ return item.ssid; ]]]'
  text2: '[[[ return (index+1) + " " + item.signal + "%"; ]]]'
  line:
    points: [{x: 0, y: 0}, {x: '[[[ return item.signal; ]]]', y: 0}]
  layout_item: {line: {order: 1}, text2: {order: 2}}
  tap_action:
    action: set_css_variable
    variable: --network
    value: '[[[ return trigger.button.index + "-" + trigger.button.text; ]]]'
styles:
  scrollbar: {width: 5px, background: '#12569a80'}
  empty:
    color: '#147abc'
    text-align: center
  items:
    layout: {display: flex, justify-content: space-between}
    line:
      default:
        stroke: '[[[ return item.signal > 75 ? "#00ff88" : "#cc2200"; ]]]'
        stroke-width: '[[[ return index ? "3px" : "4px"; ]]]'
    container:
      default: {padding: 4px, background-color: '[[[ return item.signal > 75 ? "#284766" : "#752e3b"; ]]]'}
      checked: {background-color: '#123456'}
    text:
      default: {white-space: nowrap, text-overflow: ellipsis}
      checked: {text-overflow: scroll-circular}
    text2:
      default: {color: '[[[ return item.signal > 75 ? "#abcdef" : "#ed5467"; ]]]', text-overflow: clip}
`
	for _, bad := range []string{"rows: []", "items_path: 'entity; bad'", "max_rows: 65", "row_height: 0", "overflow_y: visible", "common_row: {id: x, text: Hi}"} {
		p := makeProject("entity: panel.wifi_scan\n" + bad)
		if err := g.compileStyles(&p); err == nil {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{"row_height: [48, 60]", "column_width: [1fr]", "reset_on_hide: 1", "empty_text: 3", "empty_text: '[[[ return (; ]]]'", "styles: {empty: {width: 90px}}", "styles: {empty: {font-family: missing_font}}"} {
		p := makeProject("entity: panel.wifi_scan\ncommon_row: {text: A}\n" + bad)
		if err := g.compileStyles(&p); err == nil {
			t.Fatal(bad)
		}
	}
	grid := makeProject(`entity: panel.wifi_scan
max_rows: 2
common_row:
  image: {src: '[[[ return item.signal > 50 ? "strong" : "weak"; ]]]', width: 24, height: 24}
  text: '[[[ return item.ssid; ]]]'
  text2: WiFi
  layout_item: {image: icon, text: title, text2: value}
styles:
  items:
    layout:
      display: grid
      grid-template-columns: 48px 1fr
      grid-template-rows: 1fr 1fr
      grid-template-areas: '"icon title" "icon value"'
`)
	if err := g.compileStyles(&grid); err != nil {
		t.Fatal(err)
	}
	gridDoc, err := layoutBindings(grid)
	if err != nil {
		t.Fatal(err)
	}
	gridEngine, err := binding.Compile(gridDoc, nil)
	if err != nil {
		t.Fatal(err)
	}
	images := map[string]any{}
	for _, r := range gridEngine.Evaluate(binding.Snapshot{States: map[string]binding.Entity{wifiScanEntity: {State: "idle", Available: true, Attributes: object{"networks": wifiNetworks("Test:79")}}}}, "*") {
		if r.Error != "" {
			t.Fatal(r)
		}
		a := gridDoc.Bindings[r.ID-1].Target
		if a.Property == "bg_resource" {
			images[a.Item] = r.Value
		}
	}
	if images["0"] != "strong" || images["1"] != "none" {
		t.Fatal(images)
	}
	source := cfg
	if os.Getenv("DYNAMIC_MATRIX_AUTO") != "" {
		source = strings.Replace(source, "row_height: 86\n", "", 1)
	}
	p := makeProject(source)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	const same = "A:90\nB:75"
	for frame, raw := range []string{"", "A:80\nB:70\nC:60\nD:50", "B:80", "Z:56\nB:42", "", same, same, same} {
		networks := wifiNetworks(raw)
		snap := binding.Snapshot{States: map[string]binding.Entity{wifiScanEntity: {State: "idle", Available: true, Attributes: object{"networks": networks}}}}
		if frame == 0 || frame == 6 {
			e := snap.States[wifiScanEntity]
			e.State = "scanning"
			if frame == 6 {
				e.State = "hidden"
			}
			snap.States[wifiScanEntity] = e
		}
		if err := binary.Write(&out, binary.LittleEndian, uint32(frame+1)); err != nil {
			t.Fatal(err)
		}
		results := engine.Evaluate(snap, "*")
		for i, id := range p.Scene.IDs {
			var v any
			for _, r := range results {
				if r.Error != "" {
					t.Fatal(r)
				}
				if r.ID == id {
					v = r.Value
				}
			}
			a := doc.Bindings[id-1].Target
			if a.Widget == "net:empty" && a.Property == "text" {
				want := "No networks"
				if frame == 0 {
					want = "Scanning"
				}
				if v != want {
					t.Fatal(a, v)
				}
			}
			if raw != "" && a.Item == "0" && a.Property == "text" && v != networks[0].SSID {
				t.Fatal(a, v)
			}
			if strings.HasPrefix(raw, "A:80") && a.Item == "1" && a.Property == "text2" && v != "2 70%" {
				t.Fatal(a, v)
			}
			if a.Part == "text2" && a.Property == "text_color" && frame == 1 {
				if a.Item == "0" && v != uint32(0xabcdef) || a.Item == "1" && v != uint32(0xed5467) || a.Item == "4" && v != nil {
					t.Fatal(a, v)
				}
			}
			switch x := v.(type) {
			case nil:
				binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), ^uint32(0)})
			case uint32:
				binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), 0, x})
			case int32:
				binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), 0, uint32(x)})
			case string:
				binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), uint32(len(x) + 1)})
				out.WriteString(x)
			case bool:
				var bit uint32
				if x {
					bit = 1
				}
				binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), 0, bit})
			default:
				t.Fatal(a, v)
			}
		}
	}
	if path := os.Getenv("DYNAMIC_MATRIX_SCENE"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	g.automation.mu.Lock()
	err = g.triggerButtonLocked(g.automation.device, p, "net", "tap", 2, 1, "B", func(err error) { done <- err })
	g.automation.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil || g.automationValues["--network"] != "1-B" || p.Actions["net"].Buttons[1].Button.Text != "" {
		t.Fatal(err, g.automationValues)
	}
}

func TestDynamicMatrixRowStyles(t *testing.T) {
	const id = "sensor.ap"
	const cfg = `entity: sensor.ap
items_path: entity.attributes.ap_status
width: 410
height: 400
row_height: 60
common_row:
  image: {src: '[[[ return "none"; ]]]', width: 24, height: 24}
  text: '[[[ return key; ]]]'
  text2: MAC
  text3: IP
  text4: icon
  styles:
    text4:
      checked: {color: '[[[ return index === 0 ? "#111111" : "#222222"; ]]]'}
    text3:
      default: {font-size: 18px}
styles:
  items:
    layout: {display: flex}
    container:
      pressed: {background: '[[[ return item.status==="active" ? "#aabbcc80" : "#010203"; ]]]'}
      disabled: {padding: '[[[ return index + "px"; ]]]'}
    image:
      focused: {opacity: '[[[ return key === "AP2" ? 1 : 0; ]]]'}
    text:
      focus_key: {color: '[[[ return list[key]===item ? "#123456" : "#000000"; ]]]'}
      edited: {text-overflow: '[[[ return item.status==="active" ? "clip" : "ellipsis"; ]]]'}
    text2:
      checked_pressed: {margin-left: '[[[ return index + 2; ]]]'}
    text3:
      default: {font-size: '[[[ return item.missing.error; ]]]'}
      checked_disabled: {font-size: '[[[ return index + 12; ]]]'}
    text4:
      default:
        color: >
          [[[ return item.status==="active" ? "var(--active)" : "#E63838"; ]]]
        margin-left: -22px
        font-size: '[[[ const key=20; return key; ]]]'
      checked: {color: '#efefef'}
`
	g := testGateway(t)
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "ap", UID: "ap", Type: "dynamic_buttonmatrix", YAML: cfg}}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := object{"status": "active"}
	b := object{"status": "offline"}
	snap := func(rows object, active string) binding.Snapshot {
		return binding.Snapshot{
			States: map[string]binding.Entity{id: {Available: true, Attributes: object{"ap_status": rows}}},
			CSS:    map[string]string{"--active": active},
		}
	}
	rows := object{"AP10": b, "AP2": a}
	start := snap(rows, "#69CB91")
	values := map[string]any{}
	collect := func(out []binding.Result) {
		for _, r := range out {
			d := doc.Bindings[r.ID-1]
			if r.Error != "" {
				t.Fatalf("%+v %s", d.Target, r.Error)
			}
			if d.Style == nil {
				continue
			}
			if d.Row != nil && d.Row.Index >= 2 && r.Value != nil {
				t.Fatalf("unused: %+v", r)
			}
			values[previewAddress(d.Target)] = r.Value
		}
	}
	check := func(s string, v any) {
		if got, ok := values["ap/"+s]; !ok || got != v {
			t.Errorf("%s: got %v (%T), want %v (%T)", s, got, got, v, v)
		}
	}
	collect(eng.Evaluate(start, "*"))
	check("text_color:text4:default/0", uint32(0x69cb91))
	check("text_color:text4:default/1", uint32(0xe63838))
	check("text_color:text4:checked/0", uint32(0x111111))
	check("text_color:text4:checked/1", uint32(0x222222))
	check("bg_opa:container:pressed/0", int32(128))
	check("bg_color:container:pressed/1", uint32(0x010203))
	check("pad_left:container:disabled/1", int32(1))
	check("opa_layered:image:focused/0", int32(255))
	check("opa_layered:image:focused/1", int32(0))
	check("text_color:text:focus_key/0", uint32(0x123456))
	check("margin_left:text2:checked_pressed/1", int32(3))
	check("font_size:text3:checked_disabled/0", int32(12))
	check("font_size:text4:default", int32(20))
	if values["ap/text_overflow:text:edited/0"] == values["ap/text_overflow:text:edited/1"] {
		t.Fatal("missing per-row text overflow")
	}
	if out := eng.Evaluate(start, "sensor.other"); len(out) != 0 {
		t.Fatal(out)
	}
	collect(eng.Evaluate(snap(rows, "#123123"), "css:--active"))
	check("text_color:text4:default/0", uint32(0x123123))
	collect(eng.Evaluate(snap(object{"AP10": b}, "#123123"), id))
	check("text_color:text4:default/0", uint32(0xe63838))
	check("text_color:text4:default/1", nil)
	collect(eng.Evaluate(start, id))
	check("text_color:text4:default/0", uint32(0x69cb91))
	check("text_color:text4:default/1", uint32(0xe63838))
}
