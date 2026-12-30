package csslv

import (
	"fmt"
	"strings"
)

var cornerProps = [...]string{"radius_tl", "radius_tr", "radius_br", "radius_bl"}
var cornerCSS = [...]string{"border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius"}
var cornerOrder = [4][4]int{{0, 0, 0, 0}, {0, 1, 0, 1}, {0, 1, 2, 1}, {0, 1, 2, 3}}

// Expand before resolving the cascade. A longhand may override just one corner
// of the shorthand, including when the override is in a different state.
func (b *builder) corners(key string, values []string) error {
	if len(values) > 4 || key != "border-radius" && len(values) != 1 {
		return fmt.Errorf("圆形圆角支持 1～4 个长度，单角属性仅支持一个长度")
	}
	// A variable can represent the entire shorthand. Keep the expressions
	// live so later changes can also change the number of components.
	if !b.uniform && key == "border-radius" && len(values) == 1 && strings.HasPrefix(strings.ToLower(values[0]), "var(") {
		for _, prop := range cornerProps {
			if err := b.value(prop, prop, values[0]); err != nil {
				return err
			}
		}
		return nil
	}
	order := cornerOrder[len(values)-1]
	for i, prop := range cornerProps {
		if key != "border-radius" && key != cornerCSS[i] {
			continue
		}
		if err := b.value(prop, "size", values[order[i]]); err != nil {
			return err
		}
	}
	return nil
}

// Keep one native LV_STYLE_RADIUS when every participating state is uniform.
// Never collapse only the default state: partial overrides inherit per corner.
func (b *builder) compactCorners() {
	states := map[string]Slot{}
	for _, s := range b.slots {
		for _, prop := range cornerProps {
			if s.Property == prop {
				states[s.State] = s
				break
			}
		}
	}
	for state, first := range states {
		for _, prop := range cornerProps {
			s, ok := b.slots[state+"/"+prop]
			if !ok || s.Value != first.Value || s.Expr != first.Expr || s.Codec != first.Codec || s.Dynamic != nil || first.Dynamic != nil {
				return
			}
		}
	}
	for state, s := range states {
		for _, prop := range cornerProps {
			delete(b.slots, state+"/"+prop)
		}
		s.Property = "radius"
		b.slots[state+"/radius"] = s
	}
}
