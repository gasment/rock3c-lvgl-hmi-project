package main

import (
	"encoding/json"
	"os"
	"testing"

	"rock3c_lvgl_hmi/backend/editor"
)

func TestStandaloneButton(t *testing.T) {
	g, dir := resourceTestGateway(t)
	resources := ""
	build := func(y string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Resources: resources, Children: []editor.Element{{UID: "b", ID: "room", Type: "button", YAML: y}}})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	const config = `fitWidth: true
fitHeight: true
checkable: true
checked: true
text: Title
text2: Status
text3: Unit
layout_item: {text2: {order: -1, align-self: start}, text3: {order: -2}}
styles:
  layout: {display: flex, gap: 6px}
  container:
    default: {padding: 4px}
    checked: {background-color: '#123456'}
  text2:
    checked: {color: '#00ff00'}
`
	p, err := build(config)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.Handles) != 1 {
		t.Fatal(p.Scene.Handles)
	}
	if path := os.Getenv("BUTTON_SCENE"); path != "" {
		if err := os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"rows: []", "text: A\nstyles: {items: {}}", "text: A\nstyles: {layout: {display: block}}"} {
		if _, err := build(bad); err == nil {
			t.Fatal(bad)
		}
	}
	image := "none"
	if os.Getenv("HMI_RESOURCE_IMPORT") != "" {
		if err := os.WriteFile(dir+"/still.svg", []byte(stillKeySVG), 0600); err != nil {
			t.Fatal(err)
		}
		resources = "resources: {still: {path: still.svg}}"
		image = "still"
	}
	for _, layout := range []string{`layout_item: {text2: {order: -1}, image: {order: 1}}
styles:
  layout: {display: flex, flex-direction: column, gap: 4px}`, `layout_item: {image: icon, text: title, text2: value}
styles:
  layout:
    display: grid
    grid-template-columns: 48px 1fr
    grid-template-rows: 1fr 1fr
    grid-template-areas: '"icon title" "icon value"'`} {
		p, err := build("image: {src: " + image + ", width: 24, height: 24}\n" + `text: Room
text2: {entity: panel.runtime}
tap_action: {action: delay, duration: 1}
` + layout + `
  image:
    pressed: {opacity: 0.5}
  text:
    disabled: {color: '#cccccc'}
`)
		if err != nil {
			t.Fatal(err)
		}
		keys := p.Actions["room"].Buttons
		if len(keys) != 1 || keys[0].Tap == nil || keys[0].Button.ID != "room" {
			t.Fatal(keys)
		}
	}
}
