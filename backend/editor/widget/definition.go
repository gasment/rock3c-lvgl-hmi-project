// Package widget defines the editor catalog shared by all control packages.
package widget

import (
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
)

type Definition struct {
	Scrollbar   bool `json:"scrollbar,omitempty"`
	GlobalPopup bool `json:"global_popup,omitempty"`
	// Prepare lowers author fields into an existing native widget contract.
	Prepare    func(map[string]any, string) error `json:"-"`
	Initial    map[string]any                     `json:"initial,omitempty"`
	Type       string                             `json:"type"`
	Label      string                             `json:"label"`
	Children   bool                               `json:"children"`
	Widget     string                             `json:"widget"`
	Prefix     string                             `json:"prefix"`
	Root       Defaults                           `json:"root"`
	Nested     Defaults                           `json:"nested"`
	Fields     []Field                            `json:"fields,omitempty"`
	Structures []Structure                        `json:"structures,omitempty"`
	Parts      []Part                             `json:"parts,omitempty"`
	TextStyles []string                           `json:"text_styles,omitempty"`

	StyleGroup  string   `json:"style_group,omitempty"`
	GroupStyles []string `json:"group_styles,omitempty"`
	Preview     string   `json:"preview,omitempty"`
}

// Defaults are applied only when creating a node. Saved YAML owns all values.
type Defaults struct {
	X      int               `json:"x"`
	Y      int               `json:"y"`
	Width  int               `json:"width"`
	Height int               `json:"height"`
	Style  map[string]string `json:"style,omitempty"`
}

// Property is both the YAML key and the native binding destination.
type Field struct {
	Resolve  func(map[string]any) (any, bool) `json:"-"`
	Initial  string                           `json:"initial,omitempty"`
	Choices  []string                         `json:"choices,omitempty"`
	Property string                           `json:"property"`
	Label    string                           `json:"label"`
}

// Structure declares a non-scalar YAML field. Default and Schema are sent to
// the browser; Compile stays in Go and validates the authored value.
type Structure struct {
	Property string              `json:"property"`
	Label    string              `json:"label"`
	Editor   string              `json:"editor"`
	Default  any                 `json:"default,omitempty"`
	Schema   any                 `json:"schema,omitempty"`
	Compile  func(Context) error `json:"-"`
}

// Part declares a native style part and the states the editor may expose.
type Part struct {
	Native string   `json:"native,omitempty"`
	Layout bool     `json:"layout,omitempty"`
	Name   string   `json:"name"`
	Label  string   `json:"label"`
	States []string `json:"states"`
}

// ButtonAction is one compiled action scope for an indexed key. The original
// author action data is retained for the gateway compiler, which performs the
// actual template and action-list validation. Index, Row and Column are zero
// based; Item is the local YAML key ID.
type ButtonAction struct {
	ItemsPath string
	Item      string
	Index     int
	Row       int
	Column    int
	Config    map[string]any
}

// NodeExtension lets a control package attach its typed scene payload without
// making the editor switch on a concrete control type.
type NodeExtension interface {
	Extend(*scene.Node)
}

// RowStyle identifies a declaration shared by generated collection slots.
// Only expressions referencing row locals need per-item routes.
type RowStyle struct {
	Path  string
	Value any
}

// Context is the narrow editor surface exposed to structure compilers. It is
// implemented by the editor; control packages never import the editor.
type Context interface {
	WidgetID() string
	WidgetKind() string
	Entity() string
	Config() map[string]any
	TextSource(value any) (binding.Source, error)
	Source(typ string, value any) (binding.Source, error)
	BindItem(item, property string, source binding.Source) error
	BindAnimation(item string, config map[string]any) error
	SetExtension(NodeExtension)
	AddLabel(part string, text any, styles any) error
	AddButtonAction(ButtonAction)
	RegisterActions()
	AddItemStyle(item, part, state string, raw any) error
}
