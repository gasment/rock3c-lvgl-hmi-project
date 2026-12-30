package deviceassistant

import (
	"regexp"
	"strings"
)

// Location is optional. An explicitly spoken floor or room always takes precedence.
type Location struct {
	Floor string `json:"floor"`
	Room  string `json:"room"`
}

func (l Location) normalized() Location {
	f := canonical(l.Floor)
	if f != "" && floor.FindString(f) == "" {
		if n, ok := numeric(f); ok && n == float64(int(n)) {
			f = canonical(f + "楼")
		}
	}
	return Location{f, roomWords.Replace(canonical(l.Room))}
}

func deviceLocation(area, name string, local Location) Location {
	s := area + name
	loc := Location{floor.FindString(s), roomWords.Replace(room.FindString(s))}
	if loc.Room == "" {
		loc.Room = floor.ReplaceAllString(roomWords.Replace(area), "")
		if loc.Room == "" && local.Room != "" && strings.Contains(name, local.Room) {
			loc.Room = local.Room
		}
	}
	return loc
}

type deviceKind struct{ group, sub string }

func (k deviceKind) String() string {
	if k.sub != "" {
		return k.sub
	}
	return k.group
}

// The longest expression wins. A category term never licenses dropping an
// unrecognized qualifier such as a different appliance or a specific lamp.
type family struct {
	group, sub string
	terms      []string
}

var families = []family{
	{"照明", "吸顶灯", []string{"吸顶灯", "主灯", "大灯", "顶灯", "天花板上灯", "天花板灯", "天花灯"}},
	{"照明", "夜灯", []string{"床头灯", "床边灯", "夜灯", "小夜灯", "小灯"}},
	{"照明", "灯带", []string{"灯带", "氛围灯", "灯槽", "灯条"}},
	{"照明", "台灯", []string{"台灯", "书桌灯", "写字灯", "写字桌上的灯", "写字桌上灯"}},
	{"照明", "筒灯", []string{"筒灯"}},
	{"照明", "射灯", []string{"射灯"}},
	{"照明", "壁灯", []string{"壁灯", "墙灯"}},
	{"照明", "吊灯", []string{"吊灯"}},
	{"照明", "", []string{"灯", "灯光", "照明", "电灯", "灯具"}},
	{"风扇", "落地扇", []string{"落地扇", "落地风扇", "立扇", "立式风扇"}},
	{"风扇", "挂壁扇", []string{"挂壁扇", "壁挂扇", "挂墙扇", "壁扇", "挂壁风扇", "壁挂风扇"}},
	{"风扇", "排气扇", []string{"排气扇", "排风扇", "换气扇", "排风机", "换气机"}},
	{"风扇", "吊扇", []string{"吊扇", "吊风扇"}},
	{"风扇", "台扇", []string{"台扇", "桌面风扇"}},
	{"风扇", "", []string{"风扇", "电风扇", "电扇"}},
	{"空调", "", []string{"空调", "冷气", "挂机", "柜机"}},
	{"插座", "", []string{"插座", "插排", "排插"}},
	{"电蚊香", "", []string{"电蚊香", "蚊香器", "驱蚊器"}},
	{"热水器", "", []string{"热水器"}},
	{"饮水机", "", []string{"饮水机", "饮水器"}},
	{"温度", "", []string{"温度", "温度计", "室温", "温度传感器"}},
	{"湿度", "", []string{"湿度", "湿度计", "湿度传感器", "相对湿度"}},
}

func classify(s string) (deviceKind, string) {
	var k deviceKind
	label := ""
	for _, f := range families {
		for _, word := range f.terms {
			if len(word) > len(label) && strings.Contains(s, word) {
				label = word
				k = deviceKind{f.group, f.sub}
			}
		}
	}
	return k, label
}

var auxiliary = regexp.MustCompile("自动化|自动控制|总控|分控|指示灯|童锁|提示音|背光|定时|功率|耗电|电量|电源保护|状态灯|灯效|屏幕|蜂鸣|开机恢复")

func inferKind(domain, class, name string, aliases []string) deviceKind {
	var group string
	if auxiliary.MatchString(name) && (domain == "light" || domain == "fan" || domain == "switch" || domain == "binary_sensor") {
		return deviceKind{}
	}
	switch domain {
	case "timer":
		for _, s := range append([]string{name}, aliases...) {
			if k, _ := classify(timerLabels.Replace(s)); k.group != "" {
				return k
			}
		}
		return deviceKind{}
	case "light":
		group = "照明"
	case "fan":
		group = "风扇"
	case "climate":
		return deviceKind{group: "空调"}
	case "sensor", "number":
		switch class {
		case "temperature":
			return deviceKind{group: "温度"}
		case "humidity":
			return deviceKind{group: "湿度"}
		}
		k, _ := classify(name)
		if k.group == "温度" || k.group == "湿度" {
			return k
		}
		return deviceKind{}
	case "switch", "binary_sensor":
		if class == "outlet" || strings.Contains(name, "插座") {
			return deviceKind{group: "插座"}
		}
	default:
		return deviceKind{}
	}
	for _, s := range append([]string{name}, aliases...) {
		k, _ := classify(s)
		if k.group == "" || group != "" && k.group != group {
			continue
		}
		if k.group == "温度" || k.group == "湿度" {
			continue
		}
		if k.sub != "" {
			return k
		}
		group = k.group
	}
	return deviceKind{group: group}
}

func Category(domain, class, name string, aliases []string) string {
	k := inferKind(domain, class, name, aliases).String()
	if domain == "timer" {
		return k + "定时器"
	}
	return k
}

type descriptor struct {
	Location
	kind   deviceKind
	simple bool
}

func (idx *Index) describe(target string) descriptor {
	s := roomWords.Replace(target)
	loc := Location{floor.FindString(s), room.FindString(s)}
	s = strings.Replace(s, loc.Floor, "", 1)
	if loc.Room == "" {
		// HA area names can be user-defined, e.g. 茶室.
		for i := range idx.entries {
			r := idx.entries[i].location.Room
			if len(r) > len(loc.Room) && strings.HasPrefix(s, r) && len(s) > len(r) {
				loc.Room = r
			}
		}
	}
	s = strings.Replace(s, loc.Room, "", 1)
	k, word := classify(s)
	return descriptor{loc, k, word != "" && s == word}
}
