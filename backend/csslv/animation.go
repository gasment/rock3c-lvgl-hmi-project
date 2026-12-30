package csslv

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// The low 19 bits share the transition clock. The remaining bits identify
// a built-in opacity envelope. No keyframes are sent at runtime.
func (b *builder) animation(key, raw string) error {
	prop := "anim_bg"
	if key == "image-animation" {
		prop = "anim_image"
	}
	v := strings.TrimSpace(raw)
	if v == "none" {
		b.put(prop, "int", 0)
		return nil
	}
	curve, preset, ms, repeat := -1, 0, 0, false
	for _, w := range strings.Fields(v) {
		if i := slices.Index([]string{"breathe", "pulse", "blink"}, w); i >= 0 && preset == 0 {
			preset = i + 1
		} else if i := slices.Index([]string{"linear", "ease-in", "ease-out", "ease-in-out", "ease"}, w); i >= 0 && curve < 0 {
			curve = i
		} else if m := transitionTime.FindStringSubmatch(w); m != nil && ms == 0 {
			n, err := strconv.ParseFloat(m[1], 64)
			if m[2] == "s" {
				n *= 1000
			}
			if err != nil || n < 100 || n > 60000 {
				return fmt.Errorf("%s 周期须为 100ms～60s", key)
			}
			ms = int(math.Round(n))
		} else if w == "infinite" && !repeat {
			repeat = true
		} else {
			return fmt.Errorf("%s 不支持 %q，请使用 breathe、pulse 或 blink，例如 breathe 2s ease-in-out infinite", key, w)
		}
	}
	if preset == 0 || !repeat || ms == 0 {
		return fmt.Errorf("%s 需要名称、周期和 infinite，例如 breathe 2s ease-in-out infinite", key)
	}
	if curve < 0 {
		curve = 4
	}
	b.put(prop, "int", ms|curve<<16|preset<<19)
	return nil
}
