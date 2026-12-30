package main

import "testing"

func TestAssistantModes(t *testing.T) {
	for _, tc := range []struct {
		domain, intent, attribute, mode, actual string
		options                                 any
	}{
		{"climate", "set_hvac_mode", "hvac_mode", "fan_only", "fan_only", []any{"cool", "fan_only"}},
		{"climate", "set_hvac_mode", "hvac_mode", "auto", "", []string{"heat_cool"}},
		{"climate", "set_fan_mode", "fan_mode", "auto", "Auto", []any{"Auto", "High"}},
		{"climate", "set_fan_mode", "fan_mode", "silent", "quiet", []string{"quiet"}},
		{"climate", "set_fan_mode", "fan_mode", "high", "", []string{"auto", "medium"}},
		{"climate", "set_fan_mode", "fan_mode", "full", "", nil},
		{"select", "select_option", "option", "up_mid", "up_mid", []string{"up_mid", "off"}},
		{"input_select", "select_option", "option", "轻柔", "轻柔", []any{"轻柔", "快洗"}},
		{"select", "select_option", "option", "middle", "", []string{"off", "down"}},
		{"select", "on", "", "", "", nil},
	} {
		d := assistantDevice{ID: tc.domain + ".device", Name: "测试设备", Domain: tc.domain, Controllable: true}
		v := entity{"off", object{tc.attribute + "s": tc.options}}
		grant := assistantGrant{ID: d.ID, Control: true}
		p, err := assistantPlanFor(d, grant, v, tc.intent, 0, tc.mode)
		if tc.actual == "" {
			if err == nil {
				t.Fatal(tc, p)
			}
			continue
		}
		if err != nil || p.data[tc.attribute] != tc.actual || p.service != tc.domain+"."+tc.intent || p.matches(v) {
			t.Fatal(tc, p, err)
		}
		if tc.attribute == "fan_mode" {
			v.Attributes[tc.attribute] = tc.actual
		} else {
			v.State = tc.actual
		}
		if !p.matches(v) {
			t.Fatal(tc, p)
		}
		grant.Control = false
		if _, err := assistantPlanFor(d, grant, v, tc.intent, 0, tc.mode); err == nil {
			t.Fatal("read only", tc)
		}
	}
}

func TestAssistantSpeedBoundaries(t *testing.T) {
	g := assistantFixture(t)
	ac := assistantDevice{ID: "climate.room", Domain: "climate", DeviceID: "room", Controllable: true}
	speed := assistantDevice{ID: "number.air_fan_speed", Domain: "number", DeviceID: "other", Controllable: true, FanSpeed: true, Name: "风速百分比"}
	g.setHAStates("online", []haState{{EntityID: ac.ID, entity: entity{"off", nil}}})
	w := assistantWorker{g: g, devices: map[string]assistantDevice{speed.ID: speed}, grants: map[string]assistantGrant{ac.ID: {ID: ac.ID, Control: true}, speed.ID: {ID: speed.ID, Control: true}}}
	if _, err := w.speedControl(ac); err == nil {
		t.Fatal("matched unrelated number")
	}
	speed.DeviceID = ac.DeviceID
	w.devices[speed.ID] = speed
	if d, err := w.speedControl(ac); err != nil || d.ID != speed.ID {
		t.Fatal(d, err)
	}
	w.devices["number.other"] = speed
	if _, err := w.speedControl(ac); err == nil {
		t.Fatal("multiple speed entities")
	}
	attr := object{"min": float64(1), "max": float64(100), "step": float64(1)}
	v := entity{"102", attr}
	for _, n := range []float64{0, 10.5, 101} {
		if _, err := assistantSpeedPlan(speed, v, n); err == nil {
			t.Fatal("invalid percentage", n)
		}
	}
	p, err := assistantSpeedPlan(speed, v, 50)
	if err != nil || p.matches(v) || !p.matches(entity{"50.0", nil}) {
		t.Fatal(p, err)
	}
}
