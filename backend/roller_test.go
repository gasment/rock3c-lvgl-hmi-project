package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestRollerScene(t *testing.T) {
	g := testGateway(t)
	build := func(configs ...string) (project, error) {
		layout := editor.Document{Version: 4}
		for i, c := range configs {
			id := fmt.Sprintf("wheel%d", i)
			layout.Children = append(layout.Children, editor.Element{ID: id, UID: id, Type: "roller", YAML: c})
		}
		raw, _ := json.Marshal(layout)
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	for _, bad := range []string{"options: []", "options: [a]\ntick_sound: file", "options: [a, a]", "options: [a]\nselected: b", "range: {min: 0, max: 300}", "range: {min: 0, max: 1, step: 0}", "range: {min: 0, max: 4}\noptions: [a]", "items_path: entity.state", "options: [a]\nvisible_rows: 0", "options: [a]\ninfinite: 1", "options: [a]\nrow_height: 0", "options: [a]\nsync_timeout: -1"} {
		if _, err := build(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	doc, err := os.ReadFile("editor/roller/README.md")
	if err != nil {
		t.Fatal(err)
	}
	samples := strings.Split(string(doc), "```yaml\n")[1:]
	if len(samples) != 3 {
		t.Fatal("missing examples")
	}
	for i, example := range samples {
		if _, err = build(strings.SplitN(example, "```", 2)[0]); err != nil {
			t.Errorf("roller example %d: %v", i, err)
		}
	}
	const base = `
y: 50
width: 200
height: 220
visible_rows: 5
anim_duration: 150
styles:
  container: {background: "#eff6ff", border-radius: 18px}
  items:
    default: {font-size: 20px, color: "#718096", text-align: center}
    selected: {font-size: 24px, color: "#247ADE"}
  indicator:
    default: {background: "#247ADE24", border-radius: 12px}
on_change:
  - set_css_variable: {scope: session, variable: --roller-result, value: '[[[ return [trigger.kind, trigger.widget.id, trigger.roller.from.id, trigger.roller.id, trigger.roller.text, trigger.roller.to.index, typeof trigger.value, trigger.roller.source].join("|"); ]]]'}
`
	p, err := build(base+`x: 20
options: [{id: auto, text: Auto}, Low, Mid, High, Turbo]
selected: Low
infinite: true
tap_action: {action: none}
hold_action: {action: none}
`, base+`x: 240
tick_sound: ratchet
range: {min: 17, max: 30, step: 0.5, suffix: ' C'}
selected: 24
`, base+`x: 460
entity: sensor.modes
items_path: entity.attributes.modes
max_options: 8
common_row:
  id: '[[[ return key; ]]]'
  text: '[[[ return item.name; ]]]'
selected: {entity: sensor.modes}
optimistic: true
sync_timeout: 400
empty_text: Empty
`)
	if err != nil {
		t.Fatal(err)
	}
	if p.Actions["wheel1"].Roller.TickSound != 2 || p.Actions["wheel0"].Roller.TickSound != 0 {
		t.Fatal("tick sound mode")
	}
	if p.Actions["wheel0"].ValueChanged == nil || p.Actions["wheel0"].Tap == nil || p.Actions["wheel0"].Hold == nil {
		t.Fatal("missing actions")
	}
	e, err := binding.Compile(binding.Document{Version: binding.Version, Bindings: p.EditorBindings}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]any{}
	for i, name := range []string{"North", "East", "South", "West", "Other"} {
		rows[fmt.Sprintf("k%d", i)] = map[string]any{"name": name}
	}
	snap := binding.Snapshot{States: map[string]binding.Entity{"sensor.modes": {Available: true, State: "k1", Attributes: map[string]any{"modes": rows}}}}
	rev := p.lists.capture(snap, nil, true)
	vals := map[uint32]string{}
	for _, v := range e.Evaluate(snap, "*") {
		if v.Error != "" {
			t.Fatal(v)
		}
		vals[v.ID] = fmt.Sprint(v.Value)
	}
	tr, err := p.rollerContext("wheel2", rollerEvent{Revision: rev, Event: "change", Source: "drag", From: rollerChoice{ID: "k0", Index: 0}, To: rollerChoice{ID: "k1", Index: 1}})
	if err != nil || tr.Roller.Key != "k1" || tr.Roller.Item.(map[string]any)["name"] != "East" {
		t.Fatalf("%+v %v", tr, err)
	}
	var packet bytes.Buffer
	binary.Write(&packet, binary.LittleEndian, [3]uint32{0, 14, 15})
	packet.WriteString("24.0\x0024.0 C\x0024.5\x0024.5 C")
	ev, ok := decodeRoller(3, packet.Bytes())
	if !ok {
		t.Fatal("packet")
	}
	tr, err = p.rollerContext("wheel1", ev)
	if err != nil || tr.Value != 24.5 || tr.From != 24.0 || tr.Roller.To.Index != 15 {
		t.Fatal(tr, err)
	}
	if _, ok = decodeRoller(4, packet.Bytes()); ok {
		t.Fatal("phase")
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	var frame bytes.Buffer
	props := map[string]string{}
	for i, id := range p.Scene.IDs {
		v := vals[id]
		a := p.EditorBindings[id-1].Target
		props[a.Property] = v
		binary.Write(&frame, binary.LittleEndian, [2]uint32{uint32(i), uint32(len(v) + 1)})
		frame.WriteString(v)
	}
	if props["roller_id_1"] != "k1" || props["roller_text_1"] != "East" || props["roller_selected"] != "k1" || props["roller_id_6"] != "" {
		t.Fatal(props)
	}
	out.Write(frame.Bytes())
	if path := os.Getenv("ROLLER_SCENE"); path != "" {
		if err = os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path+".meta", []byte(fmt.Sprintf("%d %d", len(p.Scene.Blob), len(p.Scene.IDs))), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Exercise the actual renderer-to-gateway channel and JS trigger.
	g.mu.Lock()
	g.project = p
	g.mu.Unlock()
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	b, err := g.attachActions(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); g.serveActions(b) }()
	defer func() { child.Close(); <-stopped }()
	defer g.audio.close()
	started := make(chan audioJob, 2)
	g.audio.mu.Lock()
	g.audio.config.TouchEnabled = true
	g.audio.config.TouchVolume = 37
	g.audio.devices = func() []audioDevice { return []audioDevice{{max98357ADevice, "speaker"}} }
	g.audio.play = func(_ context.Context, j audioJob) error { started <- j; return nil }
	g.audio.mu.Unlock()
	var msg bytes.Buffer
	for i, s := range []struct {
		name  string
		index uint32
	}{{"wheel0", 2}, {"wheel1", 27}, {"wheel1", 15}} {
		msg.Reset()
		binary.Write(&msg, binary.LittleEndian, [4]uint32{actionRollerTick, uint32(p.Scene.Handles[s.name]), uint32(i + 1), s.index})
		if _, err = child.Write(msg.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case j := <-started:
		if j.source != builtinRollerAudio || j.volume != 37 {
			t.Fatalf("unexpected feedback: %+v", j)
		}
	case <-time.After(time.Second):
		t.Fatal("no roller click")
	}
	msg.Reset()
	binary.Write(&msg, binary.LittleEndian, [4]uint32{actionRoller, uint32(p.Scene.Handles["wheel1"]), 4, 3})
	msg.Write(packet.Bytes())
	if _, err = child.Write(msg.Bytes()); err != nil {
		t.Fatal(err)
	}
	awaitAutomation(t, func() bool {
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		return b.runtime.values["--roller-result"] == "change|wheel1|24.0|24.5|24.5 C|15|number|drag"
	})
	ev.To.ID = "999"
	if _, err = p.rollerContext("wheel1", ev); err == nil {
		t.Fatal("accepted mismatched id")
	}
	// Missing rows must clear both anchors and retain their subscriptions.
	snap.States["sensor.modes"] = binding.Entity{State: "k0", Available: true, Attributes: map[string]any{"modes": map[string]any{"k0": map[string]any{"name": "New"}}}}
	for _, v := range e.Evaluate(snap, "sensor.modes") {
		if v.Error != "" {
			t.Fatal(v)
		}
		props[p.EditorBindings[v.ID-1].Target.Property] = fmt.Sprint(v.Value)
	}
	if props["roller_id_1"] != "" || props["roller_text_1"] != "" || props["roller_text_0"] != "New" {
		t.Fatal(props)
	}
	for _, src := range []string{"var(--mode)", "'[[[ return Number(entity.state); ]]]'", "{entity: sensor.temp}"} {
		if _, err = build("entity: sensor.temp\nrange: {min: 0, max: 99, digits: 2}\nselected: " + src); err != nil {
			t.Fatal(err)
		}
	}
}
