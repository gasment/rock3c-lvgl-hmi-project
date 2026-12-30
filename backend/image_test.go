package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestImageSettings(t *testing.T) {
	for _, cfg := range []string{"enabled: 1", "autoplay: 'false'", "autoplay: true, playing: false", "enabled: {bad: true}", "start_frame: -1"} {
		data, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "icon", UID: "i", Type: "image", YAML: "animation: {" + cfg + "}"}}})
		if _, err := editor.Lower(data); err == nil {
			t.Errorf("accepted %s", cfg)
		}
	}
	data, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "icon", UID: "i", Type: "image", YAML: "animation: {enabled: {entity: panel.test, path: entity.attributes.running}, autoplay: false}"}}})
	out, err := editor.Lower(data)
	if err != nil || len(out.Bindings) != 2 || out.Bindings[0].Target.Property != "animation_enabled" || out.Bindings[1].Value != false {
		t.Fatal(out, err)
	}
	e, err := binding.Compile(binding.Document{Version: binding.Version, Bindings: out.Bindings}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []bool{false, true, false} {
		r := e.Evaluate(binding.Snapshot{States: map[string]binding.Entity{"panel.test": {Attributes: map[string]any{"running": v}}}}, "panel.test")
		if len(r) == 0 || r[0].Value != v {
			t.Fatal(r)
		}
	}
}

func TestImageNative(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("requires importer")
	}
	g, dir := resourceTestGateway(t)
	for name, data := range map[string]string{"spin.svg": animatedSVG, "fade.svg": fadeSVG, "still.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="12"><rect width="16" height="12" fill="blue"/></svg>`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := editor.Document{Version: 4, Resources: "resources:\n  spin: {path: spin.svg}\n  fade: {path: fade.svg}\n  still: {path: still.svg}", Children: []editor.Element{
		{ID: "pic", UID: "p", Type: "image", YAML: "src: still\nfitWidth: true\nfitHeight: true\ntap_action: {action: animation, target: fan, operation: play}"},
		{ID: "fan", UID: "f", Type: "image", YAML: "width: 40\nheight: 40\nsrc: spin\nstyle: {image-color: cyan}\nanimation: {enabled: false, autoplay: false, start_frame: 2, loop: true, speed: 1.5}"},
	}}
	raw, _ := json.Marshal(d)
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.Handles) != 2 || p.Scene.Resources["spin"].Movie == 0 || p.Scene.Resources["still"].Width != 16 {
		t.Fatal(p.Scene.Resources)
	}
	if exe := os.Getenv("HMI_IMAGE_NATIVE"); exe != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe)
		cmd.Env = append(os.Environ(), "HMI_RESOURCE_CACHE="+g.resourceDir())
		cmd.Stdin = bytes.NewReader(p.Scene.Blob)
		out, err := cmd.CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("image native OK")) {
			t.Fatalf("%v %s", err, out)
		}
		t.Log(string(out))
	}
}
