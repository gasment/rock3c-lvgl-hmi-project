package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

const stillKeySVG = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="blue"/></svg>`

func TestMatrixImageInvalid(t *testing.T) {
	g := testGateway(t)
	for _, bad := range []string{"{src: missing}", "{src: ../evil.png}", "{src: none,width: 0}", "{src: none,animation: {speed: -1}}", "{src: none,states: {invalid: none}}", "{src: none,states: {disabled: missing}}"} {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "m", UID: "m", Type: "buttonmatrix", YAML: "rows: [[{id: a, image: " + bad + "}]]"}}})
		if err := g.compileStyles(&project{Layout: raw}); err == nil {
			t.Fatal(bad)
		}
	}
}
func TestMatrixBackgroundShorthand(t *testing.T) {
	g := testGateway(t)
	const config = `rows:
  - - id: home
      checkable: true
      image: {src: none, height: 50, width: 50, animation: {enabled: false}}
      styles:
        container:
          default: {background: transparent, padding: 0px, border-radius: 25px}
          checked: {background: var(--bt-pressed-bg)}
          pressed: {background: '#475569'}
`
	build := func(y string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, CSS: ":root { --bt-pressed-bg: #112233; }", Children: []editor.Element{{ID: "buttonmatrix_navi", UID: "m", Type: "buttonmatrix", YAML: y}}})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	short, err := build(config)
	if err != nil {
		t.Fatal(err)
	}
	long, err := build(strings.ReplaceAll(config, "background:", "background-color:"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(short.Scene.Blob, long.Scene.Blob) || len(short.Scene.IDs) != 2 {
		t.Fatal("background shorthand differs from background-color", short.Scene.IDs)
	}
	for _, s := range short.Styles.Slots {
		if s.Part == "container" && s.Property == "bg_opa" && s.State == "default" && fmt.Sprint(s.Value) != "0" {
			t.Fatal(s)
		}
	}
	if _, err := build(strings.Replace(config, "transparent", "'linear-gradient(136deg, red, blue)'", 1)); err != nil {
		t.Fatal(err)
	}
}
func TestImageMatrix(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("resource importer")
	}
	g, dir := resourceTestGateway(t)
	for name, data := range map[string]string{"spin.svg": animatedSVG, "still.svg": stillKeySVG} {
		if err := os.WriteFile(dir+"/"+name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	build := func(cfg string) *sceneProgramFixture {
		d := editor.Document{Version: 4, Resources: "resources:\n  spin: {path: spin.svg}\n  still: {path: still.svg}", Children: []editor.Element{{ID: "m", UID: "m", Type: "buttonmatrix", YAML: cfg}}}
		raw, _ := json.Marshal(d)
		p := project{Layout: raw}
		if err := g.compileStyles(&p); err != nil {
			t.Fatal(err)
		}
		var props []string
		doc, err := layoutBindings(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range p.Scene.IDs {
			for _, def := range doc.Bindings {
				if def.ID == id {
					props = append(props, def.Target.Property)
				}
			}
		}
		return &sceneProgramFixture{p.Scene.Blob, len(p.Scene.IDs), props}
	}
	const base = `x: 0
y: 0
width: 300
height: 100
one_checked: true
checked_button: b
transition: {checked: {effect: [fade, scale], duration: 300, easing: linear}}
content: {layout: row, gap: 6}
rows:
  - - id: a
      checkable: true
      image: {src: still, width: 16, height: 16, states: {checked: spin, pressed: none}}
    - id: b
      text: Go
      image: {src: spin, animation: {autoplay: false, loop: true, start_frame: 2, speed: 1.5}}
      content: {layout: column}
`
	p := build(base)
	actual := strings.Replace(base, "      checkable: true", "      checkable: true\n      styles: {container: {default: {background: transparent, padding: 0px, border-radius: 25px}, checked: {background: 'var(--bt-pressed-bg, #112233)'}, pressed: {background: '#475569'}}}", 1)
	if fixture := build(actual); fixture.routes != 2 {
		t.Fatal(fixture.routes)
	}
	if p.routes != 0 {
		t.Fatal(p.routes)
	}
	if exe := os.Getenv("HMI_IMAGE_NATIVE"); exe != "" {
		grid := strings.Replace(base, "content: {layout: row, gap: 6}", `styles:
  items:
    layout:
      display: grid
      grid-template-columns: 1fr 1fr
      grid-template-rows: 1fr 1fr
      grid-template-areas: |
        "picture picture"
        "caption caption"
    image:
      default: {image-color: '#247ade', opacity: 1, padding: 2px, background-color: '#123499'}
      checked: {right: 1px, opacity: 0.8}`, 1)
		grid = strings.Replace(grid, "content: {layout: column}", "styles: {container: {default: {padding: 4px 2px 4px 7px}}, image: {default: {justify-self: start, align-self: start, margin: 2px 0 0 3px}, checked: {opacity: 1}}}\n      layout_item: {image: picture, text: caption}", 1)
		grid = strings.Replace(grid, "id: a", "id: a\n      styles: {image: {checked: {right: 0px}}}\n      layout_item: {image: {grid-column: '1 / 3', grid-row: '1 / 3'}}", 1)
		flex := strings.Replace(base, "content: {layout: row, gap: 6}", "styles: {items: {layout: {display: flex, flex-direction: column-reverse, gap: 6px}}}", 1)
		flex = strings.Replace(flex, "content: {layout: column}", "layout_item: {padding-left: 6px, image: {align-self: start, margin-left: 5px, left: 2px}, text: {order: -1}}", 1)
		for mode, sample := range map[string]*sceneProgramFixture{"matrix": p, "grid": build(grid), "flex": build(flex), "wrap": build(`width: 200
fitHeight: true
styles:
  items:
    layout: {display: flex, flex-wrap: wrap, row-gap: 5px}
rows: [[{id: a, text: Hello, image: {src: still, width: 50, height: 50}}]]`), "fit": build(`fitWidth: true
fitHeight: true
styles:
  container: {padding: 5px, row-gap: 8px}
  items: {container: {default: {padding: 2px 3px}}, image: {default: {padding: 2px 3px, border: '1px solid red'}}}
rows:
  - - {id: a, image: {src: still, width: 50, height: 50}}
  - - {id: b, image: {src: spin, width: 30, height: 40}}`)} {
			cmd := exec.Command("timeout", "8", exe, mode)
			cmd.Env = append(os.Environ(), "HMI_RESOURCE_CACHE="+g.resourceDir())
			cmd.Stdin = bytes.NewReader(sample.blob)
			out, err := cmd.CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte("matrix images OK")) {
				t.Fatalf("%v %s", err, out)
			}
			t.Log(mode, string(out))
		}
	}
	dyn := build("rows: [[{id: a, image: {src: {entity: panel.theme_current}, animation: {playing: '[[[ return true; ]]]'}}}]]")
	if dyn.routes != 2 {
		t.Fatal(dyn.routes)
	}
	if dest := os.Getenv("HMI_MATRIX_FIXTURE"); dest != "" {
		for _, name := range []string{"text", "static", "movie", "switch"} {
			var b strings.Builder
			b.WriteString("x: 20\ny: 20\nwidth: 760\nheight: 720\nrows:\n")
			for i := 0; i < 16; i++ {
				if i%4 == 0 {
					b.WriteString("  - ")
				} else {
					b.WriteString("    ")
				}
				fmt.Fprintf(&b, "- id: k%d\n      text: {entity: panel.runtime}\n      checkable: true\n", i)
				if name != "text" {
					src := map[string]string{"static": "still", "movie": "spin", "switch": "{entity: panel.theme_current}"}[name]
					fmt.Fprintf(&b, "      image: {src: %s, width: 64, height: 64}\n", src)
				}
			}
			data := build(b.String())
			want := 16
			if name == "switch" {
				want = 32
			}
			if data.routes != want || len(data.props) != want {
				t.Fatal(data.routes)
			}
			if err := os.WriteFile(dest+"/"+name+".routes", []byte(strings.Join(data.props, " ")), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dest+"/"+name+".bin", data.blob, 0644); err != nil {
				t.Fatal(err)
			}
		}
		files, err := os.ReadDir(g.resourceDir())
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if len(file.Name()) == 64 {
				data, err := os.ReadFile(g.resourceDir() + "/" + file.Name())
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dest+"/"+file.Name(), data, 0644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

type sceneProgramFixture struct {
	blob   []byte
	routes int
	props  []string
}
