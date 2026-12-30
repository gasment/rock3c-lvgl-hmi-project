package main

import (
	"context"
	"encoding/binary"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type inputDevice struct {
	path, name string
	types      []string
	activity   string
}

func inputDevices() []inputDevice {
	paths, _ := filepath.Glob("/sys/class/input/event*")
	devices := make([]inputDevice, 0, len(paths))
	for _, path := range paths {
		node := filepath.Base(path)
		id := readTrimmed(filepath.Join(path, "dev"))
		if id == "" {
			continue
		}
		device := inputDevice{path: "/dev/input/" + node, name: readTrimmed(filepath.Join(path, "device/name"))}
		if device.name == "" {
			device.name = node
		}
		properties := "\n" + readTrimmed("/run/udev/data/c"+id) + "\n"
		for _, kind := range []struct{ key, label string }{
			{"TOUCHSCREEN", "触摸屏"}, {"TOUCHPAD", "触控板"}, {"KEYBOARD", "键盘"},
			{"MOUSE", "鼠标"}, {"TABLET", "数位板"}, {"JOYSTICK", "游戏控制器"},
		} {
			if strings.Contains(properties, "\nE:ID_INPUT_"+kind.key+"=1\n") {
				device.types = append(device.types, kind.label)
			}
		}
		device.activity = inputActivity(properties)
		devices = append(devices, device)
	}
	return devices
}

func inputActivity(properties string) string {
	for _, kind := range []string{"touchscreen", "keyboard", "mouse"} {
		if strings.Contains(properties, "\nE:"+inputActivityProperty+"="+kind+"\n") {
			return kind
		}
	}
	return ""
}

func (g *gateway) detectedInput() []peripheral {
	devices := inputDevices()
	rows := make([]peripheral, 0, len(devices))
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, device := range devices {
		kinds := device.types
		if len(kinds) == 0 {
			kinds = []string{"其他输入"}
		}
		detail := device.path + " · " + strings.Join(kinds, "、")
		if device.activity != "" {
			status := g.inputMonitors[device.path]
			if status == "" {
				status = "等待监听"
			}
			detail += " · " + status
		} else {
			detail += " · 仅检测"
		}
		rows = append(rows, peripheral{device.name, detail})
	}
	return rows
}

func (g *gateway) pollInputDevices(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	workers := make(map[string]context.CancelFunc)
	for {
		present := make(map[string]bool)
		for _, device := range inputDevices() {
			if device.activity == "" {
				continue
			}
			present[device.path] = true
			if workers[device.path] == nil {
				workerCtx, cancel := context.WithCancel(ctx)
				workers[device.path] = cancel
				go g.monitorInput(workerCtx, device)
			}
		}
		for path, cancel := range workers {
			if !present[path] {
				cancel()
				delete(workers, path)
				g.mu.Lock()
				delete(g.inputMonitors, path)
				g.mu.Unlock()
			}
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

func (g *gateway) monitorInput(ctx context.Context, device inputDevice) {
	path := device.path
	for ctx.Err() == nil {
		fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		status := "监听中"
		if err != nil {
			status = "设备不可读"
			if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
				status = "缺少读取权限"
			}
		}
		g.mu.Lock()
		if ctx.Err() == nil {
			if g.inputMonitors == nil {
				g.inputMonitors = make(map[string]string)
			}
			g.inputMonitors[path] = status
		}
		g.mu.Unlock()
		if err == nil {
			readInputEvents(ctx, fd, device.activity, func(now time.Time, press bool) {
				g.recordDeviceInput(now, press, device.activity == "touchscreen")
			})
			unix.Close(fd)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// The record ends with the event type, code and value after two native time fields.
type inputEvent struct {
	time  unix.Timeval
	kind  uint16
	code  uint16
	value int32
}

const (
	eventSync       = 0
	eventKey        = 1
	eventRelative   = 2
	eventAbsolute   = 3
	syncReport      = 0
	syncDropped     = 3
	buttonTouch     = 0x14a
	touchSlot       = 0x2f
	touchTrackingID = 0x39
)

type touchContacts struct {
	slots  map[int32]bool
	slot   int32
	button bool
	active bool
}

func (c *touchContacts) frame(kind, code uint16, value int32) (activity, press bool) {
	switch {
	case kind == eventKey && code == buttonTouch:
		c.button = value != 0
	case kind == eventAbsolute && code == touchSlot:
		c.slot = value
	case kind == eventAbsolute && code == touchTrackingID:
		if value < 0 {
			delete(c.slots, c.slot)
		} else {
			if c.slots == nil {
				c.slots = make(map[int32]bool)
			}
			c.slots[c.slot] = true
		}
	case kind == eventSync && code == syncReport:
		down := c.button || len(c.slots) != 0
		activity, press = down || c.active, down && !c.active
		c.active = down
	}
	return activity, press
}

func keyboardActivity(kind, code uint16, value int32) (activity, wake, immediate bool) {
	// Main keyboard, keypad, navigation, and extended function keys.
	// Power, sleep, multimedia and other consumer controls are outside these ranges.
	ordinaryKey := code >= 1 && code <= 83 || code >= 85 && code <= 98 ||
		code >= 100 && code <= 111 || code >= 183 && code <= 194
	if kind == eventKey && ordinaryKey {
		return true, value == 1, value == 1
	}
	return false, false, false
}

func mouseActivity(kind, code uint16, value int32) (activity, wake, immediate bool) {
	if kind == eventKey && code >= 0x110 && code <= 0x117 {
		return true, value == 1, value == 1
	}
	if kind == eventRelative && value != 0 {
		switch code {
		case 0, 1, 6, 8, 11, 12: // X, Y and horizontal/vertical wheels, including high resolution.
			return true, true, false
		}
	}
	return false, false, false
}

func readInputEvents(ctx context.Context, fd int, deviceKind string, report func(time.Time, bool)) {
	size := binary.Size(inputEvent{})
	buffer := make([]byte, size*32)
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	var contacts touchContacts
	var last time.Time
	for ctx.Err() == nil {
		ready, err := unix.Poll(poll, 250)
		switch {
		case errors.Is(err, unix.EINTR):
			continue
		case err != nil || poll[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0:
			return
		case ready == 0:
			if contacts.active {
				last = time.Now()
				report(last, false)
			}
			continue
		}
		n, err := unix.Read(fd, buffer)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n == 0 {
			return
		}
		now := time.Now()
		for offset := 0; offset+size <= n; offset += size {
			fields := buffer[offset+size-8 : offset+size]
			kind := binary.NativeEndian.Uint16(fields)
			code := binary.NativeEndian.Uint16(fields[2:])
			if kind == eventSync && code == syncDropped {
				// Reopen the stream after an overrun to discard incomplete packets.
				return
			}
			value := int32(binary.NativeEndian.Uint32(fields[4:]))
			var activity, wake, immediate bool
			switch deviceKind {
			case "touchscreen":
				activity, wake = contacts.frame(kind, code, value)
				immediate = wake || !contacts.active
			case "keyboard":
				activity, wake, immediate = keyboardActivity(kind, code, value)
			case "mouse":
				activity, wake, immediate = mouseActivity(kind, code, value)
			}
			if activity && (immediate || now.Sub(last) >= 250*time.Millisecond) && ctx.Err() == nil {
				last = now
				report(now, wake)
			}
		}
	}
}
