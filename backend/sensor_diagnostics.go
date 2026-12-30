package main

import (
	"net/http"
	"time"
)

// Owned by the corresponding sensor lock. Never include counters in entity
// snapshots: a new UART frame must not wake bindings or the renderer.
type sensorDiagnostics struct {
	Samples      uint64 `json:"samples"`
	Failures     uint64 `json:"failures"`
	Consecutive  uint64 `json:"consecutive_failures"`
	Skipped      uint64 `json:"filtered_out"`
	LastAttempt  int64  `json:"last_attempt_ms"`
	LastSuccess  int64  `json:"last_success_ms"`
	LastInterval int64  `json:"last_interval_ms"`
	LastFailure  int64  `json:"last_failure_ms"`
	LastError    string `json:"last_error,omitempty"`
	last         time.Time
}

func (d *sensorDiagnostics) record(now time.Time, failure string, skipped bool) {
	if !d.last.IsZero() {
		d.LastInterval = now.Sub(d.last).Milliseconds()
	}
	d.last = now
	d.LastAttempt = now.UnixMilli()
	d.Samples++
	if failure != "" {
		d.Failures++
		d.Consecutive++
		d.LastError = failure
		d.LastFailure = d.LastAttempt
		return
	}
	d.Consecutive = 0
	d.LastSuccess = d.LastAttempt
	if skipped {
		d.Skipped++
	}
}

func (g *gateway) sensorDiagnostics(w http.ResponseWriter, _ *http.Request) {
	l, c, r := &g.lightSensor, &g.climateSensor, &g.radarSensor
	l.mu.Lock()
	light := l.stats
	l.mu.Unlock()
	c.mu.Lock()
	temp, humidity := c.temperatureStats, c.humidityStats
	c.mu.Unlock()
	r.mu.Lock()
	radar := r.stats
	r.mu.Unlock()
	jsonResponse(w, 200, object{"light": light, "temperature": temp, "humidity": humidity, "radar": radar})
}
