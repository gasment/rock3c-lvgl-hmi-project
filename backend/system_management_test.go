package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSystemManagementCommands(t *testing.T) {
	g := testGateway(t)
	const session = "system-test"
	g.sessions[session] = time.Now().Add(time.Minute)
	var commands []string
	g.systemManagement.run = func(_ context.Context, args ...string) error {
		commands = append(commands, strings.Join(args, " "))
		return nil
	}
	g.systemManagement.status.Available = true
	call := func(binding, action, credential string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/command",
			strings.NewReader(`{"binding":"`+binding+`","action":"`+action+`"}`))
		req.Header.Set("Content-Type", "application/json")
		if credential != "" {
			req.AddCookie(&http.Cookie{Name: adminCookie, Value: credential})
		}
		res := httptest.NewRecorder()
		g.routes().ServeHTTP(res, req)
		return res.Code
	}
	if status := call(systemRebootEntity, "button.press", ""); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated reboot: HTTP %d", status)
	}
	if status := call(systemRebootEntity, "switch.turn_on", session); status != http.StatusBadRequest {
		t.Fatalf("invalid action: HTTP %d", status)
	}
	if status := call(temporaryTTYEntity, "button.press", session); status != http.StatusOK || !g.consoleActive() {
		t.Fatalf("temporary console: HTTP %d, active=%t", status, g.consoleActive())
	}
	if status := call(temporaryTTYEntity, "button.press", session); status != http.StatusOK {
		t.Fatalf("repeated console request: HTTP %d", status)
	}
	if status := call(systemRebootEntity, "button.press", session); status != http.StatusOK {
		t.Fatalf("reboot: HTTP %d", status)
	}
	if want := []string{"start " + displayConsoleUnit, "--no-block start " + systemRebootUnit}; !reflect.DeepEqual(commands, want) {
		t.Fatalf("commands: %v, want %v", commands, want)
	}

	if len(g.native.items) != 0 {
		t.Fatal("system buttons must start unexposed")
	}
	if err := g.native.saveEntityExposure([]string{systemRebootEntity}); err != nil {
		t.Fatal(err)
	}
	items := g.native.items
	if len(items) != 1 || items[0].list != listButton || items[0].state != 0 {
		t.Fatalf("ESPHome button listing: %+v", items)
	}
	if got := g.native.apply(packet{buttonCommand, proto(nil).fixed(1, items[0].key)}, items); got != systemRebootEntity ||
		commands[len(commands)-1] != "--no-block start "+systemRebootUnit {
		t.Fatalf("ESPHome button press: %s, %v", got, commands)
	}
}

func TestScreenPowerPolicy(t *testing.T) {
	g := testGateway(t)
	var commands []string
	g.systemManagement.run = func(_ context.Context, args ...string) error {
		commands = append(commands, strings.Join(args, " "))
		return nil
	}
	ctx := context.Background()
	g.local[powerEntity] = entity{State: "on"}
	g.syncSystemPerformance(ctx)
	if len(commands) != 0 {
		t.Fatalf("factory policy changed system frequencies: %v", commands)
	}

	request := httptest.NewRequest(http.MethodPut, "/api/system", strings.NewReader(`{"power_policy":"screen-performance"}`))
	res := httptest.NewRecorder()
	g.systemSettingsAPI(res, request)
	if res.Code != http.StatusOK {
		t.Fatalf("save policy: HTTP %d", res.Code)
	}
	g.syncSystemPerformance(ctx)
	g.syncSystemPerformance(ctx)
	g.local[powerEntity] = entity{State: "off"}
	g.syncSystemPerformance(ctx)
	g.local[powerEntity] = entity{State: "on"}
	g.syncSystemPerformance(ctx)
	g.setTemporaryConsole(true)
	g.syncSystemPerformance(ctx)
	if want := []string{"start " + displayPerformanceUnit, "stop " + displayPerformanceUnit,
		"start " + displayPerformanceUnit, "stop " + displayPerformanceUnit}; !reflect.DeepEqual(commands, want) {
		t.Fatalf("performance commands: %v, want %v", commands, want)
	}
	var saved systemSettings
	if err := readJSON(filepath.Join(g.data, systemSettingsFile), &saved); err != nil || saved.PowerPolicy != screenPowerPolicy {
		t.Fatalf("persisted policy: %+v, %v", saved, err)
	}
}

func TestDisplayPerformanceFrequencyRestore(t *testing.T) {
	sys, runtime := t.TempDir(), t.TempDir()
	frequencies := map[string]string{
		"devices/system/cpu/cpufreq/policy0/scaling_min_freq": "408000",
		"devices/system/cpu/cpufreq/policy0/scaling_max_freq": "1800000",
		"devices/system/cpu/cpufreq/policy0/scaling_governor": "ondemand",
		"class/devfreq/fde60000.gpu/min_freq":                 "200000000",
		"class/devfreq/fde60000.gpu/max_freq":                 "0",
		"class/devfreq/fde60000.gpu/available_frequencies":    "400000000 800000000 200000000",
		"class/devfreq/fdf80200.rkvdec/min_freq":              "297000000",
		"class/devfreq/fdf80200.rkvdec/max_freq":              "400000000",
	}
	for file, value := range frequencies {
		path := filepath.Join(sys, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(action string) {
		t.Helper()
		if out, err := exec.Command("sh", "../linux/rock3c-peripherals/set-display-performance", action, sys, runtime).CombinedOutput(); err != nil {
			t.Fatalf("%s failed: %v, %s", action, err, out)
		}
	}
	check := func(file, expected string) {
		t.Helper()
		out, err := os.ReadFile(filepath.Join(sys, file))
		if err != nil || strings.TrimSpace(string(out)) != expected {
			t.Fatalf("%s: %q, %v, want %q", file, out, err, expected)
		}
	}
	run("boost")
	check("devices/system/cpu/cpufreq/policy0/scaling_min_freq", "1800000")
	check("class/devfreq/fde60000.gpu/min_freq", "800000000")
	check("class/devfreq/fdf80200.rkvdec/min_freq", "297000000")
	run("restore")
	for file, value := range frequencies {
		check(file, value)
	}
}

func TestAdminPasswordChange(t *testing.T) {
	g := testGateway(t)
	const current = "password-change"
	const other = "other-session"
	g.sessions[current] = time.Now().Add(time.Minute)
	g.sessions[other] = time.Now().Add(time.Minute)
	router := g.routes()
	call := func(path, body, session string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if session != "" {
			req.AddCookie(&http.Cookie{Name: adminCookie, Value: session})
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res.Code
	}
	const submit = `{"current_password":"integration-password","new_password":"new-admin-password","confirm_password":"new-admin-password"}`
	if status := call("/api/system/password", submit, ""); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated password change: HTTP %d", status)
	}
	bad := strings.Replace(submit, "integration-password", "wrong", 1)
	if status := call("/api/system/password", bad, current); status != http.StatusForbidden {
		t.Fatalf("incorrect current password: HTTP %d", status)
	}
	oldAccount := g.account
	if status := call("/api/system/password", submit, current); status != http.StatusOK || len(g.sessions) != 0 {
		t.Fatalf("password change: HTTP %d, remaining sessions=%d", status, len(g.sessions))
	}
	if g.account.Username != oldAccount.Username || g.account.Salt == oldAccount.Salt || g.account.Hash == oldAccount.Hash {
		t.Fatal("password change did not rotate the salt and hash while preserving the username")
	}
	var saved account
	if err := readJSON(filepath.Join(g.data, "account.json"), &saved); err != nil || saved != g.account {
		t.Fatal("new password was not persisted")
	}
	if status := call("/api/login", `{"username":"admin","password":"integration-password"}`, ""); status != http.StatusUnauthorized {
		t.Fatalf("old password still accepted: HTTP %d", status)
	}
	if status := call("/api/login", `{"username":"admin","password":"new-admin-password"}`, ""); status != http.StatusOK {
		t.Fatalf("new password rejected: HTTP %d", status)
	}
}
