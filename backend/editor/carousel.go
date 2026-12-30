package editor

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/binding"
	"slices"
	"strings"
)

// A slot has one ordinary reactive text route. Only dependencies affect this
// snapshot. Timers, current index and intermediate frames stay on the display.
func (x *structureContext) TextSource(v any) (binding.Source, error) {
	return textSource(v, x.c)
}
func textSource(v any, c map[string]any) (binding.Source, error) {
	code, ok, err := CarouselTemplate(v)
	if err != nil {
		return binding.Source{}, err
	}
	if !ok {
		return sourceFor("string", v, scalar(c["entity"]))
	}
	vars, _ := c["variables"].(map[string]any)
	return binding.Source{Mode: "template", Type: "string", Source: code, Entity: scalar(c["entity"]), Variables: vars, Fallback: " "}, nil
}

func messageExpr(v any) (string, error) {
	src, err := sourceFor("string", v, "")
	if err != nil {
		return "", err
	}
	switch src.Mode {
	case "template":
		if len(src.Source) < 6 || !strings.HasSuffix(src.Source, "]]]") {
			return "", fmt.Errorf("消息模板缺少 ]]]")
		}
		return "(()=>{\n" + src.Source[3:len(src.Source)-3] + "\n})()", nil
	case "css":
		return "helpers.css(" + literal(src.Source) + ")", nil
	case "entity":
		if src.Path == "" {
			src.Path = "entity.state"
		}
		if !binding.ValidEntityPath(src.Path) {
			return "", fmt.Errorf("消息实体读取路径无效")
		}
		s, err := entityExpr(src.Entity)
		if err != nil {
			return "", err
		}
		for _, name := range strings.Split(src.Path, ".")[1:] {
			s += "?.[" + literal(name) + "]"
		}
		return s, nil
	}
	return literal(src.Value), nil
}

// CarouselTemplate also serves event-scoped text (Toast and Slider). A
// non-carousel value passes through to its original compiler unchanged.
func CarouselTemplate(raw any) (string, bool, error) {
	outer, ok := raw.(map[string]any)
	if !ok {
		return "", false, nil
	}
	v, ok := outer["carousel"]
	if !ok {
		return "", false, nil
	}
	fail := func(s string) (string, bool, error) { return "", true, fmt.Errorf("carousel: %s", s) }
	c, ok := v.(map[string]any)
	if !ok || len(outer) != 1 {
		return fail("需要独立映射")
	}
	for k := range c {
		if !slices.Contains([]string{"interval", "duration", "effect", "easing", "pause_on_hide", "skip_empty", "size_mode", "empty_text", "messages", "delay"}, k) {
			return fail("不支持 " + k)
		}
	}
	choice := func(k, def string, options ...string) int {
		s := def
		if value, ok := c[k]; ok {
			s = scalar(value)
		}
		return slices.Index(options, s)
	}
	effect := choice("effect", "slide-up", "none", "slide-up", "slide-down", "slide-left", "slide-right", "fade")
	ease := choice("easing", "ease-in-out", "linear", "ease-in", "ease-out", "ease-in-out", "ease")
	size := choice("size_mode", "current", "max", "current")
	if effect < 0 || ease < 0 || size < 0 {
		return fail("effect、easing 或 size_mode 无效")
	}
	flags := size
	skip := true
	for _, k := range []string{"pause_on_hide", "skip_empty"} {
		if val, ok := c[k]; ok {
			b, valid := val.(bool)
			if !valid {
				return fail(k + " 需要布尔值")
			}
			if k == "skip_empty" {
				skip = b
			} else if !b {
				flags |= 2
			}
		}
	}
	interval, e := intField(c, "interval", 5000, 100, 86400000)
	if e != nil {
		return fail(e.Error())
	}
	duration, e := intField(c, "duration", 300, 0, 5000)
	if e != nil {
		return fail(e.Error())
	}
	delay, e := intField(c, "delay", 0, 0, 86400000)
	if e != nil {
		return fail(e.Error())
	}
	if effect == 0 {
		duration = 0
	}
	messages, _ := c["messages"].([]any)
	if len(messages) == 0 || len(messages) > 32 {
		return fail("messages 需要 1～32 条消息")
	}
	fallback := "\"\""
	if val, ok := c["empty_text"]; ok {
		fallback, e = messageExpr(val)
		if e != nil {
			return fail(e.Error())
		}
	}
	var b strings.Builder
	// Unit / record separators are stripped from printable payloads. Index
	// identity is stable even when a preceding message becomes ineligible.
	fmt.Fprintf(&b, `[[[
const __tcText=v=>String(v??"").replace(/[\x00\x1e\x1f]/g," ");
const __tcRows=[];
const __tcAdd=(i,ms,visible,get)=>{
  let txt="";
  try { txt=__tcText(get()); } catch(e) {visible=false;}
  __tcRows.push([i,ms,visible&&(!%t||txt.trim().length)?1:0,txt].join("\x1f"));
};
let __tcShow;
`, skip)
	used := map[string]bool{}
	for i, val := range messages {
		m, ok := val.(map[string]any)
		if !ok {
			m = map[string]any{"text": val}
		}
		for k := range m {
			if k != "id" && k != "text" && k != "show" && k != "interval" {
				return fail(fmt.Sprintf("messages[%d] 不支持 %s", i, k))
			}
		}
		if id, ok := m["id"]; ok {
			name, ok := id.(string)
			if !ok || strings.TrimSpace(name) == "" || used[name] {
				return fail("消息 id 需为非空且唯一的字符串")
			}
			used[name] = true
		}
		ms, err := intField(m, "interval", interval, 100, 86400000)
		if err != nil {
			return fail(err.Error())
		}
		expr, err := messageExpr(m["text"])
		if err != nil {
			return fail(fmt.Sprintf("messages[%d].text %v", i, err))
		}
		cond := "true"
		if v, ok := m["show"]; ok {
			s, err := visibility(v)
			if err != nil {
				return fail(fmt.Sprintf("messages[%d].show %v", i, err))
			}
			if s.Mode == "static" {
				cond = literal(s.Value)
			} else {
				cond = "(function(){" + s.Source[3:len(s.Source)-3] + "\n})()"
			}
		}
		fmt.Fprintf(&b, "try{__tcShow=(%s)===true}catch(e){__tcShow=false}\n__tcAdd(%d,%d,__tcShow,()=>%s);\n", cond, i+1, ms, expr)
	}
	fmt.Fprintf(&b, `let __tcFallback="";
try{__tcFallback=__tcText(%s)}catch(e){}
return "\x1eTC1:%d:%d:%d:%d:%d\x1f"+__tcFallback+"\x1e"+__tcRows.join("\x1e");
]]]`, fallback, effect, ease, duration, flags, delay)
	if b.Len() > 16384 {
		return fail("合并后的模板超过 16 KiB")
	}
	return b.String(), true, nil
}
