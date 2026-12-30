package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"strconv"
	"strings"
	"testing"
)

func TestMatrixTextStyles(t *testing.T) {
	g, dir := resourceTestGateway(t)
	build := func(y, reg string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Resources: reg, Children: []editor.Element{{UID: "m", ID: "m", Type: "buttonmatrix", YAML: y}}})
		p := project{Layout: raw, Revision: 1}
		err := g.compileStyles(&p)
		return p, err
	}
	for _, bad := range []string{
		"text: {default: {width: 50%}}", "text: {default: {padding: -1px}}", "text: {unknown: {color: red}}", "text: {default: {font-family: missing}}", "text2: {default: {color: red}}", "text: {default: {font-size: 257px}}",
	} {
		if _, err := build("rows: [[{id: a, text: A, styles: {"+bad+"}}]]", ""); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := build("rows: [[{id: a, text: A, styles: {text: {default: {background: red}}}}]]", ""); err != nil {
		t.Fatal(err)
	}
	sized, err := build("rows: [[{id: a, text: A, styles: {text: {default: {width: 'var(--tag-width, 80px)'}}}}]]", "")
	if err != nil {
		t.Fatal(err)
	}
	g.project = sized
	planSize, err := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"root"}, Native: true})
	if err != nil {
		t.Fatal(err)
	}
	fSize := planSize.frame(binding.Snapshot{CSS: map[string]string{"--tag-width": "105px"}}, []string{"*"})
	if fSize == nil || len(fSize.Values) != 1 || len(fSize.Errors) != 0 {
		t.Fatal(fSize)
	}
	for _, size := range fSize.Values {
		if size != int32(105) {
			t.Fatal(size)
		}
	}
	const config = `width: 320
height: 100
styles:
  items:
    layout: {display: grid, grid-template-columns: 1fr, grid-template-rows: 1fr 1fr}
    container:
      default: {background-color: '#000000', padding: 0px, padding-left: 9px, padding-right: 3px}
      checked: {background-color: '#102030'}
      checked_pressed: {background-color: '#eeeeee'}
    text:
      default: {font-size: 40px, color: '#00ff00'}
      checked: {color: '#ff0000'}
    text2:
      default: {font-size: 16px, color: '#0000ff'}
rows:
  - - id: a
      text: "\U000F02DC"
      text2: 首页
      checkable: true
      checked: true
      styles:
        container:
          default: {padding-top: 2px, padding-bottom: 2px, border: '2px solid #8833aa', border-radius: 6px}
          checked_pressed: {background-color: '#345678'}
          checked_disabled: {background-color: '#abcdef'}
        text:
          default: {color: '#ffff00', font-weight: 500, justify-self: start, margin-left: 3px}
          checked: {left: 3px}
          pressed: {color: '#ffffff'}
          disabled: {color: '#00ffff'}
        text2:
          default: {color: '#0000ff', letter-spacing: 2px, justify-self: end, margin-right: 4px}
          checked: {color: '#ff00ff', text-decoration: underline, right: 2px}
    - id: b
      text: "\U000F02DC"
      text2: 首页
      styles:
        text: {default: {font-size: 24px}}
        text2: {default: {opacity: 0.5, text-align: right}}
`
	y := func(a, b string) string {
		return string(bytes.ReplaceAll(bytes.ReplaceAll([]byte(config), []byte("40px,"), []byte("40px, "+a)), []byte("16px,"), []byte("16px, "+b)))
	}
	p, err := build(y("", " "), "")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(p.Scene.Blob, []byte("text2:checked")) {
		t.Fatal("missing state")
	}
	dynamic := string(bytes.ReplaceAll([]byte(config), []byte("'#0000ff'"), []byte("'var(--accent, #0000ff)'")))
	p, err = build(dynamic, "")
	if err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"root"}, Native: true})
	if err != nil {
		t.Fatal(err)
	}
	f := plan.frame(binding.Snapshot{CSS: map[string]string{"--accent": "#123456"}}, []string{"*"})
	if f == nil || len(p.Scene.IDs) != 4 || len(f.Errors) > 0 {
		t.Fatal(f, p.Scene.IDs)
	}
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		return
	}
	for id, name := range map[string]string{"mdi": "mdi.ttf", "body": "HarmonyOS_Sans_SC_Regular.ttf"} {
		data, e := os.ReadFile("testdata/private/font/" + name)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(dir+"/"+id+".ttf", data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	styled := strings.Replace(y("font-family: mdi,", "font-family: body,"), "color: '#0000ff'}", "color: 'var(--local, #0000ff)'}", 1)
	p, err = build(styled, "resources: {mdi: {path: mdi.ttf}, body: {path: body.ttf}}")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("HMI_MATRIX_TEXT_TEST"); path != "" {
		cmd := exec.Command(path, "matrix-text")
		cmd.Env = append(os.Environ(), "HMI_RESOURCE_CACHE="+g.resourceDir())
		g.project = p
		live, err := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"root"}, Native: true})
		if err != nil {
			t.Fatal(err)
		}
		var stream bytes.Buffer
		stream.Write(p.Scene.Blob)
		for _, color := range []string{"#0000ff", "#ff0000"} {
			frame := live.frame(binding.Snapshot{CSS: map[string]string{"--local": color}}, []string{"*"})
			if len(frame.Values) != 2 || len(frame.Errors) > 0 {
				t.Fatal(frame)
			}
			for i, id := range p.Scene.IDs {
				value, e := strconv.Atoi(fmt.Sprint(frame.Values[id]))
				if e != nil {
					t.Fatal(e)
				}
				binary.Write(&stream, binary.LittleEndian, []uint32{uint32(i), 0, uint32(value)})
			}
		}
		cmd.Stdin = &stream
		log, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("%v %s", e, log)
		}
		t.Log(string(log))
	}
}
