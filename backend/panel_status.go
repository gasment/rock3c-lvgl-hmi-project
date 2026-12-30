package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const panelDir = "/opt/rock3c-lvgl-hmi/bin/"
const panelRun = "/run/rock3c-lvgl-hmi"
const panelTimeout = 180 * time.Second
const panelGrace = 30 * time.Second

// All lifecycle state belongs to g.mu. One supervisor reaps an attempt's
// processes before starting another. A save never waits for DRM or a child.
type panelRuntime struct {
	inputGate                 *inputGate
	processStarted            time.Time
	lvglVersion, renderer     string
	paused                    bool
	nativePage                string
	change                    chan struct{}
	themeChanged              chan struct{}
	stopped                   chan struct{}
	task, revision            uint64
	phase, reason             string
	started, warning, release time.Time
	timeout, grace            time.Duration
}

func (p *panelRuntime) runtimeSeconds(now time.Time) any {
	if p.processStarted.IsZero() {
		return nil
	}
	return max(0, int(now.Sub(p.processStarted)/time.Second))
}

func (p *panelRuntime) runtimeEntity(now time.Time) entity {
	seconds := p.runtimeSeconds(now)
	if seconds == nil {
		seconds = "unavailable"
	}
	return entity{State: seconds, Attributes: object{"friendly_name": "面板运行时长", "unit_of_measurement": "s", "device_class": "duration"}}
}

// Start/stop are serialized by the panel supervisor. Keep the last detected
// renderer while stopped, but never carry the running time across processes.
func (g *gateway) panelProcess(start time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.panel.processStarted = start
	g.publishLocalLocked(nil, panelRuntimeEntity)
}

func (g *gateway) panelRenderer(task uint64, line string) {
	fields := strings.Fields(line)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "LVGL=") || !strings.HasPrefix(fields[1], "draw=") {
		return
	}
	version, draw := fields[0][5:], fields[1][5:]
	if version == "" || draw == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.panel.task != task || g.panel.processStarted.IsZero() {
		return
	}
	g.panel.lvglVersion, g.panel.renderer = version, draw
	log.Printf("PANEL renderer LVGL=%s draw=%s", version, draw)
}

func (p *panelRuntime) protected(now time.Time) bool {
	return (p.phase == "loading" || p.phase == "failed") && now.Before(p.release)
}
func (g *gateway) panelStatus() object {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.panel
	if p.change == nil {
		return object{"platform": "lvgl", "state": "pending"}
	}
	now := time.Now()
	return object{"platform": "lvgl", "state": p.phase, "task": p.task, "revision": p.revision,
		"lvgl_version": p.lvglVersion, "renderer": p.renderer, "runtime_seconds": p.runtimeSeconds(now),
		"protected": p.protected(now), "reason": p.reason, "saved_revision": g.project.Revision, "editor": isEditor(g.project.Layout)}
}
func (g *gateway) managePanel(w http.ResponseWriter, r *http.Request) {
	var cmd struct{ Action string }
	if !decode(w, r, &cmd) {
		return
	}
	if err := g.controlPanel(cmd.Action); err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, errPanelUnavailable) {
			code = http.StatusConflict
		}
		failure(w, code, err)
		return
	}
	jsonResponse(w, 200, g.panelStatus())
}

var errPanelUnavailable = errors.New("面板未启用或处于临时控制台")

// Both the overview and local button submit requests to the same supervisor.
func (g *gateway) controlPanel(action string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := &g.panel
	if p.change == nil || g.systemManagement.status.Console {
		return errPanelUnavailable
	}
	switch action {
	case "stop":
		if !p.paused {
			p.paused = true
			p.phase = "stopping"
			p.reason = "stop"
			p.task++
			g.backlightRuntime.lastActivity = time.Now()
			signalUpdate(p.change)
			signalUpdate(g.backlightInput)
		}
	case "start", "restart":
		if p.paused || action == "restart" {
			p.paused = false
			g.beginPanelLocked(action)
		}
	default:
		return errors.New("未知面板操作")
	}
	return nil
}
func (g *gateway) beginPanelLocked(reason string) {
	p := &g.panel
	if p.change == nil || p.paused || g.systemManagement.status.Console {
		return
	}
	p.task++
	p.nativePage = ""
	if g.project.Scene != nil {
		p.nativePage = g.project.Scene.Page
	}
	p.phase, p.reason, p.revision = "loading", reason, g.project.Revision
	p.started = time.Now()
	p.warning = p.started.Add(p.timeout)
	p.release = p.warning.Add(p.grace)
	log.Printf("PANEL begin task=%d revision=%d reason=%s timeout=%s grace=%s", p.task, p.revision, reason, p.timeout, p.grace)
	signalUpdate(p.change)
	signalUpdate(g.backlightInput)
}
func (g *gateway) panelPhase(task uint64, phase string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if task != g.panel.task || g.systemManagement.status.Console {
		return false
	}
	g.panel.phase = phase
	if phase == "ready" || phase == "expired" {
		g.backlightRuntime.lastActivity = time.Now()
		g.backlightRuntime.hasLux = false
		signalUpdate(g.backlightInput)
	}
	log.Printf("PANEL task=%d revision=%d phase=%s elapsed=%s protected=%t", task, g.panel.revision, phase, time.Since(g.panel.started).Round(time.Millisecond), g.panel.protected(time.Now()))
	return true
}
func testDuration(key string, normal time.Duration) time.Duration {
	if os.Getenv("HMI_PANEL_ACCEPTANCE") == "1" {
		if d, err := time.ParseDuration(os.Getenv(key)); err == nil && d >= time.Second && d <= normal {
			return d
		}
	}
	return normal
}
func (g *gateway) startPanel(ctx context.Context, port int) {
	if os.Getenv("HMI_PANEL") != "1" {
		return
	}
	g.mu.Lock()
	g.panel = panelRuntime{change: make(chan struct{}, 1), timeout: testDuration("HMI_SPLASH_TIMEOUT", panelTimeout), grace: testDuration("HMI_SPLASH_GRACE", panelGrace), phase: "console"}
	g.panel.themeChanged = make(chan struct{}, 1)
	g.beginPanelLocked("startup")
	wake := g.panel.change
	g.mu.Unlock()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
			}
			g.mu.Lock()
			if g.panel.paused {
				g.panel.phase = "stopped"
				g.mu.Unlock()
				continue
			}
			if g.systemManagement.status.Console {
				g.panel.phase = "console"
				g.mu.Unlock()
				continue
			}
			stopped := make(chan struct{})
			g.panel.stopped = stopped
			p, theme, deviceName := g.panel, g.currentThemeLocked().State.(string), g.config.DeviceName
			g.mu.Unlock()
			g.runAttempt(ctx, p, port, theme, deviceName)
			close(stopped)
			g.mu.Lock()
			if g.panel.task == p.task && !g.systemManagement.status.Console && ctx.Err() == nil {
				if g.panel.phase == "ready" {
					g.beginPanelLocked("offline")
				} else {
					// A missing DSI or a crashed splash must never reset the
					// deadline for a still-unfinished revision.
					signalUpdate(wake)
				}
			}
			g.mu.Unlock()
		}
	}()
}

func panelDevices() (string, string) {
	var card, touch string
	paths, _ := filepath.Glob("/sys/class/drm/card*-DSI-*/status")
	for _, path := range paths {
		b, _ := os.ReadFile(path)
		if strings.TrimSpace(string(b)) == "connected" {
			card = "/dev/dri/" + strings.Split(filepath.Base(filepath.Dir(path)), "-")[0]
			break
		}
	}
	paths, _ = filepath.Glob("/sys/class/input/event*/device/name")
	for _, path := range paths {
		b, _ := os.ReadFile(path)
		if strings.Contains(string(b), "GT9271") {
			touch = "/dev/input/" + filepath.Base(filepath.Dir(filepath.Dir(path)))
			break
		}
	}
	if os.Getenv("HMI_PANEL_ACCEPTANCE") == "1" && os.Getenv("HMI_TEST_TOUCH") != "" {
		touch = os.Getenv("HMI_TEST_TOUCH")
	}
	return card, touch
}

type panelChild struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (c *panelChild) stop() {
	if c == nil {
		return
	}
	_ = c.cmd.Process.Kill()
	<-c.done
}
func launchPanel(cmd *exec.Cmd, events chan<- string, kind string) (*panelChild, error) {
	cmd.Dir = panelRun
	cmd.Stderr = os.Stderr
	var output *os.File
	if cmd.Stdout == nil {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		output = r
		cmd.Stdout = w
		defer w.Close()
	}
	if err := cmd.Start(); err != nil {
		if output != nil {
			output.Close()
		}
		return nil, err
	}
	child := &panelChild{cmd, make(chan struct{})}
	go func() {
		defer close(child.done)
		if output != nil {
			defer output.Close()
			scanner := bufio.NewScanner(output)
			for scanner.Scan() {
				line := scanner.Text()
				key, _, _ := strings.Cut(line, " ")
				if kind == "scene" && strings.HasPrefix(key, "LVGL=") {
					select {
					case events <- line:
					default:
					}
					continue
				}
				switch key {
				case "VISIBLE", "COMPLETE", "CONSOLE", "HMI_PREPARED", "HMI_PRESENTED", "FAILED":
					log.Printf("PANEL %s %s", kind, line)
					select {
					case events <- key:
					default:
					}
				case "KMS_MODESET", "TOUCH_DEV", "SNAPSHOT", "THEME":
					log.Printf("PANEL %s", line)
				}
			}
		}
		err := cmd.Wait()
		if err != nil && cmd.ProcessState.ExitCode() != -1 {
			log.Printf("PANEL %s exit: %v", kind, err)
		}
	}()
	return child, nil
}

func (g *gateway) runAttempt(ctx context.Context, p panelRuntime, port int, theme, deviceName string) {
	now := time.Now()
	if p.phase == "loading" && !now.Before(p.warning) {
		if !g.panelPhase(p.task, "failed") {
			return
		}
		p.phase = "failed"
	}
	if p.phase == "failed" && !now.Before(p.release) {
		if !g.panelPhase(p.task, "expired") {
			return
		}
		p.phase = "expired"
	}
	card, touch := panelDevices()
	input, err := g.openInputGate()
	if err != nil {
		log.Printf("PANEL input gate: %v", err)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
		return
	}
	defer g.closeInputGate(input)
	events := make(chan string, 16)
	var splash, scene, link *panelChild
	var actions *panelActions
	var diagnostics net.Conn
	var ctrl, gate *os.File
	var splashExit, sceneExit, linkExit <-chan struct{}
	stopScene := func() {
		if diagnostics != nil {
			g.detachPerformance(diagnostics)
			diagnostics = nil
		}
		g.detachActions(actions)
		actions = nil
		scene.stop()
		if scene != nil {
			g.panelProcess(time.Time{})
		}
		link.stop()
		scene, link = nil, nil
		sceneExit, linkExit = nil, nil
		if gate != nil {
			gate.Close()
			gate = nil
		}
	}
	stopSplash := func() {
		splash.stop()
		splash = nil
		splashExit = nil
		if ctrl != nil {
			ctrl.Close()
			ctrl = nil
		}
	}
	defer stopSplash()
	defer stopScene()
	startSplash := func() error {
		if card == "" {
			return fmt.Errorf("no DSI")
		}
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		defer r.Close()
		cmd := exec.Command(panelDir+"hmi-splash", card, touch, panelDir+"splash.ttf", theme, p.reason)
		cmd.Env = append(os.Environ(), "HMI_DEVICE_NAME="+deviceName)
		cmd.Stdin = r
		input.attach(cmd)
		splash, err = launchPanel(cmd, events, "splash")
		if err != nil {
			w.Close()
			return err
		}
		ctrl = w
		splashExit = splash.done
		return nil
	}
	startScene := func() error {
		rd, wr, err := os.Pipe()
		if err != nil {
			return err
		}
		defer rd.Close()
		defer wr.Close()
		signal, release, err := os.Pipe()
		if err != nil {
			return err
		}
		defer signal.Close()
		gate = release
		client := exec.Command(panelDir+"panel-link", "-port", strconv.Itoa(port), "-revision", strconv.FormatUint(p.revision, 10), "-key", filepath.Join(g.data, "display-key"), "-builtin")
		if p.nativePage != "" {
			client.Args = append(client.Args[:len(client.Args)-1], "-scene", p.nativePage)
		}
		client.Stdout = wr
		link, err = launchPanel(client, events, "link")
		if err != nil {
			return err
		}
		linkExit = link.done
		cmd := exec.Command(panelDir+"rock3c-lvgl-hmi", "--drm", card, "60")
		cmd.Stdin = rd
		cmd.ExtraFiles = []*os.File{signal}
		cmd.Env = append(os.Environ(), "HMI_MANAGED_SCENE=1", "HMI_BINDING_PIPE=1", "LVGL_TEST_STATUS_SCENE=1", "LVGL_TEST_GPU_ROTATE=270", "LVGL_TEST_NVG_ANTIALIAS=1", "LVGL_TEST_STATUS_LAYERS=double", "LVGL_TEST_STATUS_LIVE=1", "LVGL_TEST_TOUCH=1", "LVGL_TEST_TOUCH_DEV="+touch)
		if p.nativePage != "" {
			cmd.Env = append(cmd.Env, "HMI_NATIVE_SCENE=1")
			cmd.Env = append(cmd.Env, "HMI_RESOURCE_CACHE="+g.resourceDir())
			host, child, e := actionSocket()
			if e != nil {
				return e
			}
			defer child.Close()
			actions, e = g.attachActions(host, p.task)
			if e != nil {
				host.Close()
				return e
			}
			cmd.ExtraFiles = append(cmd.ExtraFiles, child)
			cmd.Env = append(cmd.Env, "HMI_ACTION_FD=4")
			go g.serveActions(actions)
		}
		if os.Getenv("HMI_CAPTURE") == "1" {
			cmd.Env = append(cmd.Env, "LVGL_TEST_SNAPSHOT=scene.ppm")
		}
		// Diagnostics have their own packet queue. Never block scene launch on them.
		if host, child, e := actionSocket(); e == nil {
			defer child.Close()
			cmd.Env = append(cmd.Env, "HMI_PERF_FD="+strconv.Itoa(3+len(cmd.ExtraFiles)))
			cmd.ExtraFiles = append(cmd.ExtraFiles, child)
			diagnostics = host
		} else {
			log.Printf("PANEL diagnostics unavailable: %v", e)
		}
		input.attach(cmd)
		scene, err = launchPanel(cmd, events, "scene")
		if err == nil {
			g.panelProcess(time.Now())
			if diagnostics != nil {
				g.attachPerformance(diagnostics)
			}
			sceneExit = scene.done
		}
		return err
	}
	if err := startSplash(); err != nil {
		log.Printf("PANEL splash: %v", err)
		select {
		case <-ctx.Done():
		case <-p.change:
			signalUpdate(p.change)
		case <-time.After(time.Second):
		}
		return
	}
	var warning, expiry <-chan time.Time
	if p.phase == "loading" {
		warning = time.After(time.Until(p.warning))
	}
	if p.phase != "expired" {
		expiry = time.After(time.Until(p.release))
	}
	var prepare, fade <-chan time.Time
	ready, failed, handed := false, p.phase != "loading", false
	for {
		select {
		case <-p.themeChanged:
			if ctrl == nil {
				continue
			}
			g.mu.Lock()
			next := g.currentThemeLocked().State.(string)
			g.mu.Unlock()
			if next != theme {
				op := byte('l')
				if next == "dark" {
					op = 'd'
				}
				if _, err := ctrl.Write([]byte{op}); err != nil {
					return
				}
				theme = next
			}
		case <-ctx.Done():
			return
		case <-p.change:
			signalUpdate(p.change)
			return
		case <-splashExit:
			log.Print("PANEL splash offline")
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
			}
			return
		case <-sceneExit:
			if ready || handed {
				return
			}
			stopScene()
		case <-linkExit:
			if ready || handed {
				return
			}
			stopScene()
		case <-prepare:
			prepare = nil
			if err := startScene(); err != nil {
				log.Printf("PANEL scene unavailable: %v", err)
				stopScene()
			}
		case <-fade:
			fade = nil
			if gate != nil {
				handed = true
				gate.Write([]byte("g"))
				gate.Close()
				gate = nil
			}
		case <-warning:
			warning = nil
			failed = true
			prepare, fade = nil, nil
			stopScene()
			handed = false
			if !g.panelPhase(p.task, "failed") {
				return
			}
			ctrl.Write([]byte("f"))
		case <-expiry:
			expiry = nil
			if !g.panelPhase(p.task, "expired") {
				return
			}
		case event := <-events:
			if strings.HasPrefix(event, "LVGL=") {
				g.panelRenderer(p.task, event)
				continue
			}
			switch event {
			case "VISIBLE":
				if failed {
					ctrl.Write([]byte("f"))
				} else {
					prepare = time.After(400 * time.Millisecond)
				}
			case "HMI_PREPARED":
				if !failed && scene != nil {
					ctrl.Write([]byte("c"))
				}
			case "COMPLETE":
				if !failed {
					fade = time.After(320 * time.Millisecond)
				}
			case "HMI_PRESENTED":
				if !failed && scene != nil && !ready {
					ready = true
					warning, expiry = nil, nil
					if !g.panelPhase(p.task, "ready") {
						return
					}
					stopSplash()
				}
			case "CONSOLE":
				if failed {
					go func() {
						if err := g.executeCommand(ctx, temporaryTTYEntity, "button.press", nil, nil); err != nil {
							log.Printf("PANEL tty: %v", err)
						}
					}()
				}
			}
		}
	}
}
