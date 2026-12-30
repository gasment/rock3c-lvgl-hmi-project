package main

import (
	"strconv"
	"strings"
)

func validHAEntityID(id string) bool {
	return serviceID.MatchString(strings.TrimSpace(id))
}

func (g *gateway) haEntity(id string) (entity, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	value, ok := g.remote[id]
	return value, ok
}

func sensorNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func attributeNumber(attributes object, key string) (float64, bool) {
	if attributes == nil {
		return 0, false
	}
	return sensorNumber(attributes[key])
}

func (g *gateway) haRadarReading(id string) radarReading {
	value, ok := g.haEntity(id)
	if !ok {
		return radarReading{Status: "error", Error: "HA 雷达实体不可用"}
	}
	var active bool
	switch state := value.State.(type) {
	case bool:
		active = state
	case string:
		switch strings.ToLower(strings.TrimSpace(state)) {
		case "on", "true", "1":
			active = true
		case "off", "false", "0":
			active = false
		default:
			return radarReading{Status: "error", Error: "HA 雷达实体不是有效 binary_sensor 状态"}
		}
	default:
		return radarReading{Status: "error", Error: "HA 雷达实体不是有效 binary_sensor 状态"}
	}
	return radarReading{Status: "ready", Targets: &radarTargets{Occupancy: active}}
}

func (g *gateway) haNumericValue(id string) (float64, bool) {
	value, ok := g.haEntity(id)
	if !ok {
		return 0, false
	}
	n, ok := sensorNumber(value.State)
	return n, ok && finite(n)
}

// Keep a small routing snapshot under g.mu. HA delivery already holds g.mu
// and must never take the sensor locks (settings acquire them in reverse).
type sensorRoute struct {
	ids     [2]string
	pending uint8
}

func (g *gateway) routeSensor(route *sensorRoute, source string, ids ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	*route = sensorRoute{}
	if source == "ha" {
		copy(route.ids[:], ids)
		route.pending = 3
	}
}

// An empty ID means a full refresh, including disconnects and reconnects.
func (s *sensorRoute) wake(id string, wake chan struct{}) {
	var mask uint8
	for i, entity := range s.ids {
		if entity != "" && (id == "" || id == entity) {
			mask |= 1 << i
		}
	}
	if mask != 0 {
		s.pending |= mask
		signalUpdate(wake)
	}
}

func (g *gateway) wakeHASensors(id string) {
	g.lightSensor.route.wake(id, g.lightSensor.wake)
	g.climateSensor.route.wake(id, g.climateSensor.wake)
	g.radarSensor.route.wake(id, g.radarSensor.wake)
}

// Called with the sensor lock. Consume any queued configuration wake together
// with this sample. A later update queues another sample, even during I/O.
func (g *gateway) beginSample(route *sensorRoute, wake chan struct{}) uint8 {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-wake:
	default:
	}
	mask := route.pending
	route.pending = 0
	if mask == 0 {
		return 3 // startup, local timer, or a configuration change
	}
	return mask
}
