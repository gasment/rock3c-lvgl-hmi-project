package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type peripheral struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

type i2cBus struct {
	Number     int      `json:"number"`
	Name       string   `json:"name"`
	Registered []string `json:"registered"`
	Scanned    []string `json:"scanned"`
	CanScan    bool     `json:"can_scan"`
}

func readTrimmed(path string) string {
	raw, _ := os.ReadFile(path)
	return strings.TrimSpace(string(raw))
}

func displayDevices() []peripheral {
	displays := []peripheral{}
	statuses, _ := filepath.Glob("/sys/class/drm/card*-*/status")
	for _, path := range statuses {
		status := readTrimmed(path)
		if status != "connected" {
			continue
		}
		dir := filepath.Dir(path)
		modes := strings.Fields(readTrimmed(filepath.Join(dir, "modes")))
		displays = append(displays, peripheral{filepath.Base(dir), strings.Join(modes, "、")})
	}
	return displays
}

func i2cBuses() []i2cBus {
	root := "/sys/bus/i2c/devices"
	names, _ := os.ReadDir(root)
	addresses := map[int][]string{}
	for _, entry := range names {
		bus, address, found := strings.Cut(entry.Name(), "-")
		n, err := strconv.Atoi(bus)
		if !found || err != nil || len(address) != 4 {
			continue
		}
		value, err := strconv.ParseUint(address, 16, 16)
		if err == nil {
			addresses[n] = append(addresses[n], fmt.Sprintf("0x%02X", value))
		}
	}
	buses := []i2cBus{}
	for _, entry := range names {
		prefix, ok := strings.CutPrefix(entry.Name(), "i2c-")
		n, err := strconv.Atoi(prefix)
		if !ok || err != nil {
			continue
		}
		name := readTrimmed(filepath.Join(root, entry.Name(), "name"))
		registered := addresses[n]
		_, devErr := os.Stat("/dev/" + entry.Name())
		buses = append(buses, i2cBus{Number: n, Name: name, Registered: registered, CanScan: devErr == nil && len(registered) == 0})
	}
	sort.Slice(buses, func(i, j int) bool { return buses[i].Number < buses[j].Number })
	return buses
}

func (g *gateway) detectedI2C() []i2cBus {
	buses := i2cBuses()
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := range buses {
		if buses[i].CanScan {
			buses[i].Scanned = g.i2cResults[buses[i].Number]
		}
	}
	return buses
}

func scanAddresses(output string) []string {
	addresses := []string{}
	for _, line := range strings.Split(output, "\n") {
		row, cells, found := strings.Cut(line, ":")
		base, err := strconv.ParseUint(strings.TrimSpace(row), 16, 8)
		if !found || err != nil || base > 0x70 {
			continue
		}
		for column, field := range strings.Fields(cells) {
			// The scan uses 0x08–0x77. i2cdetect leaves cells outside the range blank.
			address := base + uint64(column)
			if base == 0 {
				address += 8
			}
			if strings.EqualFold(field, fmt.Sprintf("%02x", address)) {
				addresses = append(addresses, fmt.Sprintf("0x%02X", address))
			}
		}
	}
	return addresses
}

func (g *gateway) scanI2C(w http.ResponseWriter, r *http.Request) {
	var input struct{ Bus *int }
	if !decode(w, r, &input) {
		return
	}
	if input.Bus == nil {
		failure(w, 400, "请选择 I²C 总线")
		return
	}
	g.i2cScan.Lock()
	defer g.i2cScan.Unlock()
	for _, bus := range i2cBuses() {
		if bus.Number != *input.Bus || !bus.CanScan {
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		// Match the default probe selection used by i2cdetect -y on the board.
		cmd := exec.CommandContext(ctx, "/usr/sbin/i2cdetect", "-y", strconv.Itoa(bus.Number))
		output, err := cmd.CombinedOutput()
		if err != nil {
			failure(w, 409, "I²C 扫描失败 "+strings.TrimSpace(string(output)))
			return
		}
		addresses := scanAddresses(string(output))
		g.mu.Lock()
		if g.i2cResults == nil {
			g.i2cResults = make(map[int][]string)
		}
		g.i2cResults[bus.Number] = addresses
		g.mu.Unlock()
		jsonResponse(w, 200, object{"bus": bus.Number, "addresses": addresses})
		return
	}
	failure(w, 409, "此总线不可扫描。已有内核设备的总线仅显示登记地址")
}

func uartActivity() ([]peripheral, bool) {
	return readUARTActivity(uartActivityFile)
}

func readUARTActivity(path string) ([]peripheral, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return []peripheral{}, false
	}
	devices := []peripheral{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		devices = append(devices, peripheral{"/dev/ttyS" + fields[0], "TX " + fields[1] + " / RX " + fields[2]})
	}
	return devices, true
}

func audioOutputs() []peripheral {
	devices := []peripheral{}
	for _, line := range strings.Split(readTrimmed("/proc/asound/pcm"), "\n") {
		id, name, ok := strings.Cut(line, ":")
		if !ok || !strings.Contains(name, "playback ") {
			continue
		}
		card, pcm, ok := strings.Cut(id, "-")
		cardNumber, cardErr := strconv.Atoi(card)
		pcmNumber, pcmErr := strconv.Atoi(pcm)
		if ok && cardErr == nil && pcmErr == nil {
			devices = append(devices, peripheral{fmt.Sprintf("hw:%d,%d", cardNumber, pcmNumber), strings.TrimSpace(name)})
		}
	}
	return devices
}
