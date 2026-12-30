package npu

import (
	"os"
	"path/filepath"
	"strings"
)

type Status struct {
	Available bool   `json:"available"`
	Enabled   bool   `json:"enabled"`
	Driver    string `json:"driver"`
	Device    string `json:"device"`
	Runtime   string `json:"runtime"`
	Detail    string `json:"detail"`
}

const library = "/lib/aarch64-linux-gnu/librknnrt.so"

// Detect checks prerequisites without starting a model or taking a DRM lease.
// Only a successful Score verifies that the vendor runtime can run the graph.
func Detect() Status { return detect("/", compiled) }

func detect(root string, supported bool) Status {
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(root, name))
		return strings.Trim(string(b), "\x00\n\r ")
	}
	state := read("/proc/device-tree/npu@fde40000/status")
	s := Status{Enabled: state == "okay" || state == "ok"}
	const base = "/sys/bus/platform/devices/fde40000.npu"
	if target, err := filepath.EvalSymlinks(filepath.Join(root, base, "driver")); err == nil {
		s.Driver = strings.TrimSpace(filepath.Base(target) + " " + read("/sys/module/rknpu/version"))
	}
	if target, err := filepath.EvalSymlinks(filepath.Join(root, library)); err == nil {
		if fi, err := os.Stat(target); err == nil && fi.Mode().IsRegular() {
			s.Runtime = filepath.Base(target)
		}
	}
	// DRM numbering can change after adding the RKNPU device.
	nodes, _ := filepath.Glob(filepath.Join(root, base, "drm/renderD[0-9]*"))
	accessible := false
	for _, node := range nodes {
		device := filepath.Join("/dev/dri", filepath.Base(node))
		path := filepath.Join(root, device)
		if _, err := os.Stat(path); err == nil {
			s.Device = device
			if readWrite(path) {
				accessible = true
				break
			}
		}
	}
	switch {
	case state == "":
		s.Detail = "未找到 RK3566 NPU 设备树节点"
	case !s.Enabled:
		s.Detail = "NPU 设备树未启用"
	case s.Driver == "":
		s.Detail = "NPU 驱动未绑定"
	case s.Device == "":
		s.Detail = "未发现 NPU 渲染节点"
	case !accessible:
		s.Detail = "当前服务无权访问 NPU 渲染节点"
	case s.Runtime == "":
		s.Detail = "未找到 RKNN 运行库"
	case !supported:
		s.Detail = "当前程序未编入 RK3566 推理支持"
	default:
		s.Available = true
		s.Detail = "NPU 推理环境就绪"
	}
	return s
}
