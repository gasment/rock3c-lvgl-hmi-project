package scene

import (
	"slices"

	"rock3c_lvgl_hmi/backend/binding"
)

// Validate the already lowered editor tree using the native protocol compiler.
// Only Options is writable during encoding. Keep those writes out of the draft.
func CompileDraft(nodes []Node, doc binding.Document, actions map[string]Interaction, assets map[string]Asset) (*Program, error) {
	var copyTree func([]Node) []Node
	copyTree = func(src []Node) []Node {
		out := slices.Clone(src)
		for i := range out {
			out[i].Options = slices.Clone(out[i].Options)
			out[i].Children = copyTree(out[i].Children)
		}
		return out
	}
	return compileLayout(Layout{Version: 4, ScenePage: "root", Pages: map[string]struct{ Containers, Popups []Node }{"root": {Containers: copyTree(nodes)}}}, doc, actions, assets)
}
