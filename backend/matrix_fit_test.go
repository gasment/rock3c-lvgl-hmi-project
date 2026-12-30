package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"rock3c_lvgl_hmi/backend/editor"
	"testing"
)

func TestMatrixFit(t *testing.T) {
	g := testGateway(t)
	const both = "fitWidth: true\nfitHeight: true\n"
	node := func(id, kind, y string, children ...editor.Element) editor.Element {
		return editor.Element{UID: id, ID: id, Type: kind, YAML: y, Children: children}
	}
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
		node("matrixFit", "buttonmatrix", both+`styles:
  container: {padding: 5px, row-gap: 6px, column-gap: 4px}
  items:
    layout: {display: grid, grid-template-columns: 40px, grid-template-rows: 30px 20px, row-gap: 2px}
    container: {default: {padding: 3px 5px}}
rows:
  - - {id: a, text: A, text2: B}
    - {id: b, text: C, width: 2}
  - - {id: c, text: D}
`),
		node("matrixHeight", "buttonmatrix", "width: 230\nfitHeight: true\nrows: [[{id: a, text: Hello}]]"),
		node("matrixWidth", "buttonmatrix", "height: 88\nfitWidth: true\nrows: [[{id: a, text: {entity: panel.runtime}}]]"),
		node("matrixFlex", "buttonmatrix", both+"styles: {items: {layout: {display: flex}}}\nrows: [[{id: a, text: Test}]]"),
		node("caption", "label", both+"text: Hello"),
		node("absoluteFit", "blank", both+"style: {padding: 5px}", node("childFit", "blank", "x: 12\ny: 7\nwidth: 60\nheight: 40")),
		node("gridFit", "blank", both+"layoutMode: grid\nlayout: {columns: 1}", node("gridChild", "blank", "width: 60\nheight: 40")),
		node("flexFit", "blank", both+"layoutMode: flex", node("flexChild", "blank", "width: 60\nheight: 40")),
	}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.IDs) != 1 {
		t.Fatal(p.Scene.IDs)
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	for _, v := range []string{"A", "A much longer value", "A"} {
		binary.Write(&out, binary.LittleEndian, []uint32{0, uint32(len(v) + 1)})
		out.WriteString(v)
	}
	if path := os.Getenv("MATRIX_FIT"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
