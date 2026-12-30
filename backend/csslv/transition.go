package csslv

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Slots describe the timeline, independent of the source of the value.
// One number per group: milliseconds in bits 0..15, curve in 16..18,
// delay in 19..30. The descriptors are constant over the scene lifetime.
var transitionGroups = map[string]string{
	"color": "text", "background-color": "bg", "background": "bg",
	"border-color": "border", "outline-color": "outline", "opacity": "opacity",
	"image-color": "tint", "background-image": "image", "stroke": "stroke",
	"width": "width", "height": "height",
	"left": "left", "top": "top", "transform": "transform",
}
var transitionTime = regexp.MustCompile(`^([0-9]*\.?[0-9]+)(ms|s)$`)

func (b *builder) transition(v string) error {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "none" {
		b.clearTransitions()
		return nil
	}
	parsed := map[string]int{}
	for _, entry := range split(v, ',') {
		group := ""
		curve := -1
		times := []int{}
		for _, word := range strings.Fields(entry) {
			if g := transitionGroups[word]; g != "" && group == "" {
				group = g
				continue
			}
			if idx := slices.Index([]string{"linear", "ease-in", "ease-out", "ease-in-out", "ease"}, word); idx >= 0 && curve < 0 {
				curve = idx
				continue
			}
			if match := transitionTime.FindStringSubmatch(word); match != nil && len(times) < 2 {
				n, err := strconv.ParseFloat(match[1], 64)
				if match[2] == "s" {
					n *= 1000
				}
				if err != nil || n > 60000 || len(times) == 1 && n > 4095 {
					return fmt.Errorf("transition 时长上限 60s，延迟上限 4095ms")
				}
				times = append(times, int(math.Round(n)))
				continue
			}
			return fmt.Errorf("transition 不支持 %q，请使用属性、时长、缓动和可选延迟", word)
		}
		if group == "" || len(times) == 0 {
			return fmt.Errorf("transition 需要明确属性和时长，例如 color 200ms ease-out")
		}
		if curve < 0 {
			curve = 4
		}
		code := times[0] | curve<<16
		if len(times) > 1 {
			code |= times[1] << 19
		}
		if times[0] == 0 {
			code = 0
		}
		parsed[group] = code
	}
	for _, g := range transitionGroups {
		prop := "tr_" + g
		key := b.rule.state + "/" + prop
		if !b.rule.wins(b.winners[key]) {
			continue
		}
		if code, ok := parsed[g]; ok {
			b.put(prop, "int", code)
		} else {
			delete(b.slots, key)
			b.winners[key] = b.rule
		}
	}
	return nil
}

func (b *builder) clearTransitions() {
	for _, g := range transitionGroups {
		key := b.rule.state + "/tr_" + g
		if b.rule.wins(b.winners[key]) {
			delete(b.slots, key)
			b.winners[key] = b.rule
		}
	}
}
