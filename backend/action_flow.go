package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// Control nodes are compiled separately from action arguments. Only branches
// taken by the interpreter can evaluate action templates or perform I/O.
type actionFlow struct {
	actionReads
	condition      *actionCondition
	branches       []actionBranch
	body, fallback []automationStep
	count          int
	timeout        time.Duration
}
type actionBranch struct {
	test  *actionCondition
	steps []automationStep
}
type actionCondition struct {
	reads             actionReads
	op, id, attribute string
	expected          any
	code              *goja.Program
	children          []*actionCondition
}

func flowAction(name string) bool {
	switch name {
	case "if", "choose", "condition", "stop", "repeat", "while", "wait-until":
		return true
	}
	return false
}

func expandAction(f object) object {
	if _, ok := f["action"]; ok {
		return f
	}
	for k, v := range f {
		name := actionName(k)
		// choose also allows a sibling default. Reject ambiguous shorthand.
		if len(f) != 1 && !(name == "choose" && len(f) == 2 && f["default"] != nil) {
			continue
		}
		switch name {
		case "delay":
			return object{"action": name, "duration": v}
		case "stop":
			return object{"action": name, "reason": v}
		case "condition":
			return object{"action": name, "condition": v}
		case "choose":
			if _, ok := v.([]any); ok {
				out := object{"action": name, "cases": v}
				if d, ok := f["default"]; ok {
					out["default"] = d
				}
				return out
			}
		case "wait-until":
			if _, ok := automationObject(v)["condition"]; !ok {
				return object{"action": name, "condition": v}
			}
		}
		if len(f) == 1 && (flowAction(name) || actionHandlers[name] != nil) {
			if args := automationObject(v); args != nil {
				if _, has := args["action"]; has {
					return f
				}
				out := maps.Clone(args)
				out["action"] = name
				return out
			}
		}
	}
	return f
}

func checkActionFields(f object, keys ...string) error {
	for k := range f {
		if !slices.Contains(keys, k) {
			return fmt.Errorf("未知字段 %s", k)
		}
	}
	return nil
}

func compileFlow(p *automationProgram, name string, f object, depth int) (*actionFlow, error) {
	node := &actionFlow{}
	var err error
	// Child programs share the template registry and the entire tree's budget.
	block := func(fields object, key string, optional bool) []automationStep {
		if err != nil {
			return nil
		}
		raw, ok := fields[key]
		if !ok && optional {
			return nil
		}
		child := *p
		child.steps = nil
		if e := appendActions(&child, raw, depth+1, false); e != nil {
			err = fmt.Errorf("%s: %w", key, e)
			return nil
		}
		p.stepCount = child.stepCount
		return child.steps
	}
	test := func(raw any) *actionCondition {
		if err != nil {
			return nil
		}
		c, e := compileCondition(raw, depth+1)
		if e != nil {
			err = fmt.Errorf("condition: %w", e)
		} else {
			node.inputs(c)
		}
		return c
	}
	switch name {
	case "if":
		err = checkActionFields(f, "action", "condition", "then", "else")
		node.condition = test(f["condition"])
		node.body = block(f, "then", false)
		node.fallback = block(f, "else", true)
	case "condition":
		err = checkActionFields(f, "action", "condition")
		node.condition = test(f["condition"])
	case "stop":
		if v := f["reason"]; v != nil {
			if _, ok := v.(string); !ok {
				return nil, errors.New("stop 说明须为文本")
			}
		}
		err = checkActionFields(f, "action", "reason")
	case "choose":
		if e := checkActionFields(f, "action", "cases", "default"); e != nil {
			return nil, e
		}
		cases, _ := f["cases"].([]any)
		if len(cases) == 0 {
			return nil, errors.New("cases 需要非空分支列表")
		}
		for i, item := range cases {
			fields := automationObject(item)
			if e := checkActionFields(fields, "condition", "then"); e != nil {
				return nil, fmt.Errorf("cases[%d]: %w", i, e)
			}
			branch := actionBranch{test: test(fields["condition"]), steps: block(fields, "then", false)}
			if err != nil {
				return nil, fmt.Errorf("cases[%d]: %w", i, err)
			}
			node.branches = append(node.branches, branch)
		}
		node.fallback = block(f, "default", true)
	case "repeat", "while":
		if name == "repeat" {
			err = checkActionFields(f, "action", "count", "then")
			switch n := f["count"].(type) {
			case int:
				node.count = n
			case float64:
				if float64(int(n)) == n {
					node.count = int(n)
				}
			}
			if node.count < 1 || node.count >= actionStepLimit {
				return nil, errors.New("count 须为 1～63 整数，含 repeat 最多执行 64 步")
			}
		} else {
			err = checkActionFields(f, "action", "condition", "then")
			node.condition = test(f["condition"])
		}
		node.body = block(f, "then", false)
	case "wait-until":
		if e := checkActionFields(f, "action", "condition", "timeout", "on_timeout"); e != nil {
			return nil, e
		}
		if raw, ok := f["timeout"]; ok {
			d, e := actionTime(raw)
			if e != nil || d < time.Millisecond || d > actionLifetime || d%time.Millisecond != 0 {
				return nil, errors.New("timeout 须为 1～180000 整数毫秒或等值时长")
			}
			node.timeout = d
		} else if _, ok := f["on_timeout"]; ok {
			return nil, errors.New("on_timeout 需要 timeout")
		}
		node.condition = test(f["condition"])
		node.fallback = block(f, "on_timeout", true)
	}
	return node, err
}

func (f *actionFlow) inputs(c *actionCondition) {
	switch c.op {
	case "template":
		f.merge(c.reads)
	case "variable":
		f.usesCSS = true
	case "entity":
		f.include(c.id)
	default:
		for _, child := range c.children {
			f.inputs(child)
		}
	}
}

func compileCondition(raw any, depth int) (*actionCondition, error) {
	if depth > 16 {
		return nil, errors.New("条件嵌套最多 16 层")
	}
	f := automationObject(raw)
	switch raw.(type) {
	case string:
		f = object{"template": raw}
	case []any:
		f = object{"and": raw}
	case bool:
		return &actionCondition{op: "bool", expected: raw}, nil
	}
	c := &actionCondition{}
	if _, ok := f["entity"]; ok {
		if err := checkActionFields(f, "entity", "attribute", "state"); err != nil {
			return nil, err
		}
		c.op = "entity"
		c.id, _ = f["entity"].(string)
		if !serviceID.MatchString(c.id) {
			return nil, errors.New("entity 需要有效实体 ID")
		}
		if v, has := f["attribute"]; has {
			c.attribute, _ = v.(string)
			for _, part := range strings.Split(strings.TrimPrefix(c.attribute, "attributes."), ".") {
				if strings.TrimSpace(part) == "" {
					return nil, errors.New("attribute 路径无效")
				}
			}
		}
		c.expected, ok = f["state"]
		if !ok {
			return nil, errors.New("实体条件缺少 state")
		}
		if _, err := automationCSSValue(c.expected); err != nil || actionTemplate(c.expected) {
			return nil, errors.New("state 需要常量，动态比较请用 template")
		}
		return c, nil
	}
	if _, ok := f["variable"]; ok {
		if err := checkActionFields(f, "variable", "value"); err != nil {
			return nil, err
		}
		c.op = "variable"
		c.id, _ = f["variable"].(string)
		val, has := f["value"]
		if !validCSSVariable.MatchString(c.id) || !has {
			return nil, errors.New("变量条件需要合法 variable 和 value")
		}
		text, err := automationCSSValue(val)
		if err != nil || actionTemplate(val) {
			return nil, errors.New("value 需要常量，动态比较请用 template")
		}
		if text != nil {
			c.expected = *text
		}
		return c, nil
	}
	if len(f) != 1 {
		return nil, errors.New("需要 entity、variable、template、and、or 或 not 条件")
	}
	for op, v := range f {
		c.op = op
		switch op {
		case "template":
			source, _ := v.(string)
			code, err := compileActionJS(source, &c.reads)
			if err != nil {
				return nil, err
			}
			if code == nil {
				return nil, errors.New("template 需要 [[[ return 布尔值; ]]]")
			}
			c.code = code
		case "and", "or", "not":
			list, _ := v.([]any)
			if op == "not" {
				list = []any{v}
			}
			if len(list) == 0 {
				return nil, fmt.Errorf("%s 需要非空条件列表", op)
			}
			for i, entry := range list {
				child, err := compileCondition(entry, depth+1)
				if err != nil {
					return nil, fmt.Errorf("%s[%d]: %w", op, i, err)
				}
				c.children = append(c.children, child)
			}
		default:
			return nil, fmt.Errorf("不支持条件 %s", op)
		}
	}
	return c, nil
}
