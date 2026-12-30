package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

const dailyChartConfig = `entity: sensor.curr
variables: {prev_id: sensor.prev}
point_count: 7
show_name: true
show_state: true
points:
  - &day
    name: |
      [[[
        const prev = states[variables.prev_id]?.attributes?.last_month_by_day;
        const curr = entity?.attributes?.this_month_by_day;
        const end = [...(prev ?? []), ...(curr ?? [])].reduce((d,r)=>r.date>d?r.date:d,"");
        if (!end) return "";
        const day = new Date(end + "T00:00:00Z");
        day.setUTCDate(day.getUTCDate() + variables.point_index - 6);
        return day.toISOString().slice(5,10);
      ]]]
    value_line_1: &reading |
      [[[
        const prev = states[variables.prev_id]?.attributes?.last_month_by_day;
        const curr = entity?.attributes?.this_month_by_day;
        const end = [...(prev ?? []), ...(curr ?? [])].reduce((d,r)=>r.date>d?r.date:d,"");
        if (!end) return null;
        const day = new Date(end + "T00:00:00Z");
        day.setUTCDate(day.getUTCDate() + variables.point_index - 6);
        const key = day.toISOString().slice(0,10);
        const row = curr?.find(r=>r.date===key) ?? prev?.find(r=>r.date===key);
        return (variables.line_index===1 ? row?.kwh : row?.charge) ?? null;
      ]]]
    value_line_2: *reading
    state_display: '[[[ return variables.point_value?.toFixed(2) ?? ""; ]]]'
  - *day
  - *day
  - *day
  - *day
  - *day
  - *day
`

func compileDailyChart(t *testing.T) binding.Document {
	t.Helper()
	raw, err := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "c", ID: "chart", Type: "line_chart", YAML: dailyChartConfig}}})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err := testGateway(t).compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestLineChartDailyTimeoutRecovery(t *testing.T) {
	doc := compileDailyChart(t)
	// Simulate a reconnect burst affecting two different series and one date.
	faults := map[string]bool{"chart_2_name": true, "chart_11_value": true, "chart_5_value": true}
	for i, b := range doc.Bindings {
		if faults[b.Target.Property] {
			doc.Bindings[i].Source.Source = strings.Replace(b.Source.Source, "[[[", "[[[ if (entity.state==='busy') for (;;) {}\n", 1)
		}
	}
	e, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rows []any
	for i := 0; i < 7; i++ {
		rows = append(rows, map[string]any{"date": fmt.Sprintf("2026-12-%d", 20+i), "kwh": 14.68 + float64(i), "charge": 10.07 + float64(i)})
	}
	snapshot := func(state string) binding.Snapshot {
		return binding.Snapshot{States: map[string]binding.Entity{"sensor.curr": {State: state, Attributes: map[string]any{"this_month_by_day": rows}}}}
	}
	for _, r := range e.Evaluate(snapshot("busy"), "*") {
		k := doc.Bindings[r.ID-1].Target.Property
		if faults[k] && (r.Error != "模板执行超时" || r.Value != "") {
			t.Fatalf("%s: %+v", k, r)
		}
	}
	due := e.NextRefresh()
	if due.IsZero() {
		t.Fatal("no pending recovery")
	}
	time.Sleep(time.Until(due))
	// The name of slot 5 also takes point_value as its sibling input.
	want := map[string]string{"chart_2_name": "12-22", "chart_5_name": "12-25", "chart_11_value": "14.07", "chart_5_value": "19.68", "chart_11_state": "14.07", "chart_5_state": "19.68"}
	for _, r := range e.Evaluate(snapshot("ready")) {
		k := doc.Bindings[r.ID-1].Target.Property
		if v, ok := want[k]; !ok || r.Error != "" || r.Value != v {
			t.Fatalf("%s: %+v want %v", k, r, v)
		}
		delete(want, k)
	}
	if len(want) != 0 || !e.NextRetry().IsZero() {
		t.Fatal(want)
	}
}

func TestLineChartDailyUpdates(t *testing.T) {
	doc := compileDailyChart(t)
	e, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	var prev, curr []any
	dates := []string{"11-27", "11-28", "11-29", "11-30", "12-01", "12-02", "12-03"}
	for i, day := range dates {
		row := map[string]any{"date": "2026-" + day, "kwh": i, "charge": i + 10}
		if i < 4 {
			prev = append(prev, row)
		} else {
			curr = append(curr, row)
		}
	}
	got := map[string]any{}
	byID := map[uint32]any{}
	var draft binding.DraftEngine
	for _, missing := range []bool{false, true, false} {
		rows := prev
		if missing {
			rows = prev[:3]
		}
		// Both engines receive an immutable snapshot, including on recovery.
		s := binding.Snapshot{States: map[string]binding.Entity{
			"sensor.curr": {Attributes: map[string]any{"this_month_by_day": curr}},
			"sensor.prev": {Attributes: map[string]any{"last_month_by_day": rows}},
		}}
		for _, r := range e.Evaluate(s, "sensor.prev") {
			if r.Error != "" {
				t.Fatal(r)
			}
			got[doc.Bindings[r.ID-1].Target.Property] = r.Value
			byID[r.ID] = r.Value
		}
		for _, unit := range []string{"W", "kW"} {
			s.CSS = map[string]string{"--unrelated": unit}
			results, err := draft.Evaluate(doc.Bindings, nil, s)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range results {
				k := doc.Bindings[r.ID-1].Target.Property
				if r.Error != "" || r.Value != byID[r.ID] {
					t.Fatalf("draft %s got %+v want %v", k, r, byID[r.ID])
				}
			}
		}
		check := func(k, want string) {
			t.Helper()
			if got[k] != want {
				t.Fatalf("missing=%v %s got %v want %q", missing, k, got[k], want)
			}
		}
		for i, day := range dates {
			check(fmt.Sprintf("chart_%d_name", i), day)
			for line := 0; line < 2; line++ {
				prefix := fmt.Sprintf("chart_%d_", line*7+i)
				value := fmt.Sprint(i + line*10)
				state := value + ".00"
				if missing && i == 3 {
					value, state = "", ""
				}
				check(prefix+"value", value)
				check(prefix+"state", state)
			}
		}
	}
}
