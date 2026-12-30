package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// SVG / Canvas affine order [a b c d e f]. A product applies the right
// operand first. Time and origin calculations stay off the display thread.
type affine [6]float64

var unitMatrix = affine{1, 0, 0, 1, 0, 0}

func (a affine) mul(b affine) affine {
	return affine{
		a[0]*b[0] + a[2]*b[1], a[1]*b[0] + a[3]*b[1],
		a[0]*b[2] + a[2]*b[3], a[1]*b[2] + a[3]*b[3],
		a[0]*b[4] + a[2]*b[5] + a[4], a[1]*b[4] + a[3]*b[5] + a[5]}
}
func trans(x, y float64) affine            { return affine{1, 0, 0, 1, x, y} }
func around(m affine, x, y float64) affine { return trans(x, y).mul(m).mul(trans(-x, -y)) }
func nums(s string) []float64 {
	var v []float64
	for _, f := range strings.Fields(strings.ReplaceAll(s, ",", " ")) {
		x, e := strconv.ParseFloat(f, 64)
		if e != nil || math.IsNaN(x) || math.Abs(x) > 1e7 {
			return nil
		}
		v = append(v, x)
	}
	return v
}
func transform(kind string, v []float64) (affine, error) {
	m := unitMatrix
	if len(v) == 0 {
		return m, fmt.Errorf("缺少 %s 参数", kind)
	}
	rad := v[0] * math.Pi / 180
	switch kind {
	case "rotate":
		c, s := math.Cos(rad), math.Sin(rad)
		m = affine{c, s, -s, c, 0, 0}
		if len(v) == 3 {
			return around(m, v[1], v[2]), nil
		}
		if len(v) == 1 {
			return m, nil
		}
	case "translate", "scale":
		if len(v) > 2 {
			break
		}
		if kind == "scale" {
			m[0] = v[0]
			m[3] = v[len(v)-1]
		} else {
			m[4] = v[0]
			if len(v) == 2 {
				m[5] = v[1]
			}
		}
		return m, nil
	case "skewX", "skewY":
		if kind == "skewX" {
			m[2] = math.Tan(rad)
		} else {
			m[1] = math.Tan(rad)
		}
		return m, nil
	case "matrix":
		if len(v) == 6 {
			copy(m[:], v)
			return m, nil
		}
	}
	return m, fmt.Errorf("无效变换 %s", kind)
}

type svgTrack struct {
	kind, mode           string
	begin, dur, count    int
	sum, freeze, opacity bool
	values               [][]float64
	times                []float64
	curves               [][]float64
}

func parseMS(s string) int {
	factor := 1000.0
	if strings.HasSuffix(s, "ms") {
		factor = 1
		s = strings.TrimSuffix(s, "ms")
	} else {
		s = strings.TrimSuffix(s, "s")
	}
	if s == "" {
		return 0
	}
	v := nums(s)
	if len(v) != 1 || v[0] < 0 || v[0]*factor > 60000 {
		return -1
	}
	return int(math.Round(v[0] * factor))
}
func opacityValue(s string) []float64 {
	s = strings.TrimSpace(s)
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	if strings.HasSuffix(s, "%") {
		v /= 100
	}
	return []float64{v}
}

func track(a map[string]string, opacity bool, base float64) (svgTrack, error) {
	t := svgTrack{kind: a["type"], mode: a["calcMode"], begin: parseMS(a["begin"]), dur: parseMS(a["dur"]), count: 1, sum: a["additive"] == "sum", freeze: a["fill"] == "freeze"}
	bad := fmt.Errorf("animateTransform 的时间、类型或关键帧不受支持")
	parse := nums
	if opacity {
		t.opacity = true
		if a["attributeName"] != "opacity" {
			return t, fmt.Errorf("SVG animate 仅支持 opacity，不支持 %q", a["attributeName"])
		}
		bad = fmt.Errorf("animate opacity 的时间、取值或关键帧不受支持")
		if t.sum || a["repeatDur"] != "" || a["end"] != "" || a["type"] != "" {
			return t, bad
		}
		parse = opacityValue
	} else if a["attributeName"] != "transform" {
		return t, bad
	}
	if t.dur <= 0 || t.begin < 0 || a["accumulate"] == "sum" {
		return t, bad
	}
	if n := a["repeatCount"]; n == "indefinite" {
		t.count = 0
	} else if n != "" {
		t.count, _ = strconv.Atoi(n)
		if t.count < 1 || t.count > 10000 {
			return t, bad
		}
	}
	vals := strings.Split(strings.TrimSuffix(a["values"], ";"), ";")
	if a["values"] == "" {
		start, end := parse(a["from"]), parse(a["to"])
		by := parse(a["by"])
		if opacity {
			if a["from"] == "" {
				start = []float64{base}
			}
			if start == nil || (a["to"] != "" && end == nil) {
				return t, bad
			}
		}
		if start == nil {
			start = make([]float64, max(len(end), len(by)))
			if t.kind == "scale" {
				for i := range start {
					start[i] = 1
				}
			}
		}
		if end == nil && len(by) == len(start) {
			end = by
			for i := range end {
				end[i] += start[i]
			}
		}
		t.values = [][]float64{start, end}
	} else {
		for _, v := range vals {
			t.values = append(t.values, parse(v))
		}
	}
	n := len(t.values)
	if n < 2 || n > 256 {
		return t, bad
	}
	for _, v := range t.values {
		if opacity {
			if len(v) != 1 || v[0] < 0 || v[0] > 1 {
				return t, bad
			}
		} else if _, e := transform(t.kind, v); e != nil || len(v) != len(t.values[0]) {
			return t, bad
		}
	}
	if a["keyTimes"] != "" {
		t.times = nums(strings.ReplaceAll(a["keyTimes"], ";", " "))
		if len(t.times) != n {
			return t, bad
		}
	} else {
		for i := range n {
			den := n - 1
			if t.mode == "discrete" {
				den = n
			}
			t.times = append(t.times, float64(i)/float64(den))
		}
	}
	for i, v := range t.times {
		if v < 0 || v > 1 || i > 0 && v <= t.times[i-1] {
			return t, bad
		}
	}
	if t.times[0] != 0 || t.mode != "discrete" && t.times[n-1] != 1 {
		return t, bad
	}
	switch t.mode {
	case "", "linear", "discrete":
	case "spline":
		for _, s := range strings.Split(a["keySplines"], ";") {
			c := nums(s)
			if len(c) != 4 {
				return t, bad
			}
			for _, x := range c {
				if x < 0 || x > 1 {
					return t, bad
				}
			}
			t.curves = append(t.curves, c)
		}
		if len(t.curves) != n-1 {
			return t, bad
		}
	default:
		return t, bad
	}
	return t, nil
}
func (t svgTrack) sample(ms int) []float64 {
	ms -= t.begin
	if ms < 0 {
		return nil
	}
	p := float64(ms%t.dur) / float64(t.dur)
	if t.count > 0 && ms >= t.dur*t.count {
		if !t.freeze {
			return nil
		}
		p = 1
	}
	i := 0
	for i+1 < len(t.times) && t.times[i+1] <= p {
		i++
	}
	v := t.values[i]
	if i+1 < len(t.times) && t.mode != "discrete" {
		f := (p - t.times[i]) / (t.times[i+1] - t.times[i])
		if t.mode == "spline" {
			c := t.curves[i]
			lo, hi := 0., 1.
			bez := func(u, a, b float64) float64 { return 3*u*(1-u)*((1-u)*a+u*b) + u*u*u }
			for range 15 {
				u := (lo + hi) / 2
				if bez(u, c[0], c[2]) < f {
					lo = u
				} else {
					hi = u
				}
			}
			f = bez((lo+hi)/2, c[1], c[3])
		}
		z := make([]float64, len(v))
		for j, x := range v {
			z[j] = x + f*(t.values[i+1][j]-x)
		}
		v = z
	}
	return v
}

func (t svgTrack) apply(base affine, ms int) affine {
	v := t.sample(ms)
	if v == nil {
		return base
	}
	m, _ := transform(t.kind, v)
	if t.sum {
		return base.mul(m)
	}
	return m
}

type svgNode struct {
	name                      string
	attr                      map[string]string
	raw, open, close, content string
	kids                      []*svgNode
	tracks                    []svgTrack
	hasOpacity                bool
	baseOpacity               float64
	base                      affine
	animated                  bool
}

var transformRe = regexp.MustCompile("([a-zA-Z]+)\\s*\\(([^)]*)\\)")
var removeTransform = regexp.MustCompile("\\s+transform\\s*=\\s*(?:\"[^\"]*\"|'[^']*')")

// Keep the texture opaque at the animated node. The sampled value replaces
// the presentation attribute or inline style, including an initial opacity=0.
var svgAttribute = regexp.MustCompile(`\s+([^\s=]+)\s*=\s*("[^"]*"|'[^']*')`)

func stripOpacity(open string) string {
	return svgAttribute.ReplaceAllStringFunc(open, func(attr string) string {
		key, _, _ := strings.Cut(attr, "=")
		switch strings.TrimSpace(key) {
		case "opacity":
			return ""
		case "style":
			quote := attr[len(attr)-1]
			return attr[:len(attr)-1] + ";opacity:1" + string(quote)
		}
		return attr
	})
}

func readSVG(dec *xml.Decoder, data []byte, start int64, el xml.StartElement, depth int) (*svgNode, error) {
	if depth > 48 {
		return nil, fmt.Errorf("SVG 嵌套过深")
	}
	n := &svgNode{name: el.Name.Local, attr: map[string]string{}, base: unitMatrix, open: string(data[start:dec.InputOffset()])}
	for _, a := range el.Attr {
		n.attr[a.Name.Local] = a.Value
	}
	for _, s := range strings.Split(n.attr["style"], ";") {
		k, v, ok := strings.Cut(s, ":")
		if ok {
			key := strings.TrimSpace(k)
			if key == "transform" || key == "animation" {
				return nil, fmt.Errorf("不支持 SVG CSS %s", key)
			}
			n.attr[key] = strings.TrimSpace(v)
		}
	}
	for {
		off := dec.InputOffset()
		tok, e := dec.Token()
		if e != nil {
			return nil, e
		}
		switch x := tok.(type) {
		case xml.StartElement:
			ch, e := readSVG(dec, data, off, x, depth+1)
			if e != nil {
				return nil, e
			}
			if ch.name == "animateTransform" || ch.name == "animate" {
				opacity := ch.name == "animate"
				if opacity {
					if n.hasOpacity {
						return nil, fmt.Errorf("同一 SVG 元素仅支持一个 opacity 动画")
					}
					n.baseOpacity = 1
					if raw, ok := n.attr["opacity"]; ok {
						v := opacityValue(raw)
						if len(v) != 1 || v[0] < 0 || v[0] > 1 {
							return nil, fmt.Errorf("SVG 初始 opacity 无效")
						}
						n.baseOpacity = v[0]
					}
					n.open = stripOpacity(n.open)
				}
				t, e := track(ch.attr, opacity, n.baseOpacity)
				if e != nil {
					return nil, e
				}
				n.animated = true
				n.tracks = append(n.tracks, t)
				n.hasOpacity = n.hasOpacity || opacity
			} else {
				n.kids = append(n.kids, ch)
				n.animated = n.animated || ch.animated
			}
		case xml.CharData:
			n.content += string(data[off:dec.InputOffset()])
		case xml.EndElement:
			n.close = string(data[off:dec.InputOffset()])
			n.raw = string(data[start:dec.InputOffset()])
			if n.animated {
				switch n.name {
				case "defs", "style", "animate", "animateTransform", "clipPath", "mask", "linearGradient", "radialGradient", "pattern", "symbol":
					return nil, fmt.Errorf("不支持在 SVG %s 内使用动画", n.name)
				}
				n.open = removeTransform.ReplaceAllString(n.open, "")
				s := n.attr["transform"]
				if strings.Trim(transformRe.ReplaceAllString(s, ""), " ,\n\t") != "" {
					return nil, fmt.Errorf("SVG transform 无效")
				}
				for _, m := range transformRe.FindAllStringSubmatch(s, -1) {
					a, e := transform(m[1], nums(m[2]))
					if e != nil {
						return nil, e
					}
					n.base = n.base.mul(a)
				}
			}
			return n, nil
		}
	}
}

type svgLayer struct {
	source string
	chain  []*svgNode
}

func (n *svgNode) split(prefix, suffix string, chain []*svgNode, layers *[]svgLayer) {
	chain = append(chain, n)
	prefix += n.open
	suffix = n.close + suffix
	block := ""
	flush := func() {
		if block != "" {
			*layers = append(*layers, svgLayer{prefix + block + suffix, append([]*svgNode(nil), chain...)})
			block = ""
		}
	}
	if n.name != "g" && n.name != "svg" {
		block = n.content + " "
	}
	for _, ch := range n.kids {
		if ch.name == "defs" || ch.name == "style" {
			continue
		}
		if ch.animated {
			flush()
			ch.split(prefix, suffix, chain, layers)
		} else {
			block += ch.raw
		}
	}
	flush()
}
func svgOrigin(n *svgNode, box []float64, bounds [4]float64) (float64, float64, error) {
	words := strings.Fields(n.attr["transform-origin"])
	if len(words) == 0 {
		return 0, 0, nil
	}
	if len(words) == 1 {
		words = append(words, "center")
	}
	if words[0] == "top" || words[0] == "bottom" {
		words[0], words[1] = words[1], words[0]
	}
	if n.attr["transform-box"] == "fill-box" {
		box = bounds[:]
	} else if v := n.attr["transform-box"]; v != "" && v != "view-box" {
		return 0, 0, fmt.Errorf("不支持 transform-box %s", v)
	}
	var xy [2]float64
	if len(words) != 2 {
		return 0, 0, fmt.Errorf("transform-origin 需要两个坐标")
	}
	for i, s := range words {
		switch s {
		case "left", "top":
			s = "0%"
		case "right", "bottom":
			s = "100%"
		case "center":
			s = "50%"
		}
		v := nums(strings.TrimSuffix(strings.TrimSuffix(s, "%"), "px"))
		if len(v) != 1 {
			return 0, 0, fmt.Errorf("不支持 transform-origin %s", s)
		}
		xy[i] = v[0]
		if strings.HasSuffix(s, "%") {
			xy[i] = box[i] + v[0]*box[i+2]/100
		} else if n.attr["transform-box"] == "fill-box" {
			xy[i] += box[i]
		}
	}
	return xy[0], xy[1], nil
}
func svgMovie(out io.Writer, data []byte, convert func([]byte, io.Writer) error) error {
	if len(data) > 2<<20 {
		return fmt.Errorf("动态 SVG 最大 2 MiB")
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	var root *svgNode
	for root == nil {
		at := d.InputOffset()
		tok, e := d.Token()
		if e != nil {
			return e
		}
		if el, ok := tok.(xml.StartElement); ok {
			root, e = readSVG(d, data, at, el, 0)
			if e != nil {
				return e
			}
		}
	}
	if root.name != "svg" || !root.animated {
		return fmt.Errorf("未发现有效 SVG 动画")
	}
	for _, ch := range root.kids {
		if ch.name == "defs" || ch.name == "style" {
			root.open += ch.raw
		}
	}
	var layers []svgLayer
	root.split("", "", nil, &layers)
	if len(layers) < 1 || len(layers) > 32 {
		return fmt.Errorf("SVG 有效图层数量须为 1～32")
	}
	duration, period := 0, 0
	hasOpacity := false
	for _, l := range layers {
		for _, n := range l.chain {
			hasOpacity = hasOpacity || n.hasOpacity
			for _, t := range n.tracks {
				if t.count > 0 {
					duration = max(duration, t.begin+t.dur*t.count)
				} else {
					a, b := period, t.dur
					for b != 0 {
						a, b = b, a%b
					}
					if period == 0 {
						period = t.dur
					} else {
						period = period / a * t.dur
					}
					if period > 60000 {
						return fmt.Errorf("SVG 组合周期超过 60 秒")
					}
					duration = max(duration, t.begin)
				}
			}
		}
	}
	loops := 1
	if period > 0 {
		loops = 0
		duration = (duration/period + 1) * period
	}
	if duration <= 0 || duration > 60000 {
		return fmt.Errorf("SVG 时间轴超过 60 秒")
	}
	count := (duration*60 + 999) / 1000
	ends := make([]uint32, count)
	for i := range ends {
		ends[i] = uint32((i + 1) * duration / count)
	}
	var sources bytes.Buffer
	matrices := make([][6]float32, count*len(layers))
	var alpha []byte
	if hasOpacity {
		// Four-byte alignment keeps the following pixel buffers aligned.
		alpha = make([]byte, (len(matrices)+3)&^3)
	}
	w, h := 0, 0
	for j, l := range layers {
		var buf bytes.Buffer
		if e := convert([]byte(l.source), &buf); e != nil {
			return fmt.Errorf("SVG 图层 %d: %w", j, e)
		}
		var info struct {
			Width, Height uint32
			X, Y, W, H    float64
		}
		if err := binary.Read(&buf, binary.LittleEndian, &info); err != nil {
			return err
		}
		x, y := int(info.Width), int(info.Height)
		if x < 1 || y < 1 || x > 8192 || y > 8192 || j > 0 && (w != x || h != y) || sources.Len()+len(l.source)+len(matrices)*24+len(alpha) > 63<<20 {
			return fmt.Errorf("SVG 图层尺寸不一致或过大")
		}
		w, h = x, y
		// Keep the geometry and transform origins independent of texture resolution.
		binary.Write(&sources, binary.LittleEndian, uint32(len(l.source)))
		sources.WriteString(l.source)
		box := nums(root.attr["viewBox"])
		if len(box) == 0 {
			box = []float64{0, 0, float64(w), float64(h)}
		}
		if len(box) != 4 || box[2] <= 0 || box[3] <= 0 {
			return fmt.Errorf("无效 viewBox")
		}
		sx, sy := float64(w)/box[2], float64(h)/box[3]
		if root.attr["preserveAspectRatio"] != "none" {
			sx = math.Min(sx, sy)
			sy = sx
		}
		dx, dy := (float64(w)-box[2]*sx)/2-box[0]*sx, (float64(h)-box[3]*sy)/2-box[1]*sy
		local, inv := affine{sx, 0, 0, sy, dx, dy}, affine{1 / sx, 0, 0, 1 / sy, -dx / sx, -dy / sy}
		bounds := [4]float64{(info.X - dx) / sx, (info.Y - dy) / sy, info.W / sx, info.H / sy}
		for i := range count {
			ms := i * duration / count
			if loops == 1 && i == count-1 {
				ms = duration
			}
			m := local
			opacity := 1.0
			for _, n := range l.chain {
				x, y, e := svgOrigin(n, box, bounds)
				if e != nil {
					return e
				}
				a := n.base
				for _, t := range n.tracks {
					if !t.opacity {
						a = t.apply(a, ms)
					} else if v := t.sample(ms); v != nil {
						opacity *= v[0]
					} else {
						opacity *= n.baseOpacity
					}
				}
				m = m.mul(around(a, x, y))
			}
			if hasOpacity {
				alpha[i*len(layers)+j] = byte(math.Round(opacity * 255))
			}
			for k, v := range m.mul(inv) {
				if math.IsNaN(v) || math.Abs(v) > 1e7 {
					return fmt.Errorf("SVG 变换超限")
				}
				matrices[i*len(layers)+j][k] = float32(v)
			}
		}
	}
	if e := binary.Write(out, binary.LittleEndian, [8]uint32{vectorMagic, uint32(w), uint32(h), uint32(count), uint32(len(layers)), uint32(loops), uint32(len(alpha))}); e != nil {
		return e
	}
	if e := binary.Write(out, binary.LittleEndian, ends); e != nil {
		return e
	}
	if e := binary.Write(out, binary.LittleEndian, matrices); e != nil {
		return e
	}
	if len(alpha) > 0 {
		if _, e := out.Write(alpha); e != nil {
			return e
		}
	}
	_, e := sources.WriteTo(out)
	return e
}
