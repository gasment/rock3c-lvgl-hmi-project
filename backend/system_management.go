package main

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	systemSettingsFile = "system-management.json"
	systemRebootEntity = "panel.system_reboot"
	temporaryTTYEntity = "panel.temporary_console"
	factoryPowerPolicy = "factory"
	screenPowerPolicy  = "screen-performance"
)

type systemSettings struct {
	PowerPolicy string `json:"power_policy"`
}

type systemStatus struct {
	Available  bool   `json:"available"`
	Console    bool   `json:"temporary_console"`
	Boost      bool   `json:"boost_active"`
	BoostError string `json:"performance_error,omitempty"`
}

type systemManagement struct {
	operation sync.Mutex
	settings  systemSettings
	status    systemStatus
	wake      chan struct{}
	run       func(context.Context, ...string) error
}

func (g *gateway) loadSystemManagement() error {
	g.systemManagement.settings.PowerPolicy = factoryPowerPolicy
	if err := optionalJSON(filepath.Join(g.data, systemSettingsFile), &g.systemManagement.settings); err != nil {
		return err
	}
	if !validPowerPolicy(g.systemManagement.settings.PowerPolicy) {
		return errors.New("无效的电源策略")
	}
	g.systemManagement.wake = make(chan struct{}, 1)
	if os.Getenv("HMI_SYSTEMD_MANAGEMENT") == "1" {
		g.systemManagement.status.Available = true
		g.systemManagement.run = runSystemControl
		g.systemManagement.status.Console = temporaryConsoleRequested()
	}
	return nil
}

func temporaryConsoleRequested() bool {
	if os.Getenv("HMI_SYSTEMD_MANAGEMENT") != "1" {
		return false
	}
	_, err := os.Stat(displayConsoleMarker)
	return err == nil
}

func validPowerPolicy(policy string) bool {
	return policy == factoryPowerPolicy || policy == screenPowerPolicy
}

func runSystemControl(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "/usr/bin/systemctl", append([]string{"--no-ask-password"}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (g *gateway) systemSettingsAPI(w http.ResponseWriter, r *http.Request) {
	var input systemSettings
	if r.Method == http.MethodPut && !decode(w, r, &input) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Method == http.MethodPut {
		if !validPowerPolicy(input.PowerPolicy) {
			failure(w, http.StatusBadRequest, "无效的电源策略")
			return
		}
		if input != g.systemManagement.settings {
			if err := writeJSON(filepath.Join(g.data, systemSettingsFile), input); err != nil {
				failure(w, http.StatusInternalServerError, "无法保存电源策略")
				return
			}
			g.systemManagement.settings = input
			g.notify()
			signalUpdate(g.systemManagement.wake)
		}
	}
	jsonResponse(w, http.StatusOK, struct {
		systemSettings
		systemStatus
	}{g.systemManagement.settings, g.systemManagement.status})
}

func (g *gateway) runSystemPerformance(ctx context.Context) {
	if g.systemManagement.run == nil {
		return
	}
	for {
		g.syncSystemPerformance(ctx)
		select {
		case <-ctx.Done():
			return
		case <-g.systemManagement.wake:
		}
	}
}

func (g *gateway) syncSystemPerformance(ctx context.Context) {
	g.mu.Lock()
	desired := g.systemManagement.settings.PowerPolicy == screenPowerPolicy && !g.systemManagement.status.Console &&
		g.local[powerEntity].State == "on"
	current := g.systemManagement.status
	g.mu.Unlock()
	if current.Boost == desired && current.BoostError == "" {
		return
	}

	verb := "stop"
	if desired {
		verb = "start"
	}
	err := g.systemManagement.run(ctx, verb, displayPerformanceUnit)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		g.systemManagement.status.Boost = desired
		g.systemManagement.status.BoostError = ""
	} else {
		g.systemManagement.status.BoostError = "无法应用调频策略：" + err.Error()
	}
	if g.systemManagement.status != current {
		g.notify()
	}
}

func (g *gateway) consoleActive() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.systemManagement.status.Console
}

func (g *gateway) systemButton(id, action string) error {
	if action != "button.press" {
		return errors.New("系统按钮需要执行 button.press")
	}
	if g.systemManagement.run == nil {
		return errors.New("当前运行环境未启用 systemd 系统管理")
	}
	if !g.systemManagement.operation.TryLock() {
		return errors.New("另一项系统操作正在执行")
	}
	defer g.systemManagement.operation.Unlock()
	if id == systemRebootEntity {
		if err := g.systemManagement.run(context.Background(), "--no-block", "start", systemRebootUnit); err != nil {
			return fmt.Errorf("无法请求系统重启：%w", err)
		}
		return nil
	}
	return g.enterTemporaryConsole()
}

func (g *gateway) setTemporaryConsole(active bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.systemManagement.status.Console = active
	if active {
		signalUpdate(g.panel.change)
	} else {
		g.beginPanelLocked("resume")
	}
	signalUpdate(g.systemManagement.wake)
	g.notify()
}

func (g *gateway) enterTemporaryConsole() error {
	if g.consoleActive() {
		return nil
	}
	g.backlightWork.Lock()
	g.setTemporaryConsole(true)
	g.mu.Lock()
	backlightOff := g.local[powerEntity].State == "off"
	g.mu.Unlock()
	if backlightOff {
		if err := g.wakeBacklight(); err != nil {
			g.setTemporaryConsole(false)
			g.backlightWork.Unlock()
			return fmt.Errorf("无法点亮控制台：%w", err)
		}
	}
	g.backlightWork.Unlock()

	g.mu.Lock()
	stopped := g.panel.stopped
	g.mu.Unlock()
	if stopped != nil {
		select {
		case <-stopped:
		case <-time.After(3 * time.Second):
			g.setTemporaryConsole(false)
			return errors.New("面板未释放显示设备")
		}
	}
	err := g.systemManagement.run(context.Background(), "start", displayConsoleUnit)
	if err != nil {
		// If a system job continued after its caller timed out, respect its boot-scoped marker.
		if _, markerErr := os.Stat(displayConsoleMarker); markerErr != nil {
			g.setTemporaryConsole(false)

		}
		return fmt.Errorf("无法切换临时控制台：%w", err)
	}
	return nil
}

func validAdminPassword(password string) bool {
	return len(password) <= 256 && len([]rune(password)) >= 10
}

func (g *gateway) recordPasswordAttempt(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failures = slices.DeleteFunc(g.failures, func(t time.Time) bool { return now.Sub(t) > time.Minute })
	if len(g.failures) >= 8 {
		return false
	}
	g.failures = append(g.failures, now)
	return true
}

func (g *gateway) changeAdminPassword(w http.ResponseWriter, r *http.Request) {
	if !g.loginWork.TryLock() {
		failure(w, http.StatusTooManyRequests, "正在验证密码，请稍后再试")
		return
	}
	defer g.loginWork.Unlock()
	var input struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
		Confirm string `json:"confirm_password"`
	}
	if !decode(w, r, &input) {
		return
	}
	if len(input.Current) > 256 || !validAdminPassword(input.New) || input.Confirm != input.New {
		failure(w, http.StatusBadRequest, "新密码至少 10 个字符，且两次输入须一致")
		return
	}
	now := time.Now()
	if !g.recordPasswordAttempt(now) {
		failure(w, http.StatusTooManyRequests, "密码验证次数过多，请稍后再试")
		return
	}
	candidate, err := passwordHash(input.Current, g.account.Salt)
	if err != nil || subtle.ConstantTimeCompare([]byte(candidate), []byte(g.account.Hash)) != 1 {
		failure(w, http.StatusForbidden, "当前密码错误")
		return
	}
	salt := hex.EncodeToString(randomBytes(16))
	hash, err := passwordHash(input.New, salt)
	if err != nil {
		failure(w, http.StatusInternalServerError, "无法生成新密码")
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !time.Now().Before(g.sessions[cookie(r, adminCookie)]) {
		failure(w, http.StatusUnauthorized, "请重新登录")
		return
	}
	next := account{Username: g.account.Username, Salt: salt, Hash: hash}
	if err := writeJSON(filepath.Join(g.data, "account.json"), next); err != nil {
		failure(w, http.StatusInternalServerError, "无法保存新密码")
		return
	}
	g.account = next
	clear(g.sessions)
	g.failures = nil
	g.notify()
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	jsonResponse(w, http.StatusOK, object{"ok": true})
}
