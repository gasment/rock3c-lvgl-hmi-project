package main

import (
	"time"

	"rock3c_lvgl_hmi/backend/binding"
)

const panelDateTimeEntity = "panel.datetime"

// All fields come from one instant, including at midnight and DST changes.
func panelDateTime(now time.Time) entity {
	year, month, day := now.Date()
	h, m, s := now.Clock()
	return entity{now.Unix(), object{
		"friendly_name": "本机日期时间", "unit_of_measurement": "s",
		"year": year, "month": int(month), "day": day,
		"hour": h, "minute": m, "second": s, "weekday": (int(now.Weekday())+6)%7 + 1,
	}}
}

// One timer per interested stream. Recompute the wall-clock boundary from
// the observed second so a long evaluation cannot skip the next update.
type secondClock struct {
	timer *time.Timer
	tick  <-chan time.Time
	due   time.Time
}

func (c *secondClock) stop() {
	if c.timer != nil {
		c.timer.Stop()
	}
	c.tick = nil
}
func (c *secondClock) arm(enabled bool, state any) {
	c.schedule(enabled, state, time.Time{})
}

func (c *secondClock) bindings(engine *binding.Engine, s binding.Snapshot, watchSeconds bool) {
	c.schedule(watchSeconds || engine.Observes(panelDateTimeEntity), s.States[panelDateTimeEntity].State, engine.NextRefresh())
}

func (c *secondClock) schedule(seconds bool, state any, due time.Time) {
	if sec, ok := state.(int64); seconds && ok {
		next := time.Unix(sec+1, 0)
		if due.IsZero() || next.Before(due) {
			due = next
		}
	}
	if due.IsZero() {
		if c.tick != nil {
			c.stop()
		}
		return
	}
	if c.tick != nil && c.due.Equal(due) {
		return
	}
	c.due = due
	limit := time.Minute
	if seconds {
		limit = time.Second
	}
	delay := min(limit, time.Until(due))
	if c.timer == nil {
		c.timer = time.NewTimer(delay)
	} else {
		c.timer.Reset(delay)
	}
	c.tick = c.timer.C
}
