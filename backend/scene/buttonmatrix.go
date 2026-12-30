package scene

import "rock3c_lvgl_hmi/backend/internal/matrixtext"

// ButtonMatrix is the typed scene payload for one native lv_buttonmatrix.
// Keys are row-major; newline separators are not keys and do not consume an
// index. The extension is compiled to SCN4 by CompileResources.
type Indicator struct {
	Effects  int `json:"effects"` // move=1, fade=2, scale=4
	Duration int `json:"duration"`
	Easing   int `json:"easing"`
	Scale    int `json:"scale"` // thousandths
}

// Slot zero is the image. Text slots keep their indices, followed by the optional line.
var MatrixTextNames = matrixtext.Names

const MatrixTextCount = len(MatrixTextNames)
const MatrixLineSlot = 1 + MatrixTextCount
const MatrixSlots = MatrixLineSlot + 1

var MatrixTextControls = [MatrixTextCount]uint32{ButtonMatrixControlledText, ButtonMatrixControlledText2, ButtonMatrixControlledText3, ButtonMatrixControlledText4}

func (k *ButtonMatrixKey) HasSlot(slot int) bool {
	if slot == MatrixLineSlot {
		return k.Line != nil
	}
	if slot == 0 {
		return k.Image != nil
	}
	if slot == 1 {
		return k.Text != " " || k.Controlled&ButtonMatrixControlledText != 0
	}
	return k.Extra[slot-2] != ""
}

// ContentLayout describes a virtual layout without creating child objects.
// Direction: row, column, row-reverse, column-reverse, grid.
// Alignment: start, center, end, space-between, space-around, space-evenly.
type ContentLayout struct {
	Direction int      `json:"direction"`
	Wrap      bool     `json:"wrap"`
	Gap       [2]int   `json:"gap"`
	Align     [3]int   `json:"align"`
	Tracks    [2][]int `json:"tracks"`
}

type ContentSlot struct {
	Margin [4]int `json:"margin"`
	Offset [2]int `json:"offset"`
	Cross  int    `json:"cross,omitempty"` // Flex align-self plus one, zero inherits.
	// Zero-based grid coordinates, spans, and alignment on both axes.
	Start [2]int `json:"start"`
	Span  [2]int `json:"span"`
	Align [2]int `json:"align"`
}

type ButtonMatrix struct {
	RowHeight               int               `json:"row_height,omitempty"`
	RowHeights              []int             `json:"row_heights,omitempty"`
	ColumnWidths            []int             `json:"column_widths,omitempty"` // Positive px, negative fr, in key order.
	VisibleRows             int               `json:"max_rows,omitempty"`
	ScrollY                 int               `json:"scroll_y,omitempty"`
	Dynamic                 bool              `json:"dynamic,omitempty"`
	Layout                  *ContentLayout    `json:"layout,omitempty"`
	Indicator               *Indicator        `json:"indicator,omitempty"`
	OneChecked              bool              `json:"one_checked"`
	ResetOnHide             bool              `json:"reset_on_hide,omitempty"`
	SyncTimeout             int               `json:"sync_timeout,omitempty"` // Zero keeps binding-only selection.
	CheckedButtonControlled bool              `json:"checked_button_controlled,omitempty"`
	Selected                int               `json:"selected"`
	Rows                    []int             `json:"rows"`
	Keys                    []ButtonMatrixKey `json:"keys"`
}

type ButtonMatrixKey struct {
	Line       *KeyLine                    `json:"line,omitempty"`
	Padding    [4]int                      `json:"padding"`
	PadMask    int                         `json:"padMask,omitempty"`
	Slots      [MatrixSlots]ContentSlot    `json:"slots"`
	Extra      [MatrixTextCount - 1]string `json:"extraTexts"`
	Before     [MatrixSlots]int            `json:"before"` // Stable insertion distance relative to previous slots.
	Image      *KeyImage                   `json:"image,omitempty"`
	ID         string                      `json:"id"`
	Text       string                      `json:"text"`
	Width      int                         `json:"width"`
	Ctrl       uint32                      `json:"ctrl"`
	Controlled uint32                      `json:"controlled,omitempty"`
}

// Zero width/height use the largest positive coordinate. A zero point count
// denotes a straight divider, with its cross size determined by stroke-width.
type KeyLine struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	Count  int `json:"count"`
}

type KeyImage struct {
	Width   int `json:"width"`
	Height  int `json:"height"`
	Fit     int `json:"fit"`
	Layout  int `json:"layout"`
	Gap     int `json:"gap"`
	Align   int `json:"align"`
	Justify int `json:"justify"`
}

// PartStyle carries inline declarations for a native style part. The editor
// produces these from YAML fields such as rows[].styles.container.pressed. CSS conversion
// and validation remain the responsibility of csslv.
type PartStyle struct {
	Item  string `json:"item,omitempty"`
	Part  string `json:"part"`
	State string `json:"state"`
	Style string `json:"style"`
}

// Wire control flags. They are intentionally independent of LVGL's enum
// values; buttonmatrix.c maps them to the LVGL 9.6 control bits.
const (
	ButtonMatrixHidden uint32 = 1 << iota
	ButtonMatrixDisabled
	ButtonMatrixCheckable
	ButtonMatrixChecked
	ButtonMatrixClickTrig
	ButtonMatrixNoRepeat
	ButtonMatrixPopover
	ButtonMatrixRecolor
)

// Wire flags describing which key properties have dynamic binding sources.
const (
	ButtonMatrixControlledText uint32 = 1 << iota
	ButtonMatrixControlledWidth
	ButtonMatrixControlledHidden
	ButtonMatrixControlledDisabled
	ButtonMatrixControlledCheckable
	ButtonMatrixControlledChecked
	ButtonMatrixControlledText2
	ButtonMatrixControlledText3
	ButtonMatrixControlledText4
)

// Per-key action masks. They are separate from the node-level Interaction
// mask because a matrix can host several keys with different action entries.
const (
	ButtonMatrixTap uint32 = 1 << iota
	ButtonMatrixHold
	ButtonMatrixValueChanged
)

// ButtonInteraction describes the compiled project gesture or native event
// subscriptions for one local key.
type ButtonInteraction struct {
	ID     string
	Mask   int
	HoldMS int
}
