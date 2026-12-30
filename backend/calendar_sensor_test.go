package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/calendar"
)

func calendarFixture(t *testing.T) (*gateway, func(string, any, int) string) {
	t.Helper()
	g := testGateway(t)
	g.sessions["calendar-admin"] = time.Now().Add(time.Hour)
	h := g.routes()
	return g, func(method string, input any, want int) string {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/sensors/calendar"
		if method == "POST" {
			path += "/test"
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if want != 401 {
			r.AddCookie(&http.Cookie{Name: adminCookie, Value: "calendar-admin"})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %d %s", method, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
}

func exampleCalendar() calendarConfig {
	c := defaultCalendarConfig()
	c.Source = "api"
	c.API.URL = "https://calendar.example.org/day/{date}?key=private-value"
	c.API.Method = "POST"
	c.API.Headers = map[string]string{"Authorization": "Bearer private-value"}
	c.API.Body = `{"date":"{date}","secret":"private-value"}`
	c.API.Mapping = map[string]string{"festival": "dates[0].name", "is_holiday": "dates[0].holiday"}
	return c
}

func TestCalendarLocalChanges(t *testing.T) {
	g, call := calendarFixture(t)
	for _, op := range []string{"GET", "PUT", "POST"} {
		call(op, nil, 401)
	}
	ctx := t.Context()
	now := time.Date(2026, 11, 22, 23, 59, 59, 0, time.FixedZone("CST", 8*3600))
	if d := g.sampleCalendar(ctx, now); d != time.Second {
		t.Fatal(d)
	}
	before := g.bindingSnapshot().States[panelCalendarEntity]
	if !before.Available || before.State != "2026-11-22" || before.Attributes["lunar_text"] != "丙午马年 · 十月十四 · 小雪" || before.Attributes["is_workday"] != nil || before.Attributes["is_holiday"] != nil {
		t.Fatal(before)
	}
	ch := make(chan struct{}, 1)
	g.listeners[ch] = struct{}{}
	g.sampleCalendar(ctx, now.Add(500*time.Millisecond))
	if len(ch) != 0 {
		t.Fatal("same day published")
	}
	g.sampleCalendar(ctx, now.Add(time.Second))
	after := g.bindingSnapshot().States[panelCalendarEntity]
	if len(ch) != 1 || after.State != "2026-11-23" || after.Attributes["lunar_text"] != "丙午马年 · 十月十五" || before.Changed == after.Changed || before.Updated == after.Updated {
		t.Fatal(after)
	}
	single := map[string]entity{}
	g.addPanelEntitiesLocked(single, panelCalendarEntity)
	if len(single) != 1 || single[panelCalendarEntity].State != after.State {
		t.Fatal(single)
	}
	call("PUT", object{"enabled": false}, 200)
	if g.bindingSnapshot().States[panelCalendarEntity].Available || g.sampleCalendar(ctx, now) != 0 {
		t.Fatal("disable")
	}
	call("PUT", object{"enabled": true}, 200)
	if !g.bindingSnapshot().States[panelCalendarEntity].Available {
		t.Fatal("enable")
	}
}

func TestCalendarCacheAndMask(t *testing.T) {
	g, call := calendarFixture(t)
	c := exampleCalendar()
	count := 0
	g.calendar.fetch = func(ctx context.Context, a calendar.API, now time.Time) (map[string]any, any, error) {
		count++
		if !reflect.DeepEqual(a, c.API) {
			t.Error("lost config")
		}
		return map[string]any{"festival": "调休日", "is_holiday": false}, object{"dates": []any{}}, nil
	}
	if got := call("POST", c, 200); !strings.Contains(got, "调休日") || !strings.Contains(got, "dates") || g.calendar.config.Source != "local" || g.calendar.status.Attributes["festival"] != "" {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(g.data, calendarCacheFile)); !os.IsNotExist(err) {
		t.Fatal("preview wrote cache")
	}
	for _, got := range []string{call("PUT", c, 200), call("GET", nil, 200), call("PUT", c.public(), 200)} {
		if !strings.Contains(got, calendarMask) || strings.Contains(got, "private-value") {
			t.Fatal(got)
		}
	}
	if !g.calendar.status.Pending || !g.calendar.status.Available {
		t.Fatal(g.calendar.status)
	}
	bad := c.public()
	bad.API.URL = "https://other.example.org"
	call("PUT", bad, 400)
	call("POST", bad, 400)
	bad = c.public()
	bad.API.Mapping = map[string]string{"invalid_key": "some.key"}
	call("PUT", bad, 400)
	g.sampleCalendar(t.Context(), time.Now())
	g.sampleCalendar(t.Context(), time.Now())
	r := g.calendar.status
	if count != 2 || !r.Available || r.Pending || r.Attributes["source"] != "api" || r.Attributes["festival"] != "调休日" || r.Attributes["is_holiday"] != false || r.Attributes["is_workday"] != nil || r.Attributes["lunar_text"] == "" {
		t.Fatal(count, r)
	}
	if strings.Contains(call("GET", nil, 200), "private-value") {
		t.Fatal("secret")
	}
	for _, name := range []string{calendarConfigFile, calendarCacheFile} {
		path := filepath.Join(g.data, name)
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0600 {
			t.Fatal(fi, err)
		}
		data, _ := os.ReadFile(path)
		if name == calendarCacheFile && (bytes.Contains(data, []byte("private-value")) || bytes.Contains(data, []byte("dates"))) {
			t.Fatal("cache includes raw fields")
		}
	}
	newer := &gateway{data: g.data}
	if err := newer.loadCalendar(time.Now()); err != nil {
		t.Fatal(err)
	}
	if !newer.calendar.status.Cached || newer.calendar.status.Pending || !reflect.DeepEqual(newer.calendar.published, g.calendar.published) {
		t.Fatal(newer.calendar.status)
	}
	newer.calendar.beginDay(g.data, time.Now().AddDate(0, 0, 1))
	if newer.calendar.status.Cached || !newer.calendar.status.Pending || newer.calendar.status.Attributes["festival"] != "" {
		t.Fatal("yesterday data survived midnight")
	}
	c.API.Mapping = map[string]string{"festival": "new.name"}
	call("PUT", c, 200)
	if g.calendar.status.Cached || !g.calendar.status.Pending {
		t.Fatal("stale mapping reused")
	}
}

func TestCalendarRetries(t *testing.T) {
	g, call := calendarFixture(t)
	c := exampleCalendar()
	c.Fallback = false
	c.API.Retries = 1
	n := 0
	g.calendar.fetch = func(context.Context, calendar.API, time.Time) (map[string]any, any, error) {
		n++
		return nil, object{"data": "preview"}, errors.New("failed")
	}
	s := &g.calendar
	call("PUT", c, 200)
	if s.status.Available {
		t.Fatal("fallback disabled")
	}
	if v := call("POST", c, 200); !strings.Contains(v, "preview") || !strings.Contains(v, "failed") {
		t.Fatal(v)
	}
	g.sampleCalendar(t.Context(), time.Now())
	g.sampleCalendar(t.Context(), time.Now())
	if n != 2 || s.status.Attempt != 1 || s.status.NextRetryAt == "" || !s.status.Pending {
		t.Fatal(s.status)
	}
	s.retry = time.Now().Add(-time.Second)
	g.sampleCalendar(t.Context(), time.Now())
	g.sampleCalendar(t.Context(), time.Now())
	if n != 3 || s.status.Pending || s.status.NextRetryAt != "" || s.status.Available {
		t.Fatal(n, s.status)
	}
	c.Fallback = true
	c.API.Retries = 0
	call("PUT", c, 200)
	g.sampleCalendar(t.Context(), time.Now())
	if n != 4 || s.status.Pending || !s.status.Available || s.status.Attributes["source"] != "local" || s.status.Error != "failed" {
		t.Fatal(n, s.status)
	}
}

func TestCalendarCancel(t *testing.T) {
	g, call := calendarFixture(t)
	started := make(chan struct{})
	done := make(chan struct{})
	g.calendar.fetch = func(ctx context.Context, a calendar.API, now time.Time) (map[string]any, any, error) {
		close(started)
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			t.Error("save did not cancel")
		}
		return map[string]any{"festival": "过期结果"}, nil, nil
	}
	call("PUT", exampleCalendar(), 200)
	go func() { defer close(done); g.sampleCalendar(t.Context(), time.Now()) }()
	<-started
	if !g.bindingSnapshot().States[panelCalendarEntity].Available {
		t.Fatal("snapshot blocked")
	}
	call("PUT", object{"source": "local"}, 200)
	<-done
	if got := call("GET", nil, 200); strings.Contains(got, "过期结果") || strings.Contains(got, "private-value") {
		t.Fatal(got)
	}
}

func TestCalendarBindingPreview(t *testing.T) {
	g, _ := calendarFixture(t)
	at := time.Date(2026, 11, 22, 0, 0, 0, 0, time.Local)
	g.sampleCalendar(t.Context(), at)
	const body = `{"version":1,"bindings":[{"id":1,"target":{"page":"home","widget":"label","property":"text"},"mode":"template","type":"string","entity":"panel.calendar","source":"[[[ return entity?.attributes?.lunar_text ?? '--'; ]]]"}]}`
	r := httptest.NewRequest("POST", "/api/bindings/preview", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: adminCookie, Value: "calendar-admin"})
	w := httptest.NewRecorder()
	g.routes().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "丙午马年 · 十月十四 · 小雪") || strings.Contains(w.Body.String(), "panel.datetime") {
		t.Fatal(w.Body.String())
	}
}

func TestCalendarRunAndRecovery(t *testing.T) {
	g, call := calendarFixture(t)
	c := exampleCalendar()
	c.API.RetryIntervalMS = 1000
	c.API.Retries = 1
	n := 0
	g.calendar.fetch = func(ctx context.Context, a calendar.API, now time.Time) (map[string]any, any, error) {
		n++
		if n == 1 {
			return nil, nil, errors.New("temporary")
		}
		return map[string]any{"solar_term": "测试节气", "is_workday": true}, nil, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); g.runCalendar(ctx) }()
	defer func() { cancel(); <-ended }()
	call("PUT", c, 200)
	eventually(t, func() bool {
		v := g.nativeStates()[panelCalendarEntity]
		return v.Attributes["is_workday"] == true && strings.HasSuffix(v.Attributes["lunar_text"].(string), " · 测试节气")
	})
	if got := call("GET", nil, 200); !strings.Contains(got, `"attempt":2`) || !strings.Contains(got, `"error":""`) {
		t.Fatal(got)
	}
}
