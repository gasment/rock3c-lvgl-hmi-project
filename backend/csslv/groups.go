package csslv

import (
	"fmt"
	"maps"
	"regexp"
	"strings"
)

var groupSelector = regexp.MustCompile(`^:root\[\s*data-([a-z][a-z0-9_-]*)\s*=\s*(?:"([A-Za-z0-9_-]+)"|'([A-Za-z0-9_-]+)'|([A-Za-z0-9_-]+))\s*\]$`)
var groupName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
var variantName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

const groupPrefix = "--group-"

// Allow automation to be saved before the layout that declares the group.
func (p *Program) GroupVariable(group, variant string) (string, error) {
	if !groupName.MatchString(group) || !variantName.MatchString(variant) {
		return "", fmt.Errorf("无效的 CSS 分组或选项 %q/%q", group, variant)
	}
	if p != nil && p.Groups[group] != nil && p.Groups[group][variant] == nil {
		return "", fmt.Errorf("CSS 分组 %s 未定义 %s", group, variant)
	}
	return groupPrefix + group, nil
}

func (p *Program) collectVariables(rules []rule) ([]rule, error) {
	winners := map[[3]string]rule{}
	owners := map[string]string{}
	var normal []rule
	for _, r := range rules {
		if !strings.HasPrefix(r.key, "--") {
			if r.group != "" {
				return nil, fmt.Errorf("CSS 分组仅支持变量声明，收到 %s", r.key)
			}
			normal = append(normal, r)
			continue
		}
		if !Variable.MatchString(r.key) || r.selector.String() != ":root" || r.state != "" {
			return nil, fmt.Errorf("全局变量 %s 仅支持 :root 或 :root[data-分组=选项]", r.key)
		}
		if strings.HasPrefix(r.key, "--hmi-js-") || strings.Contains(r.value, "var(--hmi-js-sheet-") {
			return nil, fmt.Errorf("全局变量 %s 请用 CSS 值或 var()，JS 模板写在控件或选择器的属性上", r.key)
		}
		k := [3]string{r.group, r.variant, r.key}
		if !r.wins(winners[k]) {
			continue
		}
		winners[k] = r
		if r.group == "" {
			p.Defaults[r.key] = r.value
			continue
		}
		if strings.HasPrefix(r.key, groupPrefix) {
			return nil, fmt.Errorf("分组内不能设置选择变量 %s", r.key)
		}
		if prev := owners[r.key]; prev != "" && prev != r.group {
			return nil, fmt.Errorf("%s 同时属于 %s 和 %s 分组", r.key, prev, r.group)
		}
		owners[r.key] = r.group
		if p.Groups == nil {
			p.Groups = map[string]map[string]map[string]string{}
		}
		if p.Groups[r.group] == nil {
			p.Groups[r.group] = map[string]map[string]string{}
			key := groupPrefix + r.group
			if _, ok := p.Defaults[key]; !ok {
				p.Defaults[key] = r.variant
			}
		}
		variants := p.Groups[r.group]
		if variants[r.variant] == nil {
			variants[r.variant] = map[string]string{}
		}
		variants[r.variant][r.key] = r.value
	}
	for group, variants := range p.Groups {
		if v := p.Defaults[groupPrefix+group]; variants[v] == nil {
			return nil, fmt.Errorf("CSS 分组 %s 的默认选项 %q 未定义", group, v)
		}
	}
	return normal, nil
}

// Rebuild from immutable defaults so keys unique to the old variant disappear.
// Explicit per-variable overrides retain their existing priority.
func (p *Program) Variables(layers ...map[string]string) map[string]string {
	out := map[string]string{}
	if p != nil {
		maps.Copy(out, p.Defaults)
		for group, variants := range p.Groups {
			key := groupPrefix + group
			choice := p.Defaults[key]
			for _, layer := range layers {
				if v, ok := layer[key]; ok && variants[v] != nil {
					choice = v
				}
			}
			maps.Copy(out, variants[choice])
			out[key] = choice
		}
	}
	for _, layer := range layers {
		for k, v := range layer {
			if p != nil && strings.HasPrefix(k, groupPrefix) && p.Groups[strings.TrimPrefix(k, groupPrefix)] != nil {
				continue
			}
			out[k] = v
		}
	}
	return out
}
