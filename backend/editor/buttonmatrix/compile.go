package buttonmatrix

import (
	"fmt"
	"regexp"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"strconv"
	"strings"
	"unicode/utf8"

	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

var keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,96}$`)

var keyFields = map[string]bool{
	"image": true, "line": true, "content": true, "layout_item": true, "styles": true,
	"id": true, "width": true, "hidden": true, "disabled": true,
	"checkable": true, "checked": true, "click_trig": true, "no_repeat": true,
	"popover": true, "recolor": true, "tap_action": true, "hold_action": true,
	"value_changed_action": true, "hold_trigger_time": true, "action_mode": true,
}

var actionFields = []string{"tap_action", "hold_action", "value_changed_action"}

type keyRef struct {
	row, column, index int
	id                 string
	raw                map[string]any
}

type matrixExtension struct {
	matrix *scene.ButtonMatrix
}

func (e matrixExtension) Extend(n *scene.Node) { n.ButtonMatrix = e.matrix }

// The matrix viewport owns vertical overflow. Consume it before the generic
// container parser, which only accepts overflow axes on parent widgets.
func prepareViewport(c map[string]any, _ string) error {
	delete(c, "_matrix_scroll")
	if v, ok := c["overflow_y"]; ok {
		if v != "auto" && v != "scroll" && v != "hidden" {
			return fmt.Errorf("overflow_y 仅支持 auto、scroll、hidden")
		}
		c["_matrix_scroll"] = v
		delete(c, "overflow_y")
	}
	return nil
}

// Compile builds the shared native scene for matrices and standalone buttons.
func Compile(ctx widget.Context) error {
	return CompileRows(ctx, "", 0)
}

// CompileRows also records the validated list source for dynamic key actions.
func CompileRows(ctx widget.Context, path string, visibleRows int) error {
	cfg := ctx.Config()
	if _, err := content(cfg["content"], scene.KeyImage{Width: 32, Height: 32, Gap: 4, Align: 1, Justify: 1}); err != nil {
		return err
	}
	rows, err := parseRows(cfg["rows"])
	if err != nil {
		return err
	}
	keys, ids, err := collectKeys(rows)
	if err != nil {
		return err
	}
	oneChecked, err := optionalBool(cfg, "one_checked")
	if err != nil {
		return err
	}
	reset, err := optionalBool(cfg, "reset_on_hide")
	if err != nil {
		return err
	}
	optimistic, err := widget.OptimisticSelection(cfg)
	if err != nil {
		return err
	}
	timeout := 3000
	if v, exists := cfg["sync_timeout"]; exists {
		timeout, _ = v.(int)
		if timeout < 1 || timeout > 600000 {
			return fmt.Errorf("sync_timeout 需要 1～600000 毫秒的整数")
		}
	}
	indicator, err := checkedTransition(cfg["transition"], oneChecked)
	if err != nil {
		return err
	}
	selected, _, _, err := keyReference(ctx, cfg, "selected_button", ids)
	if err != nil {
		return err
	}
	groupPresent, groupDynamic, groupIndex, err := checkedReference(ctx, cfg, ids, oneChecked, keys)
	if err != nil {
		return err
	}
	ext := &scene.ButtonMatrix{
		Dynamic:                 path != "",
		VisibleRows:             visibleRows,
		Indicator:               indicator,
		OneChecked:              oneChecked,
		ResetOnHide:             reset,
		CheckedButtonControlled: groupDynamic,
		Selected:                selected,
		Rows:                    make([]int, len(rows)),
		Keys:                    make([]scene.ButtonMatrixKey, 0, len(keys)),
	}
	for r, row := range rows {
		ext.Rows[r] = len(row)
	}
	if err := compileTracks(cfg, ext); err != nil {
		return err
	}
	if ext.RowHeight > 0 || len(ext.RowHeights) > 0 || ext.Dynamic {
		switch cfg["_matrix_scroll"] {
		case "hidden":
			ext.ScrollY = 0
		case "scroll":
			ext.ScrollY = 3
		default:
			ext.ScrollY = 2
		}
	}
	totalText := 0
	for _, ref := range keys {
		key, textBytes, err := compileKey(ctx, ref, oneChecked, groupPresent, groupDynamic, groupIndex)
		if err != nil {
			return err
		}
		if optimistic && key.Controlled&scene.ButtonMatrixControlledChecked != 0 {
			ext.SyncTimeout = timeout
			if _, explicit := ref.raw["checkable"]; !explicit {
				key.Ctrl |= scene.ButtonMatrixCheckable
			}
			// A native value_changed action must see the same target as tap.
			if key.Ctrl&scene.ButtonMatrixCheckable != 0 || key.Controlled&scene.ButtonMatrixControlledCheckable != 0 {
				key.Ctrl |= scene.ButtonMatrixClickTrig | scene.ButtonMatrixNoRepeat
			}
		}
		if ext.ScrollY != 0 {
			// A pointer press may become a scroll. Defer VALUE_CHANGED to release.
			key.Ctrl |= scene.ButtonMatrixClickTrig | scene.ButtonMatrixNoRepeat
		}
		totalText += textBytes
		if totalText > maxTotalText {
			return fmt.Errorf("矩阵文字合计超过 %d 字节", maxTotalText)
		}
		ext.Keys = append(ext.Keys, key)
	}
	if err := compileContentLayout(cfg, keys, ext); err != nil {
		return fmt.Errorf("styles.items.layout: %w", err)
	}
	if hasAnyActions(cfg, keys) {
		for _, ref := range keys {
			effective := mergeActionConfig(cfg, ref.raw)
			if _, native := effective["value_changed_action"]; native {
				if _, ok := effective["tap_action"]; ok {
					return actionConflict(ref)
				}
				if _, ok := effective["hold_action"]; ok {
					return actionConflict(ref)
				}
			}
			ctx.AddButtonAction(widget.ButtonAction{
				Item: ref.id, Index: ref.index, Row: ref.row, Column: ref.column,
				Config: effective, ItemsPath: path,
			})
		}
		ctx.RegisterActions()
	}
	ctx.SetExtension(matrixExtension{matrix: ext})
	return compileKeyStyles(ctx, keys, ext)
}

func actionConflict(ref keyRef) error {
	return fmt.Errorf("第 %d 行按键 %q 的原生 VALUE_CHANGED 与点击/长按动作冲突，可用 {action: none} 屏蔽继承",
		ref.row+1, ref.id)
}

func parseRows(raw any) ([][]map[string]any, error) {
	rows, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("rows 必填且需要二维数组")
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("rows 至少需要一行")
	}
	if len(rows) > maxRows {
		return nil, fmt.Errorf("rows 最多 %d 行", maxRows)
	}
	out := make([][]map[string]any, 0, len(rows))
	count := 0
	for r, rawRow := range rows {
		row, ok := rawRow.([]any)
		if !ok {
			return nil, fmt.Errorf("第 %d 行需要按键数组", r+1)
		}
		if len(row) == 0 {
			return nil, fmt.Errorf("第 %d 行至少需要一个按键", r+1)
		}
		keys := make([]map[string]any, 0, len(row))
		for c, rawKey := range row {
			key, ok := rawKey.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("第 %d 行第 %d 键需要对象", r+1, c+1)
			}
			keys = append(keys, key)
		}
		count += len(keys)
		if count > maxKeys {
			return nil, fmt.Errorf("矩阵最多 %d 个按键", maxKeys)
		}
		out = append(out, keys)
	}
	return out, nil
}

func collectKeys(rows [][]map[string]any) ([]keyRef, map[string]int, error) {
	var keys []keyRef
	ids := map[string]int{}
	index := 0
	for r, row := range rows {
		for c, raw := range row {
			rawID, ok := raw["id"]
			if !ok {
				return nil, nil, fmt.Errorf("第 %d 行第 %d 键缺少 id", r+1, c+1)
			}
			id, ok := rawID.(string)
			if !ok || !keyIDPattern.MatchString(id) {
				return nil, nil, fmt.Errorf("第 %d 行第 %d 键的 id 无效", r+1, c+1)
			}
			if _, dup := ids[id]; dup {
				return nil, nil, fmt.Errorf("按键 ID %q 重复", id)
			}
			ids[id] = index
			keys = append(keys, keyRef{row: r, column: c, index: index, id: id, raw: raw})
			index++
		}
	}
	return keys, ids, nil
}

func optionalBool(m map[string]any, name string) (bool, error) {
	v, ok := m[name]
	if !ok {
		return false, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s 需要布尔值", name)
	}
	return b, nil
}

func isDynamic(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		return true
	case string:
		t := strings.TrimSpace(x)
		return strings.HasPrefix(t, "[[[") || strings.HasPrefix(t, "var(")
	}
	return false
}

func keyReference(ctx widget.Context, cfg map[string]any, name string, ids map[string]int) (int, bool, bool, error) {
	raw, present := cfg[name]
	if !present {
		return -1, false, false, nil
	}
	switch x := raw.(type) {
	case string:
		if isDynamic(x) {
			if _, err := ctx.Source("string", x); err != nil {
				return -1, true, true, fmt.Errorf("%s: %w", name, err)
			}
			return -1, true, true, nil
		}
		if x == "" {
			return -1, true, false, nil
		}
		index, ok := ids[x]
		if !ok {
			return -1, true, false, fmt.Errorf("%s 引用了不存在的按键 %q", name, x)
		}
		return index, true, false, nil
	case map[string]any:
		if _, err := ctx.Source("string", x); err != nil {
			return -1, true, true, fmt.Errorf("%s: %w", name, err)
		}
		return -1, true, true, nil
	default:
		return -1, true, false, fmt.Errorf("%s 需要按键 ID 或字符串绑定源", name)
	}
}

func checkedReference(ctx widget.Context, cfg map[string]any, ids map[string]int, oneChecked bool, keys []keyRef) (bool, bool, int, error) {
	_, present := cfg["checked_button"]
	if present {
		if !oneChecked {
			return false, false, -1, fmt.Errorf("checked_button 仅在 one_checked 为 true 时可用")
		}
		for _, key := range keys {
			if _, ok := key.raw["checked"]; ok {
				return false, false, -1, fmt.Errorf("第 %d 行按键 %q 声明了 checked，不能与 checked_button 同时使用", key.row+1, key.id)
			}
		}
		index, _, dynamic, err := keyReference(ctx, cfg, "checked_button", ids)
		if err != nil {
			return false, false, -1, err
		}
		return true, dynamic, index, nil
	}
	if !oneChecked {
		return false, false, -1, nil
	}
	count := 0
	for _, key := range keys {
		v, ok := key.raw["checked"]
		if !ok {
			continue
		}
		if isDynamic(v) {
			return false, false, -1, fmt.Errorf("第 %d 行按键 %q 的 checked 在单选模式下只能写静态初值", key.row+1, key.id)
		}
		b, ok := v.(bool)
		if !ok {
			return false, false, -1, fmt.Errorf("第 %d 行按键 %q 的 checked 需要布尔值", key.row+1, key.id)
		}
		if b {
			count++
		}
	}
	if count > 1 {
		return false, false, -1, fmt.Errorf("one_checked 为 true 时最多只能有一个按键初始 checked")
	}
	return false, false, -1, nil
}

func compileKey(ctx widget.Context, ref keyRef, oneChecked, groupPresent, groupDynamic bool, groupIndex int) (scene.ButtonMatrixKey, int, error) {
	key := scene.ButtonMatrixKey{ID: ref.id, Text: "", Width: defaultWidth}
	prefix := fmt.Errorf("第 %d 行按键 %q", ref.row+1, ref.id)
	for name := range ref.raw {
		if !keyFields[name] && !matrixtext.IsText(name) {
			return key, 0, fmt.Errorf("%w 不支持字段 %s", prefix, name)
		}
	}
	if raw, has := ref.raw["line"]; has {
		line, err := compileLine(ctx, ref.id, raw)
		if err != nil {
			return key, 0, fmt.Errorf("%w line: %v", prefix, err)
		}
		key.Line = line
	}
	rawText, ok := ref.raw["text"]
	if _, has := ref.raw["image"]; has {
		img, err := compileImage(ctx, ref)
		if err != nil {
			return key, 0, fmt.Errorf("%w image: %v", prefix, err)
		}
		key.Image = img
		if !ok || rawText == "" {
			rawText = " "
			ok = true
		}
	} else if _, has := ref.raw["content"]; has {
		return key, 0, fmt.Errorf("%w content 需要 image", prefix)
	}
	if !ok || (key.Line != nil && rawText == "") {
		if key.Line == nil && !matrixtext.HasExtra(ref.raw) {
			return key, 0, fmt.Errorf("%w 缺少 text", prefix)
		}
		rawText = " "
	}
	textBytes := 0
	for i, name := range scene.MatrixTextNames {
		raw, has := ref.raw[name]
		if i == 0 {
			raw = rawText
		} else if !has {
			continue
		}
		s, dynamic, err := classifyText(raw)
		if err != nil {
			return key, 0, fmt.Errorf("%w %s: %v", prefix, name, err)
		}
		if dynamic {
			if err := bindItem(ctx, ref, name, "string", raw); err != nil {
				return key, 0, err
			}
			key.Controlled |= scene.MatrixTextControls[i]
			s = " "
		}
		if err := validateText(s); err != nil {
			return key, 0, fmt.Errorf("%w %s: %v", prefix, name, err)
		}
		if i == 0 {
			key.Text = s
		} else {
			key.Extra[i-1] = s
		}
		textBytes += len(s)
	}
	if rawWidth, ok := ref.raw["width"]; ok {
		if isDynamic(rawWidth) {
			if err := bindItem(ctx, ref, "width", "int", rawWidth); err != nil {
				return key, 0, err
			}
			key.Controlled |= scene.ButtonMatrixControlledWidth
		} else {
			width, err := staticWidth(rawWidth)
			if err != nil {
				return key, 0, fmt.Errorf("%w 的 width: %v", prefix, err)
			}
			key.Width = width
		}
	}
	for _, field := range []struct {
		name, bit string
	}{
		{"hidden", "hidden"}, {"disabled", "disabled"}, {"checkable", "checkable"},
	} {
		raw, present := ref.raw[field.name]
		if !present {
			continue
		}
		if isDynamic(raw) {
			if err := bindItem(ctx, ref, field.name, "bool", raw); err != nil {
				return key, 0, err
			}
			key.Controlled |= controlledBit(field.name)
			continue
		}
		b, ok := raw.(bool)
		if !ok {
			return key, 0, fmt.Errorf("%w 的 %s 需要布尔值", prefix, field.name)
		}
		if b {
			key.Ctrl |= ctrlBit(field.name)
		}
	}
	if groupPresent {
		if groupDynamic {
			key.Controlled |= scene.ButtonMatrixControlledChecked
		} else if ref.index == groupIndex {
			key.Ctrl |= scene.ButtonMatrixChecked
		}
	} else if rawChecked, ok := ref.raw["checked"]; ok {
		if isDynamic(rawChecked) {
			if oneChecked {
				return key, 0, fmt.Errorf("%w 的 checked 在单选模式下只能写静态初值", prefix)
			}
			if err := bindItem(ctx, ref, "checked", "bool", rawChecked); err != nil {
				return key, 0, err
			}
			key.Controlled |= scene.ButtonMatrixControlledChecked
		} else {
			b, ok := rawChecked.(bool)
			if !ok {
				return key, 0, fmt.Errorf("%w 的 checked 需要布尔值", prefix)
			}
			if b {
				key.Ctrl |= scene.ButtonMatrixChecked
			}
		}
	}
	for _, field := range []struct {
		name, bit string
	}{
		{"click_trig", "click_trig"}, {"no_repeat", "no_repeat"},
		{"popover", "popover"}, {"recolor", "recolor"},
	} {
		raw, present := ref.raw[field.name]
		if !present {
			continue
		}
		if isDynamic(raw) {
			return key, 0, fmt.Errorf("%w 的 %s 只能写静态布尔值", prefix, field.name)
		}
		b, ok := raw.(bool)
		if !ok {
			return key, 0, fmt.Errorf("%w 的 %s 需要布尔值", prefix, field.name)
		}
		if b {
			key.Ctrl |= ctrlBit(field.name)
		}
	}
	return key, textBytes, nil
}

func ctrlBit(name string) uint32 {
	switch name {
	case "hidden":
		return scene.ButtonMatrixHidden
	case "disabled":
		return scene.ButtonMatrixDisabled
	case "checkable":
		return scene.ButtonMatrixCheckable
	case "click_trig":
		return scene.ButtonMatrixClickTrig
	case "no_repeat":
		return scene.ButtonMatrixNoRepeat
	case "popover":
		return scene.ButtonMatrixPopover
	case "recolor":
		return scene.ButtonMatrixRecolor
	}
	return 0
}

func controlledBit(name string) uint32 {
	switch name {
	case "hidden":
		return scene.ButtonMatrixControlledHidden
	case "disabled":
		return scene.ButtonMatrixControlledDisabled
	case "checkable":
		return scene.ButtonMatrixControlledCheckable
	}
	return 0
}

func bindItem(ctx widget.Context, ref keyRef, property, typ string, value any) error {
	var src binding.Source
	var err error
	if matrixtext.IsText(property) {
		src, err = ctx.TextSource(value)
	} else {
		src, err = ctx.Source(typ, value)
	}
	if err != nil {
		return fmt.Errorf("第 %d 行按键 %q 的 %s: %w", ref.row+1, ref.id, property, err)
	}
	if err := ctx.BindItem(ref.id, property, src); err != nil {
		return fmt.Errorf("第 %d 行按键 %q 的 %s: %w", ref.row+1, ref.id, property, err)
	}
	return nil
}

func classifyText(v any) (string, bool, error) {
	switch x := v.(type) {
	case map[string]any:
		return "", true, nil
	case string:
		t := strings.TrimSpace(x)
		if strings.HasPrefix(t, "[[[") || strings.HasPrefix(t, "var(") {
			return "", true, nil
		}
		return x, false, nil
	case bool:
		return strconv.FormatBool(x), false, nil
	case int:
		return strconv.Itoa(x), false, nil
	case int64:
		return strconv.FormatInt(x, 10), false, nil
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64), false, nil
	default:
		return "", false, fmt.Errorf("需要字符串、数值、布尔或字符串绑定源")
	}
}

func validateText(text string) error {
	if text == "" {
		return fmt.Errorf("文字不能为空；需要空白键时使用一个空格")
	}
	if text == "\n" {
		return fmt.Errorf("文字不能是单独一个换行符")
	}
	if strings.ContainsRune(text, 0) {
		return fmt.Errorf("文字不能包含 NUL")
	}
	if !utf8.ValidString(text) {
		return fmt.Errorf("文字需要合法 UTF-8")
	}
	if len(text) > maxTextBytes {
		return fmt.Errorf("文字超过 %d 字节", maxTextBytes)
	}
	return nil
}

func staticWidth(v any) (int, error) {
	var n int
	switch x := v.(type) {
	case int:
		n = x
	case int64:
		n = int(x)
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0, fmt.Errorf("需要 %d 至 %d 的整数", minWidth, maxWidth)
		}
		n = parsed
	default:
		return 0, fmt.Errorf("需要 %d 至 %d 的整数", minWidth, maxWidth)
	}
	if n < minWidth || n > maxWidth {
		return 0, fmt.Errorf("需要 %d 至 %d 的整数", minWidth, maxWidth)
	}
	return n, nil
}

func hasAnyActions(cfg map[string]any, keys []keyRef) bool {
	for _, name := range actionFields {
		if _, ok := cfg[name]; ok {
			return true
		}
	}
	for _, ref := range keys {
		for _, name := range actionFields {
			if _, ok := ref.raw[name]; ok {
				return true
			}
		}
	}
	return false
}

func mergeActionConfig(cfg, key map[string]any) map[string]any {
	out := map[string]any{}
	for _, name := range actionFields {
		if v, ok := key[name]; ok {
			if !suppressedAction(v) {
				out[name] = v
			}
			continue
		}
		if v, ok := cfg[name]; ok && !suppressedAction(v) {
			out[name] = v
		}
	}
	for _, name := range []string{"hold_trigger_time", "action_mode"} {
		if v, ok := key[name]; ok && v != nil {
			out[name] = v
		} else if v, ok := cfg[name]; ok {
			out[name] = v
		}
	}
	if v, ok := cfg["entity"]; ok {
		out["entity"] = v
	}
	if v, ok := cfg["variables"]; ok {
		out["variables"] = v
	}
	return out
}

func suppressedAction(v any) bool {
	if v == nil {
		return true
	}
	return isNoneAction(v)
}

func isNoneAction(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		name, _ := x["action"].(string)
		return strings.ReplaceAll(name, "_", "-") == "none"
	case []any:
		return len(x) == 1 && isNoneAction(x[0])
	}
	return false
}
