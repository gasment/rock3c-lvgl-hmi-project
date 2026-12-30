// Package binding compiles display expressions independently of LVGL and HTTP.
package binding

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"rock3c_lvgl_hmi/backend/csslv"
)

const Version = 1

type Entity struct {
	ID         string         `json:"entity_id"`
	State      any            `json:"state"`
	Attributes map[string]any `json:"attributes"`
	Changed    string         `json:"last_changed"`
	Updated    string         `json:"last_updated"`
	Available  bool           `json:"available"`
}

type Snapshot struct {
	collections *collectionCache
	CSS         map[string]string
	States      map[string]Entity
	Theme       map[string]any
}

type Anchor struct {
	Page     string `json:"page"`
	Widget   string `json:"widget"`
	Property string `json:"property"`
	Item     string `json:"item,omitempty"`
	Part     string `json:"part,omitempty"`
	State    string `json:"state,omitempty"`
}

// RowBinding selects a slot from a collection. Missing slots bypass JS.
type RowBinding struct {
	Path  string `json:"path"`
	Index int    `json:"index"`
	Empty any    `json:"empty"`
}

type Source struct {
	Row *RowBinding `json:"row,omitempty"`
	// An optional projection converts a scalar to a native string slot. A
	// template can also consume a numeric sibling or its eligible message count.
	Projection      string         `json:"projection,omitempty"`
	Input           string         `json:"input,omitempty"`
	CarouselInput   bool           `json:"carousel_input,omitempty"`
	InputItem       string         `json:"input_item,omitempty"`
	InputVariable   string         `json:"input_variable,omitempty"`
	Scale           int            `json:"scale,omitempty"` // fixed-point integer output for numeric routes
	Style           *csslv.Dynamic `json:"-"`
	Mode            string         `json:"mode"`
	Entity          string         `json:"entity,omitempty"`
	EntityVariables map[string]any `json:"entity_variables,omitempty"`
	Path            string         `json:"path,omitempty"`
	Source          string         `json:"source,omitempty"`
	Value           any            `json:"value,omitempty"`
	Variables       map[string]any `json:"variables,omitempty"`
	Config          map[string]any `json:"config,omitempty"`
	Type            string         `json:"type"`
	Fallback        any            `json:"fallback,omitempty"`
}
type Definition struct {
	ID     uint32 `json:"id"`
	Target Anchor `json:"target"`
	Source
}
type Computed struct {
	ID string `json:"id"`
	Source
}
type Document struct {
	Version  int          `json:"version"`
	Revision uint64       `json:"revision"`
	Bindings []Definition `json:"bindings"`
}
type Result struct {
	ID           uint32   `json:"id"`
	Value        any      `json:"value"`
	Dependencies []string `json:"dependencies"`
	Error        string   `json:"error,omitempty"`
}
type expression struct {
	deferred        bool // Delayed recovery is already a retry.
	inputValue      any
	rowKey, rowItem any
	rowOnly         bool
	rowHidden       bool
	displayText     bool
	lineLimit       int
	realm           *realm
	Source
	code   *goja.Program
	fields []string
}

var name = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]{0,63}$")
var pathRE = regexp.MustCompile(`^entity\.(state|available|entity_id|last_changed|last_updated|attributes(\.[a-zA-Z0-9_-]+)+)$`)

// If a template can observe the entire source, preserve identity between
// item, list[key] and entity attributes. Escaped identifiers and dynamic
// evaluation conservatively use the same full-list path.
var readsCollection = regexp.MustCompile(`\\|\b(list|entity|states|hass|helpers|eval|arguments)\b`)
var collectionPath = regexp.MustCompile(`^entity\.(state|attributes(\.[a-zA-Z_][a-zA-Z0-9_]*)+)$`)

func ValidEntityPath(path string) bool { return pathRE.MatchString(path) }

func ValidCollectionPath(path string) bool { return collectionPath.MatchString(path) }

var colorRE = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func (x *expression) configureDisplay(key string) {
	if x.Type != "string" {
		return
	}
	x.displayText = key == "text" || strings.HasPrefix(key, "model_state_")
	if strings.HasPrefix(key, "roller_") {
		x.displayText = true
		x.lineLimit = 512
		if key == "roller_selected" || strings.HasPrefix(key, "roller_id_") {
			x.lineLimit = 128
		}
	}
}

func normalize(kind string, v any) (any, error) {
	switch kind {
	case "string", "resource", "font", "enum":
		if s, ok := v.(string); ok && len(s) <= 4096 && !strings.ContainsRune(s, 0) {
			return s, nil
		}
	case "bool":
		if b, ok := v.(bool); ok {
			return b, nil
		}
	case "color":
		if s, ok := v.(string); ok && colorRE.MatchString(s) {
			n, _ := strconv.ParseUint(s[1:], 16, 32)
			return uint32(n), nil
		}
	case "int", "float":
		switch v.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, string:
			n, err := strconv.ParseFloat(fmt.Sprint(v), 64)
			if err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
				if kind == "float" {
					return n, nil
				}
				if math.Trunc(n) == n && n >= math.MinInt32 && n <= math.MaxInt32 {
					return int32(n), nil
				}
			}
		}
	}
	return nil, fmt.Errorf("无效的 %s 返回值", kind)
}

func compile(s Source, cache map[string]*goja.Program) (expression, error) {
	x := expression{Source: s}
	if s.Row != nil {
		if s.Entity == "" || s.Row.Index < 0 || !ValidCollectionPath(s.Row.Path) || s.Mode != "template" {
			return x, fmt.Errorf("列表来源无效")
		}
		if s.Style != nil {
			if s.Style.RowPath != s.Row.Path || s.Row.Index >= s.Style.RowCount || s.Style.RowCount > 64 {
				return x, fmt.Errorf("列表样式来源无效")
			}
		} else {
			// Empty rows skip evaluation. Keep the same wire type after a JSON round trip.
			row := *s.Row
			empty, err := normalize(s.Type, row.Empty)
			if err != nil {
				return x, err
			}
			row.Empty = empty
			x.Row = &row
		}
	}
	if s.Style != nil && s.Style.VariablesJSON != "" {
		if err := json.Unmarshal([]byte(s.Style.VariablesJSON), &x.Variables); err != nil {
			return x, fmt.Errorf("模板变量无效: %w", err)
		}
	}
	if s.Scale != 0 && (s.Type != "int" || (s.Scale != 1 && s.Scale != 10 && s.Scale != 100 && s.Scale != 1000) || s.Mode == "static") {
		return x, fmt.Errorf("无效定点转换")
	}
	switch s.Type {
	case "string", "resource", "font", "enum", "bool", "color", "int", "float":
	default:
		return x, fmt.Errorf("未知属性类型 %q", s.Type)
	}
	if s.Fallback != nil {
		v, err := normalize(s.Type, s.Fallback)
		if err != nil {
			return x, fmt.Errorf("fallback: %w", err)
		}
		x.Fallback = v
	}
	switch s.Mode {
	case "css":
		if !strings.Contains(strings.ToLower(s.Source), "var(") || len(s.Source) > 4096 {
			return x, fmt.Errorf("需要 var(--name) 表达式")
		}
		return x, nil
	case "static":
		if v, ok := s.Value.(string); ok && strings.HasPrefix(v, "var(") {
			x.Mode = "css"
			x.Source.Source = v
			return x, nil
		}
		v, err := normalize(s.Type, s.Value)
		x.Value = v
		return x, err
	case "entity":
		if s.Path == "" {
			s.Path = "entity.state"
		}
		if s.Entity == "" || !pathRE.MatchString(s.Path) {
			return x, fmt.Errorf("实体或读取路径无效")
		}
		x.fields = strings.Split(s.Path, ".")[1:]
	case "template":
		body := strings.TrimSpace(s.Source)
		if len(body) > 16<<10 || len(body) < 6 || !strings.HasPrefix(body, "[[[") || !strings.HasSuffix(body, "]]]") {
			return x, fmt.Errorf("模板必须由 [[[ 和 ]]] 包围且不超过 16 KiB")
		}
		if s.Row != nil {
			// Compile the same row template only once, independent of slot.
			x.rowOnly = !readsCollection.MatchString(body)
			locals := "item=arguments[10]"
			if !x.rowOnly {
				locals = "list=" + strings.ReplaceAll(s.Row.Path, ".", "?.") + ", item=list[key]"
			}
			body = "[[[const index=arguments[8], key=arguments[9], " + locals + "; {\n" + body[3:len(body)-3] + "\n}]]]"
		}
		x.code = cache[body]
		if x.code == nil {
			tree, err := goja.Parse("binding.js", "(function(entity,states,variables,helpers,theme,config,hass,computed){\n"+body[3:len(body)-3]+"\n})", parser.WithDisableSourceMaps)
			if err != nil {
				return x, err
			}
			if len(tree.Body) != 1 {
				return x, fmt.Errorf("模板仅允许一个函数体")
			}
			stmt, ok := tree.Body[0].(*ast.ExpressionStatement)
			if !ok {
				return x, fmt.Errorf("模板结构无效")
			}
			if _, ok := stmt.Expression.(*ast.FunctionLiteral); !ok {
				return x, fmt.Errorf("模板结构无效")
			}
			p, err := goja.CompileAST(tree, true)
			if err != nil {
				return x, err
			}
			x.code = p
			cache[body] = p
		}
	default:
		return x, fmt.Errorf("未知绑定模式 %q", s.Mode)
	}
	return x, nil
}

// Only direct reads need a default. JS consumers still run with undefined
// so their own fallback and subscriptions remain effective.
func (x expression) unboundValue() any {
	if x.Fallback != nil {
		return x.Fallback
	}
	switch x.Type {
	case "bool":
		return false
	case "int":
		return int32(0)
	case "float":
		return float64(0)
	case "string":
		return ""
	case "resource":
		return "none"
	}
	return nil
}

func (x expression) direct(e Entity) (any, error) {
	switch x.fields[0] {
	case "entity_id":
		return e.ID, nil
	case "available":
		return e.Available, nil
	case "last_changed":
		return e.Changed, nil
	case "last_updated":
		return e.Updated, nil
	case "state":
		return e.State, nil
	}
	var v any = e.Attributes
	for _, k := range x.fields[1:] {
		switch a := v.(type) {
		case map[string]any:
			v = a[k]
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(a) {
				return nil, fmt.Errorf("数组下标无效")
			}
			v = a[i]
		default:
			return nil, fmt.Errorf("属性路径不存在")
		}
	}
	return v, nil
}
