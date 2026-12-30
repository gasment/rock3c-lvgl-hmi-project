package binding

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// Unlike an explicit read of panel.datetime, this virtual dependency only
// changes at the minute boundary. No entity or per-widget timer is needed.
const minuteKey = "@minute"

func (e *Engine) NextMinute() time.Time {
	if e == nil || !e.Observes(minuteKey) {
		return time.Time{}
	}
	return e.minute.Add(time.Minute)
}

func (d *DraftEngine) NextMinute() time.Time { return d.engine.NextMinute() }

// HA and local timestamps include an explicit timezone. Numeric dates are
// Unix seconds or JS milliseconds. Keep fractional precision around 60s.
func parseInstant(v goja.Value) (time.Time, bool) {
	if goja.IsString(v) {
		raw := strings.TrimSpace(v.String())
		if len(raw) > 64 {
			return time.Time{}, false
		}
		t, err := time.Parse(time.RFC3339Nano, raw)
		return t, err == nil
	}
	if !goja.IsNumber(v) {
		return time.Time{}, false
	}
	n := v.ToFloat()
	if math.IsNaN(n) || math.Abs(n) > 8640000000000000 {
		return time.Time{}, false
	}
	if math.Abs(n) >= 1e11 {
		return time.UnixMilli(int64(n)), true
	}
	sec, frac := math.Modf(n)
	return time.Unix(int64(sec), int64(math.Round(frac*1e9))), true
}

func timeAgoHelper(vm *goja.Runtime, now func() time.Time) goja.Value {
	return vm.ToValue(func(call goja.FunctionCall) goja.Value {
		then, ok := parseInstant(call.Argument(0))
		if !ok {
			if fallback := call.Argument(1); goja.IsString(fallback) {
				return fallback
			}
			return vm.ToValue("--")
		}
		at := now()
		secs := at.Unix() - then.Unix()
		if at.Nanosecond() < then.Nanosecond() {
			secs--
		}
		switch {
		case secs < 60:
			return vm.ToValue("刚刚")
		case secs < 3600:
			return vm.ToValue(strconv.FormatInt(secs/60, 10) + "m前")
		case secs < 86400:
			return vm.ToValue(strconv.FormatInt(secs/3600, 10) + "h前")
		default:
			return vm.ToValue(strconv.FormatInt(secs/86400, 10) + "d前")
		}
	})
}
