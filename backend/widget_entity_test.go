package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestWidgetEntitySelection(t *testing.T) {
	g := testGateway(t)
	raw, err := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
		{UID: "level", ID: "level", Type: "slider", YAML: `entity: |
  [[[return cssVar(variables.name);]]]
variables: {name: --lamp}
value: '[[[return entity?.attributes?.brightness ?? 1;]]]'
show_container: {entity: var(--lamp), equals: "on"}
styles:
  fill:
    default:
      background-color: '[[[return entity?.state==="on"?"#ff0000":"#0000ff";]]]'`},
		{UID: "relay", ID: "relay", Type: "switch", YAML: `entity: var(--lamp)
tap_action: {action: toggle}`},
		{UID: "list", ID: "list", Type: "dynamic_buttonmatrix", YAML: `entity: var(--lamp)
items_path: entity.attributes.items
row_height: 44
common_row:
  text: '[[[ return item.title; ]]]'
tap_action: {action: set-css-variable, variable: --chosen, value: '[[[return trigger.button.text;]]]'}`},
		{UID: "status", ID: "status", Type: "label", YAML: `text:
  carousel:
    messages:
      - text: {entity: var(--lamp)}
        show: {entity: '[[[return cssVar("--lamp");]]]', equals: "on"}
      - text: alternate`},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw, Revision: 1}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	rt := &automationRuntime{panel: &panelActions{project: p}}
	snap := binding.Snapshot{CSS: map[string]string{}, States: map[string]binding.Entity{}}
	var rev uint32
	for i, id := range []string{"light.a", "light.b"} {
		snap.CSS["--lamp"] = id
		snap.States[id] = binding.Entity{State: []string{"on", "off"}[i], Available: true, Attributes: map[string]any{"brightness": 20 + i*50, "items": []any{map[string]any{"title": id}}}}
		f := plan.frame(snap, []string{[]string{"*", "css:--lamp"}[i]})
		if f == nil || len(f.Errors) > 0 || f.ListRevision == rev {
			t.Fatalf("frame %v", f)
		}
		rev = f.ListRevision
		_, item, err := p.lists.lookup("list", rev, 0)
		if err != nil || item.(map[string]any)["title"] != id {
			t.Fatal(item, err)
		}
		if got := rt.widgetProgram(*p.Actions["relay"].Tap); got.Entity != id {
			t.Fatalf("bound gesture %q => %q", got.ID, got.Entity)
		}
		values := map[string]string{}
		for k, a := range plan.routes {
			values[a.Widget+"/"+a.Property] = fmt.Sprint(plan.values[k])
		}
		if values["level/value"] != []string{"20", "70"}[i] ||
			values["level/bg_color"] != []string{"16711680", "255"}[i] ||
			values["level/visible"] != fmt.Sprint(i == 0) || values["relay/checked"] != fmt.Sprint(i == 0) ||
			!strings.Contains(values["status/text"], []string{"\x1f1\x1fon", "\x1f0\x1foff"}[i]) {
			t.Fatal(values)
		}
	}
	snap.CSS["--lamp"] = "none"
	f := plan.frame(snap, []string{"css:--lamp"})
	if f == nil || len(f.Errors) != 0 || f.ListRevision == rev || rt.widgetProgram(*p.Actions["relay"].Tap).Entity != "" || plan.engine.Observes("light.b") || plan.engine.Observes("none") || plan.engine.Observes("") {
		t.Fatalf("unbound frame: %+v", f)
	}
	if _, _, err := p.lists.lookup("list", f.ListRevision, 0); err == nil {
		t.Fatal("previous list still clickable")
	}
	for k, a := range plan.routes {
		switch a.Widget + "/" + a.Property {
		case "level/value":
			if plan.values[k] != int32(1) {
				t.Fatal(plan.values[k])
			}
		case "level/visible", "relay/checked":
			if plan.values[k] != false {
				t.Fatal(a, plan.values[k])
			}
		case "list/hidden":
			if plan.values[k] != true {
				t.Fatal(a, plan.values[k])
			}
		}
	}
	snap.CSS["--lamp"] = "invalid"
	if f := plan.frame(snap, []string{"css:--lamp"}); f == nil || len(f.Errors) == 0 || rt.widgetProgram(*p.Actions["relay"].Tap).Entity != "" {
		t.Fatal("invalid entity retained the previous action target")
	}
}

func TestWidgetEntityNoneDefaults(t *testing.T) {
	g := testGateway(t)
	raw, err := json.Marshal(editor.Document{Version: 4, CSS: ":root { --lamp: none; }", Children: []editor.Element{
		{UID: "temp", ID: "temp", Type: "slider", YAML: "entity: var(--lamp)\nmin: 3000\nmax: 6500"},
		{UID: "title", ID: "title", Type: "label", YAML: "text: {entity: var(--lamp)}"},
		{UID: "value", ID: "value", Type: "label", YAML: `entity: var(--lamp)
text: '[[[return entity?.attributes?.color_temp_kelvin ?? "3000K";]]]'`},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw, Revision: 1}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	f := plan.frame(binding.Snapshot{CSS: p.Styles.Variables()}, []string{"*"})
	if f == nil || len(f.Errors) != 0 {
		t.Fatal(f)
	}
	want := map[string]any{"temp/value": int32(3000), "title/text": "", "value/text": "3000K"}
	for id, a := range plan.routes {
		k := a.Widget + "/" + a.Property
		if v, ok := want[k]; ok {
			if plan.values[id] != v {
				t.Fatalf("%s: %v", k, plan.values[id])
			}
			delete(want, k)
		}
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
}

func TestWidgetEntityNoneAction(t *testing.T) {
	g := testGateway(t)
	for _, target := range []string{"", "target: {entity_id: '[[[return cssVar(\"--lamp\");]]]'}", "target: {entity_id: [light.a, none]}", "data: {entity_id: none}"} {
		config := `entity: var(--lamp)
tap_action:
  - action: set-css-variable
    variable: --lamp
    value: none
  - action: set-css-variable
    variable: --before
    value: '[[[return entity === undefined ? "unbound" : "bound";]]]'
  - action: call-service
    service: light.turn_on
    ` + target + `
  - action: set-css-variable
    variable: --after
    value: unexpected`
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "test", ID: "test", Type: "blank", YAML: config}}})
		p := project{Layout: raw}
		if err := g.compileStyles(&p); err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		g.automation.mu.Lock()
		err := g.submitGestureLocked(g.automation.device, p.Actions["test"].Tap, automationTrigger{Kind: "tap"}, "widget:test", func(e error) { result <- e })
		g.automation.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case err = <-result:
			if err == nil || !(strings.Contains(err.Error(), "未绑定") || strings.Contains(err.Error(), "未就绪")) || g.automationValues["--before"] != "unbound" || g.automationValues["--after"] != "" {
				t.Fatal(target, err, g.automationValues)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("action timed out")
		}
	}
}
