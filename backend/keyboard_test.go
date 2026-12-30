package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/editor"
	"testing"
	"time"
)

func TestKeyboardPasswordPopup(t *testing.T) {
	g := testGateway(t)
	d := editor.Document{Version: 4, Children: []editor.Element{}, Popups: []editor.Element{
		{ID: "dialog", UID: "dialog", Type: "popup", YAML: "enterEffect: none\nexitEffect: fade\nexitDuration: 200", Children: []editor.Element{
			{ID: "secret", UID: "secret", Type: "textarea", YAML: "keyboard: {mode: password}\nplaceholder: Password\nexpose_password: true\non_change: {action: none}"},
			{ID: "normal", UID: "normal", Type: "textarea", YAML: "y: 80"},
			{ID: "time", UID: "time", Type: "textarea", YAML: "y: 110\ntext: {entity: panel.dark_end}\nkeyboard: {mode: number}"},
			{ID: "reset", UID: "reset", Type: "buttonmatrix", YAML: "y: 140\nreset_on_hide: true\nrows: [[{id: a, text: A, checkable: true, checked: true}, {id: b, text: B, checkable: true, checked: '[[[ return true; ]]]'}]]"},
			{ID: "keep", UID: "keep", Type: "buttonmatrix", YAML: "y: 240\nrows: [[{id: c, text: C, checkable: true, checked: true}]]"},
		}},
	}}
	raw, _ := json.Marshal(d)
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if file := os.Getenv("PASSWORD_SCENE"); file != "" {
		var out bytes.Buffer
		out.Write(p.Scene.Blob)
		for _, clock := range []string{"0700", "1630"} {
			for slot, id := range p.Scene.IDs {
				if p.EditorBindings[id-1].Target.Widget == "time" {
					binary.Write(&out, binary.LittleEndian, []uint32{uint32(slot), 5})
					out.WriteString(clock)
				} else if clock == "0700" {
					binary.Write(&out, binary.LittleEndian, []uint32{uint32(slot), 0, 1})
				}
			}
		}
		if err := os.WriteFile(file, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestKeyboardScene(t *testing.T) {
	g := testGateway(t)
	d := editor.Document{Version: 4, Keyboard: "height: 320\nenterDuration: 0\nexitDuration: 0\nstyles: {items: {container: {pressed: {background: '#247ade'}}}}", Children: []editor.Element{
		{ID: "first", UID: "first", Type: "textarea", YAML: `x: 20
y: 640
width: 300
height: 60
placeholder: type here
keyboard: {enter_key: next}
tap_action: {action: none}
hold_action: {action: none}
hold_trigger_time: 350
on_submit: {action: hide-keyboard}
styles:
  container: {default: {padding-top: 5px, padding-bottom: 9px}}
  text: {default: {color: '#112233'}, disabled: {align-self: end}}
  cursor: {focused: {border-color: '#247ade'}}
  placeholder: {default: {color: '#64748b'}}`},
		{ID: "second", UID: "second", Type: "textarea", YAML: `x: 380
y: 40
width: 280
height: 60
password: true
expose_password: true
styles: {text: {default: {align-self: start}, focused: {align-self: center}}}
keyboard: {mode: number}
on_change: {action: set-css-variable, variable: --wifi-password, scope: session, value: '[[[ return trigger.text; ]]]'}
on_submit: {action: none}`},
		{ID: "pad", UID: "pad", Type: "pinpad", YAML: `x: 720
y: 40
width: 300
height: 360
length: 4
password_id: test
styles:
  container: {padding: 10px}
  indicator: {filled: {background: '#247ade'}}
  items: {container: {pressed: {background: '#94a3b8'}}}
on_success:
  action:
    - {action: widget_disabled, target: first, value: '[[[ return true; ]]]'}
    - {action: widget_disabled, target: first, value: false}
    - {action: toast, message: '[[[ return "Connected"; ]]]', type: success, duration: 0}
    - {action: show-keyboard, target: first}
on_error: {action: none}`},
	}}
	build := func() (project, error) {
		raw, _ := json.Marshal(d)
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	p, err := build()
	if err != nil {
		t.Fatal(err)
	}
	if p.Scene.Handles["__hmi_keyboard"] != 4 || p.Actions["pad"].PIN != "test" || p.Actions["first"].Events["submit"] == nil {
		t.Fatal(p.Actions)
	}
	if file := os.Getenv("KEYBOARD_SCENE"); file != "" {
		if err = os.WriteFile(file, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if bin := os.Getenv("KEYBOARD_NATIVE"); bin != "" {
		a := account{Salt: "00112233445566778899aabbccddeeff"}
		a.Hash, _ = derivePIN("1234", a.Salt)
		if err := writeJSON(g.pinFile("test"), a); err != nil {
			t.Fatal(err)
		}
		g.mu.Lock()
		g.project = p
		g.mu.Unlock()
		host, child, err := actionSocket()
		if err != nil {
			t.Fatal(err)
		}
		defer child.Close()
		b, err := g.attachActions(host, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer g.detachActions(b)
		go g.serveActions(b)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "keyboard-ipc")
		cmd.ExtraFiles = []*os.File{child}
		cmd.Env = append(os.Environ(), "HMI_ACTION_FD=3")
		cmd.Stdin = bytes.NewReader(p.Scene.Blob)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		} else {
			t.Log(string(out))
		}
	}
	for _, y := range []string{"password: true\ntext: secret", "max_length: 999", "keyboard: {mode: pinyin}", "on_change: {action: unknown}", "keyboard: {auto_show: 1}"} {
		d.Children[0].YAML = y
		if _, err = build(); err == nil {
			t.Fatal(y)
		}
	}
	d.Children = d.Children[2:]
	p, err = build()
	if err != nil || len(p.Scene.Handles) != 1 {
		t.Fatal(err)
	}
	for _, y := range []string{"length: 3\npassword_id: test", "password_id: ../test", "password_id: test\npassword: 123456"} {
		d.Children[0].YAML = y
		if _, err = build(); err == nil {
			t.Fatal(y)
		}
	}
}
func TestKeyboardEvents(t *testing.T) {
	g := testGateway(t)
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
		{ID: "entry", UID: "a", Type: "textarea", YAML: `on_change: {action: set-css-variable, variable: --typed, scope: session, value: '[[[ return trigger.text; ]]]'}`},
		{ID: "pwd", UID: "b", Type: "textarea", YAML: `password: true
on_submit: {action: set-css-variable, variable: --secret, scope: session, value: '[[[ return trigger.text ?? "private"; ]]]'}`},
		{ID: "wifi", UID: "c", Type: "textarea", YAML: `keyboard: {mode: password}
expose_password: true
on_blur: {action: set-css-variable, variable: --blur, scope: session, value: '[[[ return trigger.text ?? "private"; ]]]'}
on_change: {action: set-css-variable, variable: --change, scope: session, value: '[[[ return trigger.text; ]]]'}
on_submit: {action: set-css-variable, variable: --wifi-password, scope: session, value: '[[[ return trigger.text; ]]]'}`},
	}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.project = p
	g.mu.Unlock()
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	b, err := g.attachActions(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer g.detachActions(b)
	go g.serveActions(b)
	for _, m := range []actionPacket{{20, 1, 1, 0}, {21, 2, 2, 0}, {20, 3, 3, 0}, {21, 3, 4, 0}, {19, 3, 5, 0}} {
		var buf bytes.Buffer
		binary.Write(&buf, binary.LittleEndian, m)
		buf.WriteString("sample")
		if _, err := child.Write(buf.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	awaitAutomation(t, func() bool {
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		return b.runtime.values["--typed"] == "sample" && b.runtime.values["--secret"] == "private" &&
			b.runtime.values["--change"] == "sample" && b.runtime.values["--wifi-password"] == "sample" && b.runtime.values["--blur"] == "private"
	})
}
func TestKeyboardPIN(t *testing.T) {
	g := testGateway(t)
	a := account{Salt: "00112233445566778899aabbccddeeff"}
	a.Hash, _ = derivePIN("0123", a.Salt)
	if err := writeJSON(filepath.Join(g.data, "pins", "admin.json"), a); err != nil {
		t.Fatal(err)
	}
	if !g.verifyPIN("admin", "0123", 4) || g.verifyPIN("admin", "0123", 5) || g.verifyPIN("other", "0123", 4) {
		t.Fatal("verification")
	}
	for i := 0; i < 5; i++ {
		if g.verifyPIN("admin", "9999", 4) {
			t.Fatal("invalid")
		}
	}
	if g.verifyPIN("admin", "0123", 4) || time.Until(g.pins.blocked["admin"]) < 20*time.Second {
		t.Fatal("throttle")
	}
}
