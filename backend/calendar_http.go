package main

import (
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"time"

	"rock3c_lvgl_hmi/backend/calendar"
)

const calendarMask = "********"

func (c calendarConfig) public() calendarConfig {
	if c.API.URL != "" {
		c.API.URL = calendarMask
	}
	if c.API.Body != "" {
		c.API.Body = calendarMask
	}
	headers := map[string]string{}
	for k := range c.API.Headers {
		headers[k] = calendarMask
	}
	c.API.Headers = headers
	return c
}

// A masked secret can be reused only for the same destination. Create a new
// header map when decoding a draft so that removing a header really deletes it.
func (c *calendarConfig) restore(old calendar.API) error {
	a := &c.API
	if a.URL == calendarMask {
		if old.URL == "" {
			return errors.New("请重新填写日历 API 地址")
		}
		a.URL = old.URL
	}
	if a.Body == calendarMask {
		if a.URL != old.URL || old.Body == "" {
			return errors.New("请重新填写当前地址的请求体")
		}
		a.Body = old.Body
	}
	for k, v := range a.Headers {
		if v != calendarMask {
			continue
		}
		previous, ok := old.Headers[k]
		if !ok || a.URL != old.URL {
			return errors.New("更换地址或请求头后请重新填写请求头值")
		}
		a.Headers[k] = previous
	}
	return nil
}

type calendarDraft struct {
	Enabled  *bool         `json:"enabled"`
	Source   string        `json:"source"`
	Fallback *bool         `json:"fallback"`
	API      *calendar.API `json:"api"`
}

func (draft calendarDraft) apply(old calendarConfig, test bool) (calendarConfig, error) {
	c := old
	if draft.Source != "" {
		c.Source = draft.Source
	}
	if draft.Enabled != nil {
		c.Enabled = *draft.Enabled
	}
	if draft.Fallback != nil {
		c.Fallback = *draft.Fallback
	}
	if draft.API != nil {
		c.API = *draft.API
		if err := c.restore(old.API); err != nil {
			return c, err
		}
		if c.API.URL != "" && !(test || c.Enabled && c.Source == "api") {
			if err := c.API.Validate(); err != nil {
				return c, err
			}
		}
	}
	if test {
		c.Source = "api"
		c.Enabled = true
	}
	return c, c.validate()
}

func (g *gateway) calendarSettings(w http.ResponseWriter, r *http.Request) {
	var input calendarDraft
	if r.Method == http.MethodPut && !decodeLimited(w, r, &input, 128<<10) {
		return
	}
	s := &g.calendar
	s.mu.Lock()
	if r.Method == http.MethodPut {
		next, err := input.apply(s.config, false)
		if err != nil {
			s.mu.Unlock()
			failure(w, 400, err)
			return
		}
		if !reflect.DeepEqual(next, s.config) {
			if writeJSON(filepath.Join(g.data, calendarConfigFile), next) != nil {
				s.mu.Unlock()
				failure(w, 500, "无法保存日历配置")
				return
			}
			s.config = next
			s.beginDay(g.data, time.Now())
			g.publishCalendar()
			signalUpdate(s.wake)
		} else if next.Enabled && next.Source == "api" && s.status.Error != "" && !s.status.Pending {
			// An explicit save can retry after the bounded retry budget is exhausted.
			s.beginDay(g.data, time.Now())
			g.publishCalendar()
			signalUpdate(s.wake)
		}
	}
	out := object{"config": s.config.public(), "status": s.status}
	s.mu.Unlock()
	jsonResponse(w, 200, out)
}

func (g *gateway) testCalendar(w http.ResponseWriter, r *http.Request) {
	var input calendarDraft
	if !decodeLimited(w, r, &input, 128<<10) {
		return
	}
	s := &g.calendar
	if !s.testing.TryLock() {
		failure(w, 429, "已有日历测试正在执行")
		return
	}
	defer s.testing.Unlock()
	s.mu.Lock()
	c, err := input.apply(s.config, true)
	s.mu.Unlock()
	if err != nil {
		failure(w, 400, err)
		return
	}
	now := time.Now()
	result, preview, err := s.fetch(r.Context(), c.API, now)
	out := object{"preview": preview, "error": "", "attributes": object{}}
	if err != nil {
		out["error"] = err.Error()
	} else if attrs, ok := calendarFields(now, result); ok && len(result) > 0 {
		out["attributes"] = attrs
	} else {
		out["error"] = "未获得可用日历字段"
	}
	jsonResponse(w, 200, out)
}
