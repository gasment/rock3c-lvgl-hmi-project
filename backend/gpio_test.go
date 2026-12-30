package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

type mockGPIO struct {
	output, high, closed bool
	bias                 gpioBias
	changes              int
	reject               gpioBias
}

func (l *mockGPIO) read() (bool, error) {
	if l.closed {
		return false, errors.New("closed GPIO")
	}
	return l.high, nil
}

func (l *mockGPIO) write(high bool) error {
	if !l.output || l.closed {
		return errors.New("GPIO is not an output")
	}
	l.high = high
	return nil
}

func (l *mockGPIO) configure(output, high bool, bias gpioBias) error {
	if l.reject != "" && l.reject == bias {
		return errors.New("unsupported bias")
	}
	l.changes++
	l.output, l.high, l.bias = output, high, bias
	return nil
}

func (l *mockGPIO) close() { l.closed = true }

func TestGPIOKernelABI(t *testing.T) {
	for _, pair := range []struct {
		size, request uintptr
	}{
		{unsafe.Sizeof(gpioChipInfo{}), gpioGetChipInfo},
		{unsafe.Sizeof(gpioBiasRequest{}), gpioBiasExchange},
		{unsafe.Sizeof(gpioLineRequest{}), gpioRequestLine},
		{unsafe.Sizeof(gpioLineConfigABI{}), gpioSetConfig},
		{unsafe.Sizeof(gpioLineValues{}), gpioGetValues},
		{unsafe.Sizeof(gpioLineValues{}), gpioSetValues},
	} {
		if got := pair.request >> 16 & 0x3fff; got != pair.size {
			t.Fatalf("GPIO ioctl %#x encodes %d bytes, Go ABI has %d", pair.request, got, pair.size)
		}
	}
	low, high := gpioABIConfig(true, false, ""), gpioABIConfig(true, true, "")
	if low.Flags != gpioOutputFlag || low.NumAttr != 1 || low.Attrs[0].ID != gpioOutputValues ||
		low.Attrs[0].Mask != 1 || low.Attrs[0].Value != 0 || high.Attrs[0].Value != 1 {
		t.Fatalf("invalid initial output setting: %+v, %+v", low, high)
	}
}

func TestGPIOBiasFlags(t *testing.T) {
	for bias, flags := range map[gpioBias]uint64{
		"": 4, gpioBiasDefault: 4, gpioBiasUp: 4 | 1<<8,
		gpioBiasDown: 4 | 1<<9, gpioBiasDisabled: 4 | 1<<10,
	} {
		cfg := gpioABIConfig(false, false, bias)
		if cfg.Flags != flags || cfg.NumAttr != 0 {
			t.Fatalf("input bias %q: %+v", bias, cfg)
		}
		if gpioABIConfig(true, true, bias).Flags != gpioOutputFlag {
			t.Fatalf("input bias %q leaked to output", bias)
		}
	}
}

func TestGPIOSettingsAndRuntime(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.closeGPIO)
	physical := gpioBiasDisabled
	reject := false
	g.gpio.exchangeBias = func(number int, bias gpioBias) (gpioBias, error) {
		if number != 97 {
			t.Fatalf("unexpected bias target %d", number)
		}
		if reject {
			return "", errors.New("readback failed")
		}
		prior := physical
		physical = bias
		return prior, nil
	}
	ports := map[int]*mockGPIO{}
	g.gpio.open = func(number int, output, high bool, bias gpioBias) (gpioPort, error) {
		if number == 104 {
			return nil, errors.New("GPIO 104 is busy")
		}
		port := &mockGPIO{output: output, high: high, bias: bias}
		ports[number] = port
		return port, nil
	}
	g.sessions["gpio-admin"] = time.Now().Add(time.Minute)
	routes := g.routes()
	call := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.AddCookie(&http.Cookie{Name: adminCookie, Value: "gpio-admin"})
		reply := httptest.NewRecorder()
		routes.ServeHTTP(reply, request)
		if reply.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, reply.Code, want, reply.Body)
		}
		return reply
	}
	save := func(body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		return call(http.MethodPut, "/api/gpio", body, want)
	}
	inputID, outputID := "panel.input_gpio97", "panel.output_gpio103"
	entities := func() map[string]entity { return g.snapshot()["entities"].(map[string]entity) }

	save(`{"inputs":[{"name":"门磁","gpio":97}],"outputs":[{"name":"继电器","gpio":103}]}`, 200)
	if got := entities(); got[inputID].State != false || got[outputID].State != "off" {
		t.Fatalf("unexpected initial GPIO states: %+v / %+v", got[inputID], got[outputID])
	}
	if ports[97].bias != gpioBiasDefault || entities()[inputID].Attributes["bias"] != "default" {
		t.Fatal("legacy input did not preserve the default bias")
	}
	ports[97].high = true
	if interval := g.sampleGPIO(context.Background(), time.Now()); interval != 100*time.Millisecond || entities()[inputID].State != true {
		t.Fatal("changed GPIO input was not published")
	}
	call(http.MethodPost, "/api/command", `{"binding":"panel.output_gpio103","action":"switch.toggle"}`, 200)
	if !ports[103].high || entities()[outputID].State != "on" {
		t.Fatal("GPIO command did not set and publish the output")
	}
	catalog := call(http.MethodGet, "/api/local-entities", "", 200).Body.String()
	if !strings.Contains(catalog, inputID) || !strings.Contains(catalog, outputID) || !strings.Contains(catalog, "继电器") {
		t.Fatalf("GPIO entries missing from catalog: %s", catalog)
	}

	save(`{"inputs":[{"name":"新名称","gpio":97}],"outputs":[{"name":"继电器","gpio":103}]}`, 200)
	if !ports[103].high || entities()[inputID].Attributes["friendly_name"] != "新名称" {
		t.Fatal("renaming a GPIO did not preserve configured output level")
	}
	save(`{"inputs":[{"name":"未填写"}],"outputs":[]}`, 400)
	save(`{"inputs":[{"name":"输入","gpio":103}],"outputs":[{"name":"输出","gpio":103}]}`, 400)
	save(`{"inputs":[{"name":"新增","gpio":98}],"outputs":[{"name":"占用","gpio":104}]}`, 409)
	if !ports[98].closed || ports[97].closed || !ports[103].high {
		t.Fatal("an unsuccessful apply did not leave the old configuration running")
	}

	save(`{"inputs":[{"name":"错误偏置","gpio":97,"bias":"up"}],"outputs":[]}`, 400)
	save(`{"inputs":[],"outputs":[{"name":"继电器","gpio":103,"bias":"disabled"}]}`, 400)
	input := ports[97]
	reject = true
	save(`{"inputs":[{"name":"门磁","gpio":97,"bias":"pull_up"}],"outputs":[{"name":"继电器","gpio":103}]}`, 409)
	reject = false
	if input.bias != gpioBiasDefault || physical != gpioBiasDisabled {
		t.Fatal("failed module request did not roll back")
	}
	input.changes = 0
	setBias := func(bias string, code int) {
		t.Helper()
		save(`{"inputs":[{"name":"门磁","gpio":97,"bias":"`+bias+`"}],"outputs":[{"name":"继电器","gpio":103}]}`, code)
	}
	for _, bias := range []string{"pull_up", "disabled", "default", "pull_down"} {
		setBias(bias, 200)
		if ports[97] != input || input.closed || input.bias != gpioBias(bias) || entities()[inputID].Attributes["bias"] != bias ||
			!strings.Contains(call(http.MethodGet, "/api/gpio", "", 200).Body.String(), `"bias":"`+bias+`"`) {
			t.Fatalf("failed to apply bias in place: %s", bias)
		}
	}
	setBias("pull_down", 200)
	if input.changes != 4 || ports[103].changes != 0 || !ports[103].high {
		t.Fatal("unexpected reconfiguration of unchanged input or output")
	}
	input.reject = gpioBiasUp
	setBias("pull_up", 409)
	input.reject = ""
	if physical != gpioBiasDown || input.bias != gpioBiasDown || entities()[inputID].Attributes["bias"] != "pull_down" {
		t.Fatal("failed reconfiguration changed input settings")
	}
	// Force persistence to fail after reconfiguring the line, then check rollback.
	originalData := g.data
	g.data = filepath.Join(g.data, gpioSettingsFile)
	setBias("disabled", 409)
	if physical != gpioBiasDown || input.bias != gpioBiasDown || entities()[inputID].Attributes["bias"] != "pull_down" {
		t.Fatal("input bias was not rolled back")
	}
	save(`{"inputs":[{"name":"切换方向","gpio":103}],"outputs":[]}`, 409)
	g.data = originalData
	var reload gpioSettings
	if err := readJSON(filepath.Join(g.data, gpioSettingsFile), &reload); err != nil || len(reload.Inputs) != 1 || reload.Inputs[0].Bias != gpioBiasDown {
		t.Fatalf("persisted bias missing: %+v %v", reload, err)
	}
	restarted := testGateway(t)
	t.Cleanup(restarted.closeGPIO)
	restarted.gpio.exchangeBias = g.gpio.exchangeBias
	restarted.gpio.open = func(_ int, output, high bool, bias gpioBias) (gpioPort, error) {
		return &mockGPIO{output: output, high: high, bias: bias}, nil
	}
	if err := restarted.applyGPIO(reload, false); err != nil || restarted.gpio.lines[0].port.(*mockGPIO).bias != gpioBiasDown {
		t.Fatalf("startup did not apply saved input bias: %v", err)
	}
	if !ports[103].output || !ports[103].high || ports[103].closed || entities()[outputID].State != "on" {
		t.Fatal("the previous output direction and high level were not restored")
	}

	save(`{"inputs":[],"outputs":[{"name":"方向切换","gpio":97}]}`, 200)
	got := entities()
	if _, ok := got[inputID]; ok || got["panel.output_gpio97"].State != "off" || !ports[103].closed {
		t.Fatal("direction change or removal did not apply without restarting")
	}
	var saved gpioSettings
	if err := readJSON(filepath.Join(g.data, gpioSettingsFile), &saved); err != nil ||
		len(saved.Inputs) != 0 || len(saved.Outputs) != 1 || saved.Outputs[0].GPIO != 97 {
		t.Fatalf("unexpected persisted GPIO settings: %+v / %v", saved, err)
	}
	if !strings.Contains(call(http.MethodGet, "/api/gpio", "", 200).Body.String(), "panel.output_gpio97") {
		t.Fatal("new output missing from settings readback")
	}
	var descriptions []localEntityDescription
	if err := json.Unmarshal(call(http.MethodGet, "/api/local-entities", "", 200).Body.Bytes(), &descriptions); err != nil {
		t.Fatal(err)
	}
	for _, description := range descriptions {
		if description.ID == inputID || description.ID == outputID {
			t.Fatalf("removed GPIO remains in entity catalog: %+v", description)
		}
	}
}

func TestGPIOOutputRestoreOnStartup(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.closeGPIO)
	opened := map[int]*mockGPIO{}
	open := func(number int, output, high bool, bias gpioBias) (gpioPort, error) {
		port := &mockGPIO{output: output, high: high, bias: bias}
		opened[number] = port
		return port, nil
	}
	g.gpio.open = open
	injected := true
	settings := gpioSettings{Inputs: []gpioEntry{}, Outputs: []gpioEntry{
		{GPIO: 103, Name: "恢复输出", Restore: true, LastLevel: &injected},
		{GPIO: 104, Name: "普通输出"},
	}}
	if err := g.applyGPIO(settings, true); err != nil {
		t.Fatal(err)
	}
	if opened[103].high {
		t.Fatal("a new output used the last_level supplied by the client")
	}
	for _, id := range []string{"panel.output_gpio103", "panel.output_gpio104"} {
		if err := g.gpioCommand(id, "switch.turn_on"); err != nil {
			t.Fatal(err)
		}
	}

	var saved gpioSettings
	if err := readJSON(filepath.Join(g.data, gpioSettingsFile), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Outputs[0].LastLevel == nil || !*saved.Outputs[0].LastLevel || saved.Outputs[1].LastLevel != nil {
		t.Fatalf("unexpected durable GPIO levels: %+v", saved.Outputs)
	}
	g.closeGPIO()

	restarted := testGateway(t)
	t.Cleanup(restarted.closeGPIO)
	restarted.gpio.open = open
	if err := restarted.applyGPIO(saved, false); err != nil {
		t.Fatal(err)
	}
	if !opened[103].high || opened[104].high {
		t.Fatal("startup did not request each output with its expected initial level")
	}

	// Roll back the live output if a write succeeds and the setting cannot be stored.
	data := restarted.data
	restarted.data = filepath.Join(g.data, gpioSettingsFile)
	if err := restarted.gpioCommand("panel.output_gpio103", "switch.turn_off"); err == nil {
		t.Fatal("save failure not returned")
	}
	restarted.data = data
	if !opened[103].high {
		t.Fatal("save failure did not restore previous GPIO level")
	}

	saved.Outputs[0].Restore = false
	if err := restarted.applyGPIO(saved, true); err != nil {
		t.Fatal(err)
	}
	if !opened[103].high {
		t.Fatal("disabling restore should preserve the current output until restart")
	}
	if err := readJSON(filepath.Join(restarted.data, gpioSettingsFile), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Outputs[0].LastLevel != nil {
		t.Fatal("disabled output retained a stored level")
	}
}

func TestGPIOAdoptsAndReleasesHeldOutput(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.closeGPIO)
	port := &mockGPIO{output: true, high: true}
	unused := &mockGPIO{output: true}
	var messages []string
	g.gpio.exchangeBias = func(_ int, _ gpioBias) (gpioBias, error) { return gpioBiasDisabled, nil }
	g.gpio.store = &gpioFDStore{
		held:      map[int]bool{97: true, 103: true},
		inherited: map[int]gpioPort{97: port, 103: unused},
		notify: func(message string, fds ...int) error {
			messages = append(messages, message)
			if len(fds) != 0 {
				t.Fatal("unexpected replacement of an already held request")
			}
			return nil
		},
	}
	g.gpio.open = func(number int, output, high bool, bias gpioBias) (gpioPort, error) {
		t.Fatalf("unexpected GPIO %d re-request", number)
		return nil, nil
	}

	savedLow := false
	settings := gpioSettings{Outputs: []gpioEntry{{GPIO: 97, Name: "开关", Restore: true, LastLevel: &savedLow}}}
	g.gpio.store.discardUnused(settings.specs())
	if err := g.applyGPIO(settings, false); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0] != "FDSTOREREMOVE=1\nFDNAME="+gpioFDStorePrefix+"103" || !unused.closed {
		t.Fatalf("unused request was not released: %v", messages)
	}
	if line := g.gpio.lines[0]; line.port != port || !line.high || !port.high || !port.output {
		t.Fatal("inherited output was replaced or rewritten with the old disk value")
	}
	if err := g.gpioCommand("panel.output_gpio97", "switch.turn_off"); err != nil || port.high {
		t.Fatalf("inherited request is not controllable: %v", err)
	}

	input := gpioSettings{Inputs: []gpioEntry{{GPIO: 97, Name: "输入", Bias: gpioBiasUp}}}
	if err := g.applyGPIO(input, true); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[1] != "FDSTOREREMOVE=1\nFDNAME="+gpioFDStorePrefix+"97" || port.output || port.closed || port.bias != gpioBiasUp {
		t.Fatalf("changing direction did not drop the stored copy: %v", messages)
	}
}

func TestGPIOBiasUnavailableAtStartup(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.closeGPIO)
	var rejected *mockGPIO
	g.gpio.open = func(number int, output, high bool, bias gpioBias) (gpioPort, error) {
		port := &mockGPIO{output: output, high: high, bias: bias}
		if number == 99 {
			rejected = port
		}
		return port, nil
	}
	g.gpio.exchangeBias = func(number int, bias gpioBias) (gpioBias, error) {
		if number != 99 {
			t.Fatal("default inputs and outputs must not need a module")
		}
		return "", errors.New("module unavailable")
	}
	settings := gpioSettings{Inputs: []gpioEntry{{GPIO: 99, Name: "biased", Bias: gpioBiasUp}, {GPIO: 100, Name: "legacy"}}, Outputs: []gpioEntry{{GPIO: 101, Name: "output"}}}
	if err := settings.validate(); err != nil {
		t.Fatal(err)
	}
	if err := g.applyGPIO(settings, false); err != nil {
		t.Fatal(err)
	}
	states := g.snapshot()["entities"].(map[string]entity)
	if !rejected.closed || states["panel.input_gpio99"].State != "unavailable" || states["panel.input_gpio100"].State != false || states["panel.output_gpio101"].State != "off" {
		t.Fatal("module failure should only release the affected input")
	}
	g.gpio.exchangeBias = func(_ int, _ gpioBias) (gpioBias, error) { return gpioBiasDisabled, nil }
	if err := g.applyGPIO(settings, true); err != nil || rejected.closed || g.gpio.lines[0].err != "" {
		t.Fatalf("retry failed: %v", err)
	}
}

func TestGPIOInputInverted(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.closeGPIO)
	port := &mockGPIO{}
	opens := 0
	g.gpio.open = func(_ int, output, high bool, bias gpioBias) (gpioPort, error) {
		opens++
		return port, nil
	}
	const id = "panel.input_gpio104"
	save := func(body string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodPut, "/api/gpio", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		g.gpioSettingsAPI(w, r)
		if w.Code != 200 {
			t.Fatalf("save input %d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	save(`{"inputs":[{"gpio":104,"name":"门磁"}],"outputs":[]}`)
	if g.nativeStates()[id].State != false {
		t.Fatal("legacy low input inverted")
	}
	body := save(`{"inputs":[{"gpio":104,"name":"门磁","inverted":true}],"outputs":[]}`)
	if !strings.Contains(body, `"inverted":true`) || !strings.Contains(body, `"level":false`) || !strings.Contains(body, `"state":true`) {
		t.Fatalf("wrong input view: %s", body)
	}
	if opens != 1 || port.changes != 0 || port.high {
		t.Fatal("inversion reconfigured the physical line")
	}
	check := func(want any, level any) {
		t.Helper()
		entities, _ := g.automationInputs([]string{id})
		got := entities[id]
		if got.State != want || got.Attributes["inverted"] != true || got.Attributes["level"] != level || g.nativeStates()[id].State != want {
			t.Fatalf("state %v level %v: %+v", want, level, got)
		}
	}
	check(true, false)
	port.high = true
	g.sampleGPIO(t.Context(), time.Now())
	check(false, true)
	port.closed = true
	g.sampleGPIO(t.Context(), time.Now())
	check("unavailable", nil)
	port.closed, port.high = false, false
	g.sampleGPIO(t.Context(), time.Now())
	check(true, false)
	var saved gpioSettings
	if err := readJSON(filepath.Join(g.data, gpioSettingsFile), &saved); err != nil || len(saved.Inputs) != 1 || !saved.Inputs[0].Inverted {
		t.Fatalf("missing persisted inversion: %+v %v", saved, err)
	}
	g.closeGPIO()
	restarted := testGateway(t)
	t.Cleanup(restarted.closeGPIO)
	restarted.gpio.open = func(_ int, output, high bool, bias gpioBias) (gpioPort, error) { return &mockGPIO{high: true}, nil }
	if err := restarted.applyGPIO(saved, false); err != nil || restarted.nativeStates()[id].State != false {
		t.Fatalf("startup inversion failed: %v", err)
	}
}

func TestGPIOOutputInvertedPhysicalRestore(t *testing.T) {
	const id = "panel.output_gpio97"
	g := testGateway(t)
	t.Cleanup(g.closeGPIO)
	var port *mockGPIO
	opens := 0
	open := func(_ int, output, high bool, bias gpioBias) (gpioPort, error) {
		opens++
		port = &mockGPIO{output: output, high: high}
		return port, nil
	}
	g.gpio.open = open
	var settings gpioSettings
	if err := json.Unmarshal([]byte(`{"inputs":[],"outputs":[{"gpio":97,"name":"继电器","inverted":true,"restore":true}]}`), &settings); err != nil {
		t.Fatal(err)
	}
	if err := settings.validate(); err != nil {
		t.Fatal(err)
	}
	apply := func(inverted bool) {
		t.Helper()
		settings.Outputs[0].Inverted = inverted
		if err := g.applyGPIO(settings, true); err != nil {
			t.Fatal(err)
		}
	}
	check := func(g *gateway, high bool, state string) {
		t.Helper()
		e := g.nativeStates()[id]
		if e.State != state || e.Attributes["level"] != high || port.high != high || !port.output {
			t.Fatalf("want physical %v, entity %s: %+v port %+v", high, state, e, port)
		}
	}
	apply(true)
	check(g, false, "on")
	apply(false)
	check(g, false, "off")
	for _, step := range []struct {
		command string
		high    bool
		state   string
	}{
		{"switch.turn_on", true, "on"},
		{"switch.turn_off", false, "off"},
		{"gpio.set_high", true, "on"},
	} {
		if err := g.scheduleCommand(t.Context(), id, step.command, nil, nil); err != nil {
			t.Fatal(err)
		}
		check(g, step.high, step.state)
	}
	apply(true)
	check(g, true, "off")
	if opens != 1 || port.changes != 0 {
		t.Fatal("inversion must not reopen or reconfigure the output")
	}
	for _, step := range []struct {
		command string
		high    bool
		state   string
	}{
		{"switch.turn_on", false, "on"},
		{"switch.turn_on", false, "on"},
		{"switch.turn_off", true, "off"},
		{"gpio.set_low", false, "on"},
		{"gpio.set_low", false, "on"},
		{"gpio.set_high", true, "off"},
	} {
		if err := g.scheduleCommand(t.Context(), id, step.command, nil, nil); err != nil {
			t.Fatal(err)
		}
		check(g, step.high, step.state)
	}
	for _, toggle := range []string{"switch.toggle", "toggle"} {
		if err := g.gpioCommand(id, toggle); err != nil {
			t.Fatal(err)
		}
		if toggle == "switch.toggle" {
			check(g, false, "on")
		} else {
			check(g, true, "off")
		}
	}
	var saved gpioSettings
	if err := readJSON(filepath.Join(g.data, gpioSettingsFile), &saved); err != nil || len(saved.Outputs) != 1 || !saved.Outputs[0].Inverted ||
		saved.Outputs[0].LastLevel == nil || !*saved.Outputs[0].LastLevel {
		t.Fatalf("wrong durable output: %+v %v", saved, err)
	}
	g.closeGPIO()
	restarted := testGateway(t)
	t.Cleanup(restarted.closeGPIO)
	restarted.gpio.open = open
	if err := restarted.applyGPIO(saved, false); err != nil {
		t.Fatal(err)
	}
	check(restarted, true, "off")
	data := restarted.data
	restarted.data = filepath.Join(data, "account.json")
	if err := restarted.gpioCommand(id, "toggle"); err == nil {
		t.Fatal("missing persistence error")
	}
	restarted.data = data
	check(restarted, true, "off")
	restarted.closeGPIO()
	cold := testGateway(t)
	t.Cleanup(cold.closeGPIO)
	cold.gpio.open = open
	saved.Outputs[0].Restore = false
	if err := cold.applyGPIO(saved, false); err != nil {
		t.Fatal(err)
	}
	check(cold, false, "on")
}
