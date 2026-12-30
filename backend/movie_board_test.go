package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/scene"
	"testing"
)

const movieSample = `resources:
  fan50: {path: icon/status_item/fan_animate_50x50.svg}
  fan65: {path: icon/status_item/fan_anmi.svg}
  fanGif: {path: icon/status_item/fan.gif}
  fan30: {path: icon/status_item/fan_animate_50x50_sprite_fw50_fh50_fc60_fps30.webp}
  fan60: {path: icon/status_item/fan_animate_50x50_sprite_fw50_fh50_fc120_fps60.webp}
`

func addMovieFixture(t *testing.T, g *gateway) {
	if os.Getenv("HMI_MOVIE_SAMPLE") != "1" {
		return
	}
	g.data = filepath.Dir(os.Getenv("HMI_RESOURCE_CACHE"))
	var err error
	g.assetRoot, err = os.OpenRoot("/home/rock3c-lvgl-hmi-assets")
	if err != nil {
		t.Fatal(err)
	}
	defer g.assetRoot.Close()
	assets, e := g.importResources(movieSample)
	if e != nil {
		t.Fatal(e)
	}
	var layout scene.Layout
	if e = json.Unmarshal(g.project.Layout, &layout); e != nil {
		t.Fatal(e)
	}
	page := layout.Pages["status"]
	doc, e := layoutBindings(g.project)
	if e != nil {
		t.Fatal(e)
	}
	var styles csslv.Program
	names := []string{"fan50", "fan65", "fanGif", "fan30", "fan60"}
	for _, name := range names {
		a := assets[name]
		if a.Movie == 0 {
			t.Fatal(name)
		}
		fmt.Printf("MOVIE_ASSET id=%s bytes=%d hash=%s\n", name, a.Movie, a.Hash)
	}
	for i := 0; i < 16; i++ {
		id := fmt.Sprintf("movie%d", i)
		page.Containers = append(page.Containers, scene.Node{ID: id, Type: "blank", Tag: "div"})
		for _, kv := range []struct {
			k string
			v any
		}{{"x", 15 + i*78}, {"y", 736}, {"width", 50}, {"height", 50}, {"bg_resource", names[i%5]}} {
			typ := "int"
			if kv.k == "bg_resource" {
				typ = "string"
			}
			styles.Slots = append(styles.Slots, csslv.Slot{Page: "status", Widget: id, Property: kv.k, Type: typ, Value: kv.v})
		}
	}
	layout.Pages["status"] = page
	raw, e := json.Marshal(layout)
	if e != nil {
		t.Fatal(e)
	}
	doc.Bindings = appendStyles(doc.Bindings, &styles)
	g.project.Scene, e = scene.CompileResources(raw, doc, interactionTable(g.project.Actions), assets)
	if e != nil {
		t.Fatal(e)
	}
}
