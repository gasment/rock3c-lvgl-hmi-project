package binding

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// HA durations may have a single hour digit or a day prefix. Display total
// hours without wrapping at midnight. Seconds round up only when non-zero.
var timerDuration = regexp.MustCompile(`^(?:([0-9]{1,7}) days?, )?([0-9]{1,9}):([0-5][0-9]):([0-5][0-9])(?:\.([0-9]{1,9}))?$`)

func pausedMinutes(raw string) (int64, bool) {
	parts := timerDuration.FindStringSubmatch(raw)
	if parts == nil {
		return 0, false
	}
	days, _ := strconv.ParseInt(parts[1], 10, 64)
	hours, _ := strconv.ParseInt(parts[2], 10, 64)
	minutes, _ := strconv.ParseInt(parts[3], 10, 64)
	if parts[4] != "00" || strings.Trim(parts[5], "0") != "" {
		minutes++
	}
	return (days*24+hours)*60 + minutes, true
}

func timerRemainingHelper(vm *goja.Runtime, now func() time.Time, watchMinute func()) goja.Value {
	return vm.ToValue(func(call goja.FunctionCall) goja.Value {
		value := call.Argument(1)
		if !goja.IsString(value) {
			return goja.Undefined()
		}
		raw := strings.TrimSpace(value.String())
		if len(raw) > 64 {
			return goja.Undefined()
		}
		var minutes int64
		if call.Argument(0).String() == "paused" {
			var ok bool
			minutes, ok = pausedMinutes(raw)
			if !ok {
				return goja.Undefined()
			}
		} else {
			end, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				return goja.Undefined()
			}
			at := now()
			if end.After(at) {
				// Share a single dependency across all active timers. Do not
				// keep the clock alive awaiting a late idle event.
				watchMinute()
				seconds := end.Unix() - at.Unix()
				if end.Nanosecond() > at.Nanosecond() {
					seconds++
				}
				minutes = (seconds + 59) / 60
			}
		}
		return vm.ToValue(fmt.Sprintf("%02d:%02d", minutes/60, minutes%60))
	})
}
