package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"time"
)

// The gateway lock protects the registry and the corresponding live values.
// A persisted fingerprint can establish continuity, never supply a value.
type entityHistory struct {
	store          *historyStore
	entries        map[string]*localObservation
	started, clock time.Time
}

type localObservation struct {
	value entity
	entityTimes
	changed, updated time.Time
	confirmed        bool
	awaitClock       bool
	record           historyRecord
}

func (g *gateway) startEntityHistory() {
	store := openHistoryStore(g.data)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	g.history = entityHistory{store: store, started: now, clock: now}
	for id := range store.loaded {
		if strings.HasPrefix(id, "panel.input_gpio") || strings.HasPrefix(id, "panel.output_gpio") {
			if _, ok := g.gpioEntities[id]; !ok {
				g.history.forget(id)
			}
		}
	}
	g.observeLocalLocked(g.snapshotWithHALocked(nil, false)["entities"].(map[string]entity), now)
}

func (g *gateway) stopEntityHistory() error {
	g.mu.Lock()
	store := g.history.store
	g.history.store = nil
	g.mu.Unlock()
	if store != nil {
		return store.close()
	}
	return nil
}

func (h *entityHistory) forget(id string) {
	delete(h.entries, id)
	if h.store != nil {
		delete(h.store.loaded, id)
		h.store.put(id, historyRecord{}, true)
	}
}

// Record before notifications can coalesce. A provider ID materializes the
// same group of related synthetic entities used by targeted action reads.
func (g *gateway) publishLocalLocked(values map[string]entity, providers ...string) {
	now := time.Now()
	g.observeLocalLocked(values, now)
	if len(providers) > 0 {
		group := make(map[string]entity)
		for _, id := range providers {
			g.addPanelEntitiesLocked(group, id)
		}
		g.observeLocalLocked(group, now)
	}
	g.notify()
}

func (g *gateway) observeLocalLocked(values map[string]entity, now time.Time) {
	for id, v := range values {
		g.observeLocalEntityLocked(id, v, now)
	}
}

func (g *gateway) localTimesLocked(id string, v entity) entityTimes {
	// The two clocks are synthesized at read time. All other production
	// values are published under this lock, so readers need only a lookup.
	if g.history.store != nil && id != panelDateTimeEntity && id != panelRuntimeEntity {
		if e := g.history.entries[id]; e != nil {
			return e.entityTimes
		}
	}
	return g.observeLocalEntityLocked(id, v, time.Now())
}

func (g *gateway) initialPlaceholder(id string, v entity, now time.Time) bool {
	if now.Sub(g.history.started) >= 30*time.Second {
		return false
	}
	if v.State == "unavailable" || v.State == "unknown" {
		return true
	}
	switch id {
	case wifiSwitchEntity:
		_, sampled := g.system[wifiConnectedEntity]
		return !sampled
	case haConnectedEntity:
		return g.haState == "connecting" || g.haState == "disabled" && g.config.HAURL != ""
	case nativeConnectedEntity:
		return g.config.NativeEnabled && !g.nativeConnected
	case themeCurrentEntity:
		return g.displayPrefs.Theme == "auto" && g.displayPrefs.Source == "sensor" && g.light.Filtered == nil
	}
	return false
}

func historyFingerprint(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(b)
	return hex.EncodeToString(digest[:])
}

func (g *gateway) observeLocalEntityLocked(id string, v entity, now time.Time) entityTimes {
	h := &g.history
	e := h.entries[id]
	if e == nil {
		if h.entries == nil {
			h.entries = make(map[string]*localObservation)
		}
		e = &localObservation{}
		h.entries[id] = e
	}
	confirm := !e.confirmed && !g.initialPlaceholder(id, v, now)
	same := !e.changed.IsZero() && reflect.DeepEqual(e.value.State, v.State)
	unchanged := same && reflect.DeepEqual(e.value.Attributes, v.Attributes)
	if !confirm && unchanged {
		return e.entityTimes
	}
	e.value = v
	if !unchanged {
		e.updated = now
	}
	if !same {
		e.changed = now
	}
	if confirm {
		e.confirmed = true
	}
	if h.store != nil && e.confirmed && v.State != nil && id != panelDateTimeEntity && id != panelRuntimeEntity && id != assistantInput && id != assistantOutput {
		if !same || confirm {
			e.record.State = historyFingerprint(v.State)
		}
		e.record.Attributes = historyFingerprint(v.Attributes)
		if confirm {
			if saved, ok := h.store.loaded[id]; ok {
				if saved.State == e.record.State {
					e.changed, _ = time.Parse(time.RFC3339Nano, saved.Changed)
					if saved.Attributes == e.record.Attributes {
						e.updated, _ = time.Parse(time.RFC3339Nano, saved.Updated)
					} else {
						e.updated = now
					}
				} else {
					e.changed, e.updated = now, now
				}
			}
			delete(h.store.loaded, id)
		}
	} else {
		e.record = historyRecord{}
	}
	h.stamp(id, e, now)
	return e.entityTimes
}

// Sampled measurements are checkpointed less often than controls and GPIO.
func fastHistory(id string) bool {
	switch id {
	case cpuUsageEntity, cpuTemperatureEntity, gpuTemperatureEntity, memoryUsedEntity, diskUsedEntity,
		temperatureEntity, humidityEntity, illuminanceEntity, radarOccupancyEntity, radarMovingEntity,
		radarStillEntity, wifiSignalEntity, wifiSpeedEntity, wifiRxRateEntity, wifiTxRateEntity, ethSpeedEntity,
		levelEntity, nativeLightEntity, captureStatusEntity:
		return false
	}
	return true
}

func (h *entityHistory) stamp(id string, e *localObservation, now time.Time) {
	// Persisted times lack a monotonic component. Keep them intact when a
	// booting board's RTC is behind, but never publish a negative age.
	changed, updated := e.changed.Round(0), e.updated.Round(0)
	e.awaitClock = changed.After(now) || updated.After(now) || now.Year() < 2000
	if changed.After(now) {
		changed = now
	}
	if updated.After(now) {
		updated = now
	}
	if updated.Before(changed) {
		updated = changed
	}
	e.entityTimes = entityTimes{changed.UTC().Format(time.RFC3339Nano), updated.UTC().Format(time.RFC3339Nano)}
	if h.store == nil || e.record.State == "" || e.record.Attributes == "" || e.awaitClock {
		return
	}
	e.record.entityTimes = e.entityTimes
	h.store.put(id, e.record, fastHistory(id))
}

// Reuse the system poll. Only on a wall clock jump do we rebase process
// observations by monotonic elapsed time. Restored UTC instants stay absolute.
func (g *gateway) maintainHistoryLocked(now time.Time) bool {
	h := &g.history
	if h.store == nil {
		return false
	}
	skew := now.Round(0).Sub(h.clock.Round(0)) - now.Sub(h.clock)
	h.clock = now
	rebase := skew.Abs() > time.Second
	dirty := false
	for id, e := range h.entries {
		before := e.entityTimes
		if !e.confirmed {
			g.observeLocalEntityLocked(id, e.value, now)
		}
		if rebase {
			e.rebase(now, now.Sub(e.changed), now.Sub(e.updated))
		}
		if rebase || e.awaitClock && now.Year() >= 2000 && !e.changed.After(now) && !e.updated.After(now) {
			h.stamp(id, e, now)
		}
		dirty = dirty || e.entityTimes != before
	}
	return dirty
}

func (e *localObservation) rebase(now time.Time, changedAge, updatedAge time.Duration) {
	// A restored UTC timestamp has no monotonic component. Its computed
	// age is a wall duration, so leave it absolute even across a second jump.
	if e.changed != e.changed.Round(0) {
		e.changed = now.Add(-changedAge)
	}
	if e.updated != e.updated.Round(0) {
		e.updated = now.Add(-updatedAge)
	}
}
