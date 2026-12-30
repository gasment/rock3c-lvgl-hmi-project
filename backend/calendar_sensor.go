package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"rock3c_lvgl_hmi/backend/calendar"
)

const (
	panelCalendarEntity = "panel.calendar"
	calendarConfigFile  = "calendar.json"
	calendarCacheFile   = "calendar-cache.json"
)

type calendarConfig struct {
	Enabled  bool         `json:"enabled"`
	Source   string       `json:"source"`
	Fallback bool         `json:"fallback"`
	API      calendar.API `json:"api"`
}

func defaultCalendarConfig() calendarConfig {
	return calendarConfig{Enabled: true, Source: "local", Fallback: true, API: calendar.API{
		Method: "GET", TimeoutMS: 5000, Retries: 2, RetryIntervalMS: 60000, Headers: map[string]string{}, Mapping: map[string]string{},
	}}
}

func (c calendarConfig) validate() error {
	if c.Source != "local" && c.Source != "api" {
		return errors.New("请选择内置离线历表或自定义 API")
	}
	if c.Source == "api" && c.Enabled {
		return c.API.Validate()
	}
	return nil
}

type calendarStatus struct {
	Date        string `json:"date"`
	Available   bool   `json:"available"`
	Attributes  object `json:"attributes"`
	Error       string `json:"error"`
	Pending     bool   `json:"pending"`
	Attempt     int    `json:"attempt"`
	UpdatedAt   string `json:"updated_at"`
	Cached      bool   `json:"cached"`
	NextRetryAt string `json:"next_retry_at"`
}

// Only mapped fields are persisted. Recompute offline defaults on each load
// so an updated almanac is immediately visible even on a cache hit.
type calendarCache struct {
	Date      string         `json:"date"`
	Key       string         `json:"key"`
	UpdatedAt string         `json:"updated_at"`
	Data      map[string]any `json:"data"`
}

type calendarSensor struct {
	mu        sync.Mutex
	testing   sync.Mutex
	config    calendarConfig
	status    calendarStatus
	wake      chan struct{}
	revision  uint64
	cancel    context.CancelFunc
	retry     time.Time
	fetch     func(context.Context, calendar.API, time.Time) (map[string]any, any, error)
	published entity // guarded by gateway.mu; immutable once published
}

func requestCalendar(ctx context.Context, a calendar.API, now time.Time) (map[string]any, any, error) {
	return a.Fetch(ctx, now)
}

func calendarFields(now time.Time, extra map[string]any) (object, bool) {
	base, ok := calendar.Local(now)
	attrs := object{"friendly_name": "日历传感器", "source": "local", "festival": "", "is_holiday": nil, "is_workday": nil, "solar_term": ""}
	if ok {
		maps.Copy(attrs, base)
	}
	if len(extra) > 0 {
		for _, key := range []string{"lunar_year", "zodiac", "lunar_month", "lunar_day", "solar_term", "festival", "is_holiday", "is_workday"} {
			if v, present := extra[key]; present {
				attrs[key] = v
			}
		}
		attrs["source"] = "api"
	}
	text := func(key string) string { v, _ := attrs[key].(string); return v }
	if text("lunar_year") == "" || text("zodiac") == "" || text("lunar_month") == "" || text("lunar_day") == "" {
		return nil, false
	}
	label := text("lunar_year") + text("zodiac") + "年 · " + text("lunar_month") + text("lunar_day")
	if term := strings.TrimSpace(text("solar_term")); term != "" {
		label += " · " + term
	}
	attrs["lunar_text"] = label
	return attrs, true
}

func (g *gateway) loadCalendar(now time.Time) error {
	s := &g.calendar
	s.wake = make(chan struct{}, 1)
	s.fetch = requestCalendar
	s.config = defaultCalendarConfig()
	if err := optionalJSON(filepath.Join(g.data, calendarConfigFile), &s.config); err != nil {
		return err
	}
	if err := s.config.validate(); err != nil {
		return err
	}
	s.beginDay(g.data, now)
	s.published = s.reading()
	return nil
}

func (s *calendarSensor) reading() entity {
	if !s.status.Available {
		return entity{"unavailable", object{"friendly_name": "日历传感器"}}
	}
	return entity{s.status.Date, s.status.Attributes}
}

// Called under sensor.mu (or during startup). No HTTP or file I/O under gateway.mu.
func (g *gateway) publishCalendar() {
	s := &g.calendar
	next := s.reading()
	g.mu.Lock()
	defer g.mu.Unlock()
	if !reflect.DeepEqual(s.published, next) {
		s.published = next
		g.publishLocalLocked(nil, panelCalendarEntity)
	}
}

func (s *calendarSensor) beginDay(dir string, now time.Time) {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.revision++
	s.retry = time.Time{}
	c := s.config
	r := calendarStatus{Date: now.Format(time.DateOnly), Attributes: object{}}
	defer func() { s.status = r }()
	if !c.Enabled {
		return
	}
	if c.Source == "api" {
		var cache calendarCache
		if readJSON(filepath.Join(dir, calendarCacheFile), &cache) == nil && cache.Date == r.Date &&
			cache.Key == historyFingerprint(c.API) && len(cache.Data) > 0 {
			if attrs, ok := calendarFields(now, cache.Data); ok {
				r.Available, r.Cached, r.Attributes, r.UpdatedAt = true, true, attrs, cache.UpdatedAt
				return
			}
		}
		r.Pending = true
		if !c.Fallback {
			return
		}
	}
	if attrs, ok := calendarFields(now, nil); ok {
		r.Available, r.Attributes, r.UpdatedAt = true, attrs, now.Format(time.RFC3339)
	} else if !r.Pending {
		r.Error = fmt.Sprintf("离线历表支持 %d～%d 年", calendar.FirstYear, calendar.LastYear)
	}
}

// Recheck the local day after clock corrections without recomputing the
// calendar or waking binding consumers on ordinary minute boundaries.
func nextCalendarCheck(now time.Time, retry time.Time) time.Duration {
	y, m, d := now.Date()
	midnight := time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())
	wait := min(time.Minute, midnight.Sub(now))
	if !retry.IsZero() {
		wait = min(wait, retry.Sub(now))
	}
	return max(wait, time.Millisecond)
}

func (g *gateway) runCalendar(ctx context.Context) {
	pollSensor(ctx, g.calendar.wake, g.sampleCalendar)
}

func (g *gateway) sampleCalendar(ctx context.Context, now time.Time) time.Duration {
	s := &g.calendar
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.config.Enabled {
		return 0
	}
	if now.Format(time.DateOnly) != s.status.Date {
		s.beginDay(g.data, now)
		g.publishCalendar()
	}
	if !s.status.Pending || now.Before(s.retry) {
		return nextCalendarCheck(now, s.retry)
	}
	cfg, rev := s.config.API, s.revision
	s.status.Attempt++
	s.status.NextRetryAt = ""
	s.retry = time.Time{}
	// Bound an in-flight call at the end of its date as well as by its HTTP timeout.
	y, m, d := now.Date()
	left := time.Date(y, m, d+1, 0, 0, 0, 0, now.Location()).Sub(now)
	req, cancel := context.WithTimeout(ctx, min(left, time.Duration(cfg.TimeoutMS)*time.Millisecond))
	s.cancel = cancel
	s.mu.Unlock()
	result, _, err := s.fetch(req, cfg, now)
	cancel()
	done := time.Now()
	s.mu.Lock()
	if rev != s.revision || ctx.Err() != nil {
		return time.Millisecond
	}
	s.cancel = nil
	if done.Format(time.DateOnly) != s.status.Date {
		s.beginDay(g.data, done)
		g.publishCalendar()
		return time.Millisecond
	}
	r := &s.status
	r.Pending = false
	if err == nil {
		attrs, ok := calendarFields(done, result)
		if len(result) == 0 || !ok {
			err = errors.New("未获得可用日历字段")
		} else {
			r.Attributes, r.Available, r.UpdatedAt, r.Error = attrs, true, done.Format(time.RFC3339), ""
			cache := calendarCache{r.Date, historyFingerprint(cfg), r.UpdatedAt, result}
			if writeJSON(filepath.Join(g.data, calendarCacheFile), cache) != nil {
				r.Error = "日历已更新，但无法保存当日缓存"
			}
			g.publishCalendar()
		}
	}
	if err != nil {
		r.Error = err.Error()
		if r.Attempt <= cfg.Retries {
			s.retry = done.Add(time.Duration(cfg.RetryIntervalMS) * time.Millisecond)
			r.NextRetryAt = s.retry.Format(time.RFC3339)
			r.Pending = true
		}
	}
	return done.Sub(now) + nextCalendarCheck(done, s.retry)
}
