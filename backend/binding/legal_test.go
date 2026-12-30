package binding

import "testing"

func TestIsLegal(t *testing.T) {
	for _, c := range []struct {
		args  string
		state any
		want  string
	}{
		{"float", 0, "true"}, {"float", "-65.5", "true"},
		{"float", false, "false"}, {"float", nil, "false"},
		{"float", "  ", "false"}, {"number", " -1e2 ", "true"},
		{"float", "1e999", "false"}, {"float", "0x10", "false"},
		{"float", "-65 dBm", "false"}, {"float", []any{1}, "false"},
		{"int", "2.5", "false"}, {"int", "2.0", "true"},
		{"int", "9007199254740992", "false"},
		{"bool", false, "true"}, {"bool", "off", "false"},
		{"string", "on", "true"}, {"string", "unknown", "false"},
		{"string", " Unavailable ", "false"}, {"string", "", "false"},
		{"float, -100, 0", -100, "true"}, {"float, -100, 0", 0, "true"},
		{"float, -100, 0", 1, "false"}, {"float, 0", -1, "false"},
		{"float, undefined, 0", -5, "true"}, {"float, null, 2", 1, "false"},
		{"'float'", 12, "true"}, {"'invalid'", 12, "false"},
	} {
		e := must(t, document(js(`return String(helpers.isLegal("panel.runtime", `+c.args+`));`)))
		r := e.Evaluate(Snapshot{States: map[string]Entity{"panel.runtime": {State: c.state, Available: true}}})
		if len(r) != 1 || r[0].Error != "" || r[0].Value != c.want {
			t.Errorf("%s %v want %s got %+v", c.args, c.state, c.want, r)
		}
	}
}

func TestIsLegalSubscription(t *testing.T) {
	e := must(t, document(js(`const id = "panel.wifi_signal_dbm";
return helpers.isLegal(id, float) ? helpers.state(id) + " dBm" : "--";`)))
	s := Snapshot{States: map[string]Entity{}}
	check := func(want string, changes ...string) {
		t.Helper()
		r := e.Evaluate(s, changes...)
		if len(r) != 1 || r[0].Error != "" || r[0].Value != want {
			t.Fatal(r)
		}
	}
	const id = "panel.wifi_signal_dbm"
	check("--")
	s.States[id] = Entity{State: "-65", Available: true}
	check("-65 dBm", id)
	s.States[id] = Entity{State: "-65", Available: false}
	check("--", id)
	s.States[id] = Entity{State: 0, Available: true}
	check("0 dBm", id)
	delete(s.States, id)
	check("--", id)
}

func TestEntityHelperAttributeSubscription(t *testing.T) {
	const id = "sensor.host_stats"
	e := must(t, document(js(`const id = "sensor.host_stats.attributes.mem_used_percent_raw";
return helpers.isLegal(id, float) ? Number(helpers.state(id)).toFixed(1) + "%" : "--";`)))
	s := Snapshot{States: map[string]Entity{}}
	check := func(want string, changes ...string) {
		t.Helper()
		r := e.Evaluate(s, changes...)
		if len(r) != 1 || r[0].Error != "" || r[0].Value != want {
			t.Fatalf("want %q got %+v", want, r)
		}
	}
	check("--")
	s.States[id] = Entity{State: "ok", Available: true}
	check("--", id)
	for _, c := range []struct {
		value     any
		available bool
		want      string
	}{
		{"42.67", true, "42.7%"}, {0, true, "0.0%"}, {"unknown", true, "--"},
		{20, false, "--"}, {20, true, "20.0%"}, {nil, true, "--"},
	} {
		s.States[id] = Entity{State: "ok", Available: c.available, Attributes: map[string]any{"mem_used_percent_raw": c.value}}
		check(c.want, id)
	}
	if r := e.Evaluate(s, "sensor.other"); len(r) != 0 {
		t.Fatal(r)
	}
	delete(s.States, id)
	check("--", id)
}

func TestEntityHelperPaths(t *testing.T) {
	e := must(t, document(js(`
const id = "panel.state", base = id + ".attributes.", item = base + "networks.0.";
const {state, isLegal} = helpers;
if (state(id) !== "on" || state(id+".state") !== "on" || !isLegal(id+".state",string)) return "state";
if (state(item+"signal") !== "75" || !isLegal(item+"signal", int, 0,75) || isLegal(item+"signal",float,76)) return "range";
if (state(base+"flag", true) !== false || !isLegal(base+"flag", bool) || state(base+"empty", "x") !== "") return "defaults";
for (const path of [null, id+".other", base, base+"networks.1.signal", item+"constructor", item+"signal.length", base+"absent"]) {
  if (state(path, "fallback") !== "fallback" || isLegal(path, float)) return "invalid "+path;
}
return "ok";`)))
	r := e.Evaluate(Snapshot{States: map[string]Entity{"panel.state": {
		State: "on", Available: true, Attributes: map[string]any{
			"networks": []any{map[string]any{"signal": "75"}}, "flag": false, "empty": "",
		},
	}}})
	if len(r) != 1 || r[0].Error != "" || r[0].Value != "ok" {
		t.Fatalf("%+v", r)
	}
}
