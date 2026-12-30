package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"testing"
)

func TestVerticalGeometry(t *testing.T) {
	path := os.Getenv("HMI_VERTICAL_TEST")
	if path == "" {
		t.Skip("requires FreeType native test")
	}
	g, dir := resourceTestGateway(t)
	for _, name := range []string{"HarmonyOS_Sans_SC_Bold.ttf", "HarmonyOS_Sans_SC_Regular.ttf", "mdi.ttf"} {
		data, err := os.ReadFile("testdata/private/font/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(dir+"/"+name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("../tests/vertical.json")
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "vertical")
	cmd.Env = append(os.Environ(), "HMI_RESOURCE_CACHE="+g.resourceDir())
	if len(p.Scene.IDs) != 1 {
		t.Fatal(p.Scene.IDs)
	}
	stream := bytes.NewBuffer(p.Scene.Blob)
	for _, text := range []string{"Pwrby LVGL", "A\nB", "A"} {
		binary.Write(stream, binary.LittleEndian, []uint32{0, uint32(len(text)+1)})
		stream.WriteString(text)
	}
	cmd.Stdin = stream
	log, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, log)
	}
	t.Log(string(log))
}
