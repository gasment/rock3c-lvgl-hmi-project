package main

import (
	"context"
	"math"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	cpuUsageEntity        = "panel.cpu_usage"
	cpuTemperatureEntity  = "panel.cpu_temperature"
	gpuTemperatureEntity  = "panel.gpu_temperature"
	memoryUsedEntity      = "panel.memory_used"
	diskUsedEntity        = "panel.disk_used"
	ipv4Entity            = "panel.ipv4_address"
	macEntity             = "panel.mac_address"
	haConnectedEntity     = "panel.ha_api_connected"
	nativeConnectedEntity = "panel.esphome_client_connected"
)

type cpuTimes struct {
	total uint64
	idle  uint64
}

func aggregateCPU(raw string) cpuTimes {
	line, _, _ := strings.Cut(raw, "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return cpuTimes{}
	}
	var result cpuTimes
	// Guest counters are already included in user and nice.
	for index, field := range fields[1:9] {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return cpuTimes{}
		}
		result.total += value
		if index == 3 || index == 4 {
			result.idle += value
		}
	}
	return result
}

func (current cpuTimes) usage(previous cpuTimes) (float64, bool) {
	if previous.total == 0 || current.total <= previous.total {
		return 0, false
	}
	total := current.total - previous.total
	// Linux iowait accounting can decrease between samples.
	idle := min(total, max(current.idle, previous.idle)-previous.idle)
	return math.Round(1000*float64(total-idle)/float64(total)) / 10, true
}

func usedMemoryMB(raw string) (float64, bool) {
	var total, available uint64
	var found bool
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total, _ = strconv.ParseUint(fields[1], 10, 64)
		case "MemAvailable:":
			var err error
			available, err = strconv.ParseUint(fields[1], 10, 64)
			found = err == nil
		}
	}
	if !found || total == 0 || available > total {
		return 0, false
	}
	return math.Round(float64(total-available) * 1024 / 1e6), true
}

func diskUsedGB(path string) (float64, bool) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil || stat.Bsize <= 0 || stat.Blocks < stat.Bfree {
		return 0, false
	}
	bytes := float64(stat.Blocks-stat.Bfree) * float64(stat.Bsize)
	return math.Round(bytes/1e7) / 100, true
}

func defaultInterfaceName(routes string) string {
	var name string
	var best uint64
	for _, line := range strings.Split(routes, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[1] != "00000000" || fields[7] != "00000000" {
			continue
		}
		flags, flagsErr := strconv.ParseUint(fields[3], 16, 64)
		metric, metricErr := strconv.ParseUint(fields[6], 10, 64)
		// An interface route must be up and eligible for forwarding.
		if flagsErr != nil || metricErr != nil || flags&0x1 == 0 || flags&0x200 != 0 {
			continue
		}
		if name == "" || metric < best {
			name, best = fields[0], metric
		}
	}
	return name
}

func defaultNetwork(name string) (ipv4, mac string) {
	if name == "" {
		return "", ""
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return "", ""
	}
	mac = iface.HardwareAddr.String()
	addresses, _ := iface.Addrs()
	for _, addr := range addresses {
		ip, _, err := net.ParseCIDR(addr.String())
		if err != nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsLoopback() {
			continue
		}
		ipv4 = ip.To4().String()
		if !ip.IsLinkLocalUnicast() {
			break
		}
	}
	return ipv4, mac
}

func thermalZoneTemperatures(root string) map[string]float64 {
	zones, _ := filepath.Glob(filepath.Join(root, "thermal_zone*"))
	temperatures := make(map[string]float64, 3)
	for _, zone := range zones {
		typeFile, err := os.ReadFile(filepath.Join(zone, "type"))
		if err != nil {
			continue
		}
		kind := strings.ReplaceAll(strings.TrimSpace(string(typeFile)), "_", "-")
		switch kind {
		case "cpu-thermal", "soc-thermal", "gpu-thermal":
			if milliCelsius, err := readInt(filepath.Join(zone, "temp")); err == nil {
				temperatures[kind] = math.Round(float64(milliCelsius)/100) / 10
			}
		}
	}
	return temperatures
}

func temperatureReading(temperatures map[string]float64, kinds ...string) entity {
	state := entity{"unavailable", object{"unit_of_measurement": "°C", "device_class": "temperature"}}
	for _, kind := range kinds {
		if value, ok := temperatures[kind]; ok {
			state.State = value
			break
		}
	}
	return state
}

func (g *gateway) refreshSystem() {
	const unavailable = "unavailable"
	current := map[string]entity{
		memoryUsedEntity: {unavailable, object{"unit_of_measurement": "MB"}},
		diskUsedEntity:   {unavailable, object{"unit_of_measurement": "GB"}},
		ipv4Entity:       {unavailable, object{}},
		macEntity:        {unavailable, object{}},
	}
	temperatures := thermalZoneTemperatures("/sys/class/thermal")
	current[cpuTemperatureEntity] = temperatureReading(temperatures, "cpu-thermal", "soc-thermal")
	current[gpuTemperatureEntity] = temperatureReading(temperatures, "gpu-thermal")
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		if used, ok := usedMemoryMB(string(raw)); ok {
			current[memoryUsedEntity] = entity{used, object{"unit_of_measurement": "MB"}}
		}
	}
	if used, ok := diskUsedGB(g.data); ok {
		current[diskUsedEntity] = entity{used, object{"unit_of_measurement": "GB"}}
	}
	routes, _ := os.ReadFile("/proc/net/route")
	defaultInterface := defaultInterfaceName(string(routes))
	linkContext, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
	wireless, ethernet := readNetworkLinks("/sys/class/net", defaultInterface, func(name string) wifiLink {
		return readWiFiLink(linkContext, name)
	})
	wireless.speedMbps = g.wifiSpeed.sample(linkContext, wireless, time.Now(), readWiFiSpeed)
	cancel()
	addNetworkLinkStates(current, wireless, ethernet)

	ip, mac := defaultNetwork(defaultInterface)
	if ip != "" {
		current[ipv4Entity] = entity{ip, object{}}
	}
	if mac != "" {
		current[macEntity] = entity{mac, object{}}
	}
	raw, _ := os.ReadFile("/proc/stat")
	sample := aggregateCPU(string(raw))
	cpu := entity{unavailable, object{"unit_of_measurement": "%",
		"memory_used": current[memoryUsedEntity].State, "disk_used": current[diskUsedEntity].State}}
	g.mu.Lock()
	defer g.mu.Unlock()
	if percentage, ok := sample.usage(g.cpuSample); ok {
		cpu.State = percentage
	}
	g.cpuSample = sample
	current[cpuUsageEntity] = cpu
	// Use the existing system sampling cycle to notify subscribers even if CPU and RAM are unchanged.
	current[panelRuntimeEntity] = g.panel.runtimeEntity(time.Now())
	clockChanged := g.maintainHistoryLocked(time.Now())
	if !reflect.DeepEqual(g.system, current) {
		g.system = current
		g.publishLocalLocked(current, wifiSwitchEntity)
	} else if clockChanged {
		g.notify()
	}
}

func (g *gateway) setNativeConnected(connected bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.nativeConnected != connected {
		g.nativeConnected = connected
		g.publishLocalLocked(nil, nativeConnectedEntity)
	}
}
