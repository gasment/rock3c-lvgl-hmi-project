package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const audioSettingsFile = "audio.json"
const maxAudioQueue = 8
const max98357ADevice = "CARD=MAX98357A,DEV=0"
const audioSDEnabledEntity = "panel.audio_sd_enabled"
const audioTouchEntity = "panel.audio_touch_enabled"
const audioTouchVolumeEntity = "panel.audio_touch_volume"
const builtinTouchAudio = "触屏提示音"
const builtinRollerAudio = "滚轮棘轮音"
const audioVolumeEntity = "panel.audio_volume"

type audioDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type audioSettings struct {
	TouchEnabled bool   `json:"touch_enabled"`
	TouchSource  string `json:"touch_source"`
	TouchVolume  int    `json:"touch_volume"`
	Device       string `json:"device"`
	Volume       int    `json:"volume"`
	SDEnabled    bool   `json:"sd_enabled"`
}

type audioJob struct {
	source string
	device string
	volume int
}

type audioRuntime struct {
	mu            sync.Mutex
	config        audioSettings
	devices       func() []audioDevice
	play          func(context.Context, audioJob) error
	ctx           context.Context
	cancel        context.CancelFunc
	finished      chan struct{}
	queue         []audioJob
	current       string
	currentDevice string
	lastErr       string
	closed        bool
	lastTouch     time.Time
	lastRatchet   time.Time
	// Identify the playback origin, since a notification may use the same
	// file as a custom press sound. Only a press may be interrupted.
	currentTouch bool
	ratchetUntil time.Time
	ratchet      *ratchetStream
}

func alsaAudioDevices(root string) []audioDevice {
	devices := []audioDevice{}
	for _, line := range strings.Split(readTrimmed(filepath.Join(root, "pcm")), "\n") {
		id, name, ok := strings.Cut(line, ":")
		if !ok || !strings.Contains(name, "playback ") {
			continue
		}
		card, pcm, ok := strings.Cut(id, "-")
		cardNumber, cardErr := strconv.Atoi(card)
		pcmNumber, pcmErr := strconv.Atoi(pcm)
		if !ok || cardErr != nil || pcmErr != nil || cardNumber < 0 || pcmNumber < 0 {
			continue
		}
		cardID := readTrimmed(filepath.Join(root, "card"+strconv.Itoa(cardNumber), "id"))
		if cardID == "" || strings.ContainsAny(cardID, ",:={} \t\r\n") {
			continue
		}
		description, _, _ := strings.Cut(name, ":")
		devices = append(devices, audioDevice{fmt.Sprintf("CARD=%s,DEV=%d", cardID, pcmNumber), strings.TrimSpace(description)})
	}
	return devices
}

func audioDeviceID(configured string, devices []audioDevice) string {
	for _, device := range devices {
		if configured == device.ID || (configured == "" && device.ID == max98357ADevice) {
			return device.ID
		}
	}
	if configured == "" && len(devices) > 0 {
		return devices[0].ID
	}
	return ""
}

func (g *gateway) loadAudio(ctx context.Context) error {
	g.audio.ctx = ctx
	g.audio.config = audioSettings{Volume: 25, TouchVolume: -1, SDEnabled: true}
	g.audio.devices = func() []audioDevice { return alsaAudioDevices("/proc/asound") }
	g.audio.play = g.playAudio
	if err := optionalJSON(filepath.Join(g.data, audioSettingsFile), &g.audio.config); err != nil {
		return err
	}
	if g.audio.config.Volume < 0 || g.audio.config.Volume > 100 {
		return errors.New("音量须为 0 到 100")
	}
	// Older audio settings share the main volume. Keep their effective level on upgrade.
	if g.audio.config.TouchVolume == -1 {
		g.audio.config.TouchVolume = g.audio.config.Volume
	}
	if g.audio.config.TouchVolume < 0 || g.audio.config.TouchVolume > 100 {
		return errors.New("触屏提示音音量须为 0 到 100")
	}
	g.audioPrefs = g.audio.config
	return nil
}

func (g *gateway) audioSettingsAPI(w http.ResponseWriter, r *http.Request) {
	devices := g.audio.devices()
	g.audio.mu.Lock()
	defer g.audio.mu.Unlock()
	if r.Method == http.MethodPut {
		var req struct {
			Device    *string `json:"device"`
			Volume    *int    `json:"volume"`
			SDEnabled *bool   `json:"sd_enabled"`
		}
		if !decode(w, r, &req) {
			return
		}
		if req.Device == nil || req.Volume == nil || *req.Volume < 0 || *req.Volume > 100 {
			failure(w, 400, "请选择输出并填写 0 到 100 的音量")
			return
		}
		if *req.Device != "" && *req.Device != g.audio.config.Device && audioDeviceID(*req.Device, devices) == "" {
			failure(w, 400, "请选择系统检测到的音频输出")
			return
		}
		next := g.audio.config
		next.Device, next.Volume = *req.Device, *req.Volume
		if req.SDEnabled != nil {
			next.SDEnabled = *req.SDEnabled
		}
		if err := g.saveAudioLocked(next); err != nil {
			failure(w, 500, err)
			return
		}
	}
	jsonResponse(w, 200, object{
		"config": g.audio.config, "devices": devices, "active_device": audioDeviceID(g.audio.config.Device, devices),
		"current": g.audio.current, "queued": len(g.audio.queue), "error": g.audio.lastErr,
	})
}

func (g *gateway) touchAudioSettingsAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled *bool  `json:"enabled"`
		Source  string `json:"source"`
		Volume  *int   `json:"volume"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Enabled == nil {
		failure(w, 400, "请指定触屏提示音开关")
		return
	}
	if req.Volume != nil && (*req.Volume < 0 || *req.Volume > 100) {
		failure(w, 400, "触屏提示音音量须为 0 到 100")
		return
	}
	req.Source = strings.TrimSpace(req.Source)
	if req.Source != "" {
		file, err := g.openAudioAsset(req.Source)
		if err != nil {
			failure(w, 400, err)
			return
		}
		file.Close()
	}
	g.audio.mu.Lock()
	defer g.audio.mu.Unlock()
	next := g.audio.config
	next.TouchEnabled, next.TouchSource = *req.Enabled, req.Source
	if req.Volume != nil {
		next.TouchVolume = *req.Volume
	}
	if err := g.saveAudioLocked(next); err != nil {
		failure(w, 500, err)
		return
	}
	jsonResponse(w, 200, object{"ok": true})
}

func (a *audioRuntime) playTouch(now time.Time) {
	a.playFeedback(now, false)
}

const (
	// Native detents are already spaced by 12 ms. Allow for IPC jitter.
	ratchetInterval  = 9 * time.Millisecond
	feedbackLifetime = 50 * time.Millisecond
)

func (a *audioRuntime) playFeedback(now time.Time, ratchet bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.config.TouchEnabled || a.config.TouchVolume == 0 || a.closed || a.ctx.Err() != nil {
		return
	}
	if ratchet {
		if now.Sub(a.lastRatchet) < ratchetInterval || len(a.queue) > 0 {
			return
		}
		if a.ratchet != nil {
			a.lastTouch, a.lastRatchet = now, now
			if !a.ratchet.offer(now, a.config.TouchVolume) {
				// The previous stream is already draining its idle tail.
				a.ratchetUntil = now.Add(feedbackLifetime)
			}
			return
		}
	} else if now.Sub(a.lastTouch) < 120*time.Millisecond {
		return
	}

	if a.finished != nil && (!ratchet || !a.currentTouch || len(a.queue) > 0) {
		return
	}
	device := audioDeviceID(a.config.Device, a.devices())
	if device == "" || (device == max98357ADevice && !a.config.SDEnabled) || (a.finished != nil && device != a.currentDevice) {
		return
	}
	source := a.config.TouchSource
	if ratchet {
		a.lastRatchet = now
		source = builtinRollerAudio
	} else if source == "" {
		source = builtinTouchAudio
	}
	a.lastTouch = now
	if a.finished != nil {
		// Do not open a second plughw stream. The existing worker takes over
		// as soon as the press player has released the device, with no FIFO.
		a.currentTouch = false
		a.ratchetUntil = now.Add(feedbackLifetime)
		a.cancel()
		return
	}
	a.start(audioJob{source, device, a.config.TouchVolume}, !ratchet)
}

// saveAudioLocked commits settings before changing playback. Call with audio.mu held.
func (g *gateway) saveAudioLocked(next audioSettings) error {
	if next == g.audio.config {
		return nil
	}
	if err := writeJSON(filepath.Join(g.data, audioSettingsFile), next); err != nil {
		return fmt.Errorf("无法保存音频设置：%w", err)
	}
	if next.Device != g.audio.config.Device || !next.TouchEnabled || next.TouchVolume == 0 {
		g.audio.cancelFeedback()
	}
	g.audio.config = next
	if !next.SDEnabled {
		g.audio.queue = slices.DeleteFunc(g.audio.queue, func(job audioJob) bool {
			return job.device == max98357ADevice
		})
		if g.audio.currentDevice == max98357ADevice && g.audio.cancel != nil {
			g.audio.cancelFeedback()
			g.audio.cancel()
		}
	}
	g.mu.Lock()
	g.audioPrefs = next
	g.publishLocalLocked(nil, audioTouchEntity)
	g.mu.Unlock()
	return nil
}

func (s audioSettings) addEntities(entities map[string]entity) {
	sd := "off"
	if s.SDEnabled {
		sd = "on"
	}
	entities[audioSDEnabledEntity] = entity{sd, object{"friendly_name": "MAX98357A SD 使能"}}
	touch := "off"
	if s.TouchEnabled {
		touch = "on"
	}
	entities[audioTouchEntity] = entity{touch, object{"friendly_name": "触屏提示音"}}
	entities[audioTouchVolumeEntity] = entity{s.TouchVolume, object{
		"friendly_name": "触屏提示音音量", "unit_of_measurement": "%", "min": 0, "max": 100, "step": 1,
	}}
	entities[audioVolumeEntity] = entity{s.Volume, object{
		"friendly_name": "音频音量", "unit_of_measurement": "%", "min": 0, "max": 100, "step": 1,
	}}
}

func (g *gateway) audioEntityCommand(id, action string, data object) error {
	g.audio.mu.Lock()
	defer g.audio.mu.Unlock()
	next := g.audio.config
	if id == audioSDEnabledEntity || id == audioTouchEntity {
		enabled := &next.SDEnabled
		if id == audioTouchEntity {
			enabled = &next.TouchEnabled
		}
		switch strings.TrimPrefix(action, "switch.") {
		case "turn_on":
			*enabled = true
		case "turn_off":
			*enabled = false
		case "toggle":
			*enabled = !*enabled
		default:
			return errors.New("无效的音频开关操作")
		}
	} else {
		volume, ok := data["value"].(float64)
		if action != "number.set_value" || !ok || volume < 0 || volume > 100 || math.Trunc(volume) != volume {
			return errors.New("音量须通过 number.set_value 设置为 0–100 的整数")
		}
		if id == audioTouchVolumeEntity {
			next.TouchVolume = int(volume)
		} else {
			next.Volume = int(volume)
		}
	}
	return g.saveAudioLocked(next)
}

func (g *gateway) audioPlaybackAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
		Source string `json:"source"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := g.audioCommand("audio."+req.Action, req.Source); err != nil {
		failure(w, 400, err)
		return
	}
	jsonResponse(w, 200, object{"ok": true})
}

func (g *gateway) audioCommand(action, source string) error {
	switch action {
	case "audio.test":
		return g.audio.enqueue("")
	case "audio.play":
		if _, err := audioSourceName(source); err != nil {
			return err
		}
		return g.audio.enqueue(source)
	case "audio.stop":
		g.audio.stop()
		return nil
	default:
		return errors.New("音频支持播放、试音和停止")
	}
}

func (a *audioRuntime) enqueue(source string) error {
	devices := a.devices()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.ctx.Err() != nil {
		return errors.New("音频服务正在关闭")
	}
	device := audioDeviceID(a.config.Device, devices)
	if device == "" {
		return errors.New("未找到配置的 ALSA 输出，请检查接线和音频设置")
	}
	if device == max98357ADevice && !a.config.SDEnabled {
		return errors.New("MAX98357A 的 SD 使能已关闭")
	}
	if len(a.queue) >= maxAudioQueue {
		return errors.New("音频队列已满")
	}
	job := audioJob{source, device, a.config.Volume}
	if a.finished == nil {
		a.start(job, false)
	} else {
		a.queue = append(a.queue, job)
		if a.ratchet != nil {
			a.cancelFeedback()
		}
	}
	return nil
}

func (a *audioRuntime) start(job audioJob, touch bool) {
	a.currentTouch = touch
	a.finished = make(chan struct{})
	go a.run(job, a.begin(job))
}

// begin is called with mu held, before an enqueued job is visible to stop.
func (a *audioRuntime) begin(job audioJob) context.Context {
	a.current = job.source
	a.currentDevice = job.device
	if a.current == "" {
		a.current = "测试音"
	}
	a.lastErr = ""
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel
	if job.source == builtinRollerAudio {
		a.ratchet = &ratchetStream{ctx: ctx, volume: job.volume}
	}
	return ctx
}

func (a *audioRuntime) run(job audioJob, ctx context.Context) {
	for {
		err := a.play(ctx, job)
		a.mu.Lock()
		if err != nil && ctx.Err() == nil {
			a.lastErr = err.Error()
		}
		a.cancel()
		a.cancel = nil
		a.currentTouch = false
		a.ratchet = nil
		until := a.ratchetUntil
		a.ratchetUntil = time.Time{}
		switch {
		case a.ctx.Err() == nil && len(a.queue) > 0:
			job = a.queue[0]
			a.queue = a.queue[1:]
		case !until.IsZero() && time.Now().Before(until) && a.ctx.Err() == nil:
			// Stop, shutdown, mute and device changes clear this deadline.
			job = audioJob{builtinRollerAudio, job.device, a.config.TouchVolume}
		default:
			a.current, a.currentDevice = "", ""
			a.queue = nil
			close(a.finished)
			a.finished = nil
			a.mu.Unlock()
			return
		}
		ctx = a.begin(job)
		a.mu.Unlock()
	}
}

// Call with mu held. Do not interrupt a notification or test tone.
func (a *audioRuntime) cancelFeedback() {
	a.currentTouch = false
	a.ratchetUntil = time.Time{}
	if a.ratchet != nil {
		a.ratchet = nil
		a.cancel()
	}
}

func (a *audioRuntime) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.queue = nil
	a.cancelFeedback()
	a.lastErr = ""
	if a.cancel != nil {
		a.cancel()
	}
}

func (a *audioRuntime) close() {
	a.mu.Lock()
	a.closed = true
	a.cancelFeedback()
	a.queue = nil
	if a.cancel != nil {
		a.cancel()
	}
	done := a.finished
	a.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (g *gateway) playAudio(ctx context.Context, job audioJob) error {
	if job.source == builtinRollerAudio {
		g.audio.mu.Lock()
		stream := g.audio.ratchet
		g.audio.mu.Unlock()
		if stream == nil {
			return context.Canceled
		}
		return playRatchet(ctx, job.device, stream)
	}
	if job.source == builtinTouchAudio {
		const rate = 48000
		return playPCM(ctx, job.device, rate, bytes.NewReader(audioTone(rate, 60, 960, 9500, job.volume)), "--buffer-time=60000")
	}
	if strings.EqualFold(filepath.Ext(job.source), ".mp3") {
		file, err := g.openAudioAsset(job.source)
		if err != nil {
			return err
		}
		defer file.Close()
		return playMP3(ctx, job, io.LimitReader(file, maxAudioBytes))
	}

	samples, rate, err := g.audioPCM(job.source, job.volume)
	if err != nil {
		return err
	}
	return playPCM(ctx, job.device, rate, bytes.NewReader(samples))
}

func playMP3(ctx context.Context, job audioJob, source io.Reader) error {
	const rate = 48000
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	scale := strconv.Itoa(job.volume * 32768 / 100)
	decoder := exec.CommandContext(ctx, "/usr/bin/mpg123.bin", "-q", "-s", "--encoding", "s16",
		"--rate", strconv.Itoa(rate), "--stereo", "--scale", scale, "-")
	decoder.Stdin = source
	pcm, err := decoder.StdoutPipe()
	if err != nil {
		return fmt.Errorf("无法读取 MP3 解码输出：%w", err)
	}
	defer pcm.Close()
	if err := decoder.Start(); err != nil {
		return fmt.Errorf("无法启动 MP3 解码器：%w", err)
	}

	// mpg123 can exit successfully on malformed input with no decoded frames.
	var firstFrame [4]byte
	if _, err := io.ReadFull(pcm, firstFrame[:]); err != nil {
		cancel()
		_ = decoder.Wait()
		return errors.New("MP3 解码失败：没有可播放的音频帧")
	}
	playErr := playPCM(ctx, job.device, rate, io.MultiReader(bytes.NewReader(firstFrame[:]), pcm))
	if playErr != nil {
		cancel()
		_ = decoder.Wait()
		return playErr
	}
	if err := decoder.Wait(); err != nil {
		return fmt.Errorf("MP3 解码中断：%w", err)
	}
	return nil
}

func playPCM(ctx context.Context, device string, rate int, samples io.Reader, options ...string) error {
	args := []string{"-q", "-N", "-D", "plughw:" + device,
		"-t", "raw", "-f", "S16_LE", "-r", strconv.Itoa(rate), "-c", "2"}
	cmd := exec.CommandContext(ctx, "/usr/bin/aplay", append(args, options...)...)
	cmd.Stdin = samples
	// aplay writes diagnostics to stderr. Output retains a bounded excerpt on failure.
	if _, err := cmd.Output(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if msg := strings.TrimSpace(string(exitErr.Stderr)); msg != "" {
				return fmt.Errorf("ALSA 播放失败：%s", msg)
			}
		}
		return fmt.Errorf("ALSA 播放失败：%w", err)
	}
	return nil
}
