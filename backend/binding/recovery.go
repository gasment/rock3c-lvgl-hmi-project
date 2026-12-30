package binding

import (
	"errors"
	"time"

	"rock3c_lvgl_hmi/backend/csslv"
)

// The stream owns this queue. No per-expression timers, workers or snapshots.
// Delay starts after the batch finishes (a reconnect can itself take >100ms).
var retryDelays = [...]time.Duration{100 * time.Millisecond, 500 * time.Millisecond, 2 * time.Second}

const retryBatchLimit = 4

type timeoutRetry struct {
	due      time.Time
	attempts int
	running  bool
}

func (e *Engine) NextRetry() time.Time {
	var next time.Time
	if e != nil {
		for _, r := range e.retries {
			if next.IsZero() || r.due.Before(next) {
				next = r.due
			}
		}
	}
	return next
}

// NextRefresh shares the existing stream timer with the minute helpers.
func (e *Engine) NextRefresh() time.Time {
	due := e.NextMinute()
	if retry := e.NextRetry(); !retry.IsZero() && (due.IsZero() || retry.Before(due)) {
		return retry
	}
	return due
}
func (d *DraftEngine) NextRefresh() time.Time { return d.engine.NextRefresh() }

func (e *Engine) collectRetries(now time.Time, full bool, dirty map[*node]bool) {
	if full {
		e.retries = nil
		return
	}
	if len(e.retries) == 0 {
		return
	}
	// Keep all projections of a CSS declaration in one worker job. A real
	// change can run early and cancel its retry without waiting for a tick.
	var styles map[*csslv.Dynamic]bool
	count := 0
	for n, r := range e.retries {
		if now.Before(r.due) {
			continue
		}
		if spec := n.expr.Style; spec != nil {
			if !styles[spec] {
				if count >= retryBatchLimit {
					continue
				}
				if styles == nil {
					styles = make(map[*csslv.Dynamic]bool)
				}
				styles[spec] = true
				count++
			}
		} else {
			if count >= retryBatchLimit {
				continue
			}
			count++
		}
		dirty[n] = true
		r.running = true
		e.retries[n] = r
	}
}

// Only a JS execution timeout is transient. A normal error or a fresh
// successful observation cancels the outstanding deadline immediately.
func (e *Engine) recordTimeout(n *node, err error) bool {
	if !errors.Is(err, errTemplateTimeout) {
		delete(e.retries, n)
		return false
	}
	r := e.retries[n]
	if r.running {
		r.attempts++
		r.running = false
		r.due = time.Time{}
	}
	if r.attempts >= len(retryDelays) {
		delete(e.retries, n)
		return false
	}
	if e.retries == nil {
		e.retries = make(map[*node]timeoutRetry)
	}
	e.retries[n] = r
	return true
}

func (e *Engine) armRetries() {
	if len(e.retries) == 0 {
		return
	}
	now := time.Now()
	for n, r := range e.retries {
		if r.due.IsZero() {
			r.due = now.Add(retryDelays[r.attempts])
			e.retries[n] = r
		}
	}
}
