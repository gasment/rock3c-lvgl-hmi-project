package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"slices"

	"rock3c_lvgl_hmi/backend/scene"
)

// tools/hmi3d emits a little-endian, packed mesh followed in v2 by a
// device table and optional baked visibility. Validate before publishing
// the immutable bytes, without allocating a second mesh.
func modelMagic(b []byte) bool {
	return len(b) >= 8 && (string(b[:8]) == "HMI3D001" || string(b[:8]) == "HMI3D002")
}

var modelIDPattern = regexp.MustCompile("^[a-z][a-z0-9_]{0,30}$")

func modelID(b []byte) string {
	raw := bytes.TrimRight(b[:32], "\x00")
	if !modelIDPattern.Match(raw) {
		return ""
	}
	return string(raw)
}

func modelUint(b []byte) int { return int(binary.LittleEndian.Uint32(b)) }
func modelFloat(b []byte) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
}
func modelVector(b []byte) bool {
	for i := 0; i < 12; i += 4 {
		if !(math.Abs(modelFloat(b[i:])) < 1e5) {
			return false
		}
	}
	return true
}
func modelUnit(b []byte) bool {
	x, y, z := modelFloat(b), modelFloat(b[4:]), modelFloat(b[8:])
	return math.Abs(math.Sqrt(x*x+y*y+z*z)-1) <= .0011
}

func inspectModel(data []byte) (*scene.ModelAsset, error) {
	if len(data) < 44 || !modelMagic(data) {
		return nil, fmt.Errorf("需要经离线转换的 HMI3D001 或 HMI3D002 文件")
	}
	n, ni, ng, nv := modelUint(data[8:]), modelUint(data[12:]), modelUint(data[16:]), modelUint(data[20:])
	r, initial := modelFloat(data[36:]), modelUint(data[40:])
	if n < 3 || n > 1_000_000 || ni < 3 || ni > 6_000_000 || ni%3 != 0 || ng < 1 || ng > 256 || nv < 1 || nv > 64 ||
		initial < 0 || initial >= nv || !modelVector(data[24:]) || !(r > 1e-6 && r < 1e5) {
		return nil, fmt.Errorf("模型数量、边界或初始视角无效")
	}
	viewStart := 44 + 20*ng
	vertexStart := viewStart + 40*nv
	indexStart := vertexStart + 20*n
	end := indexStart + 4*ni
	if end > len(data) || len(data) > 64<<20 {
		return nil, fmt.Errorf("模型数据长度无效")
	}
	out := &scene.ModelAsset{Bytes: len(data), Vertices: n, Views: make([]string, 0, nv), Devices: []scene.ModelDevice{}}
	for i := viewStart; i < vertexStart; i += 40 {
		name := modelID(data[i:])
		yaw, pitch := modelFloat(data[i+32:]), modelFloat(data[i+36:])
		if name == "" || slices.Contains(out.Views, name) || !(math.Abs(yaw) <= math.MaxFloat32 && pitch >= 0 && pitch <= 90) {
			return nil, fmt.Errorf("模型视角名称或角度无效")
		}
		out.Views = append(out.Views, name)
	}
	out.Initial = out.Views[initial]
	if data[7] == '2' {
		if err := inspectDevices(data[end:], n, out); err != nil {
			return nil, err
		}
	} else if end != len(data) {
		return nil, fmt.Errorf("HMI3D001 不支持附加数据")
	}

	pivot := [3]float64{modelFloat(data[24:]), modelFloat(data[28:]), modelFloat(data[32:])}
	vertices := data[vertexStart:indexStart]
	for i := 0; i < len(vertices); i += 20 {
		v := vertices[i : i+20]
		for axis, x := range pivot {
			if !(math.Abs(modelFloat(v[4*axis:])-x) <= 1.001*r) {
				return nil, fmt.Errorf("顶点 %d 超出模型边界", i/20)
			}
		}
		x, y, z := int(int8(v[12])), int(int8(v[13])), int(int8(v[14]))
		length := x*x + y*y + z*z
		if length < 125*125 || length > 129*129 || v[15] != 0 || int(v[19]>>1) > len(out.Devices) {
			return nil, fmt.Errorf("顶点 %d 的法线或设备标记无效", i/20)
		}
	}
	indices := data[indexStart:end]
	next := 0
	for i := 0; i < ng; i++ {
		group := data[44+20*i:]
		start, count := modelUint(group), modelUint(group[4:])
		if start != next || count < 3 || count > ni-next || count%3 != 0 ||
			(i == 0 && !bytes.Equal(group[8:20], make([]byte, 12))) || (i > 0 && !modelUnit(group[8:])) {
			return nil, fmt.Errorf("模型绘制组 %d 的范围或外法线无效", i)
		}
		next += count
		doubleSided := false
		var flags byte
		for j := start; j < next; j++ {
			idx := modelUint(indices[4*j:])
			if idx < 0 || idx >= n {
				return nil, fmt.Errorf("顶点索引越界")
			}
			f := vertices[20*idx+19]
			if j%3 == 0 {
				flags = f
				if flags&1 == 0 {
					doubleSided = true
				} else if doubleSided {
					return nil, fmt.Errorf("模型背面剔除批次不连续")
				}
			} else if flags != f {
				return nil, fmt.Errorf("三角形顶点的设备或剔除标记不一致")
			}
		}
	}
	if next != ni {
		return nil, fmt.Errorf("模型绘制组不完整")
	}
	return out, nil
}

func inspectDevices(b []byte, vertices int, out *scene.ModelAsset) error {
	if len(b) < 4 || modelUint(b) < 0 || modelUint(b) > 8 {
		return fmt.Errorf("模型设备表缺失或超过 8 个设备")
	}
	count := modelUint(b)
	b = b[4:]
	stride := 2
	for i := 0; i < count; i++ {
		if len(b) < 44 {
			return fmt.Errorf("模型设备表截断")
		}
		id := modelID(b)
		nl, na, nf := modelUint(b[32:]), modelUint(b[36:]), modelUint(b[40:])
		b = b[44:]
		if id == "" || nl < 0 || nl > 4 || na < 0 || na > 4 || nf < 0 || nf > 1 || len(b) < 28*nl+44*na+92*nf {
			return fmt.Errorf("模型设备 %d 名称或数据长度无效", i)
		}
		for _, old := range out.Devices {
			if old.ID == id {
				return fmt.Errorf("模型设备 %s 重复", id)
			}
		}
		d := scene.ModelDevice{ID: id, Lights: nl, Flows: nf, Anchors: make([]string, 0, na)}
		stride += nl
		for range nl {
			gain := modelFloat(b[24:])
			if !modelVector(b) || !(gain >= 0 && gain < 1e5) {
				return fmt.Errorf("%s 光源无效", id)
			}
			for k := 12; k < 24; k += 4 {
				if c := modelFloat(b[k:]); !(c >= 0 && c <= 1) {
					return fmt.Errorf("%s 光色无效", id)
				}
			}
			b = b[28:]
		}
		for range na {
			name := modelID(b)
			if name == "" || slices.Contains(d.Anchors, name) || !modelVector(b[32:]) {
				return fmt.Errorf("%s 热点无效或重复", id)
			}
			d.Anchors = append(d.Anchors, name)
			b = b[44:]
		}
		if nf == 1 {
			w1, w2, lanes := modelFloat(b[80:]), modelFloat(b[84:]), modelUint(b[88:])
			if modelID(b) == "" || !modelVector(b[32:]) || !modelVector(b[44:]) || !modelVector(b[56:]) ||
				!modelUnit(b[68:]) || !(w1 > 0 && w1 < 1e4 && w2 > 0 && w2 < 1e4) || lanes < 1 || lanes > 64 {
				return fmt.Errorf("%s 风带无效", id)
			}
			b = b[92:]
		}
		out.Devices = append(out.Devices, d)
	}
	if len(b) != 0 && (len(b) != 16+vertices*stride || string(b[:8]) != "VISIB001" || modelUint(b[8:]) != vertices || modelUint(b[12:]) != stride) {
		return fmt.Errorf("模型可见性表不匹配")
	}
	return nil
}
