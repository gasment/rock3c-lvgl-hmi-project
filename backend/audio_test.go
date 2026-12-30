package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAudioDeviceIDs(t *testing.T) {
	root := t.TempDir()
	for index, id := range map[string]string{"0": "Analog", "3": "MAX98357A"} {
		folder := filepath.Join(root, "card"+index)
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "id"), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pcm := "00-00: Analog Playback : playback 1\n03-00: MAX98357A : playback 1\n03-01: capture only : capture 1\n"
	if err := os.WriteFile(filepath.Join(root, "pcm"), []byte(pcm), 0600); err != nil {
		t.Fatal(err)
	}
	devices := alsaAudioDevices(root)
	if len(devices) != 2 || audioDeviceID("", devices) != "CARD=MAX98357A,DEV=0" ||
		audioDeviceID("CARD=Analog,DEV=0", devices) != "CARD=Analog,DEV=0" ||
		audioDeviceID("CARD=Missing,DEV=0", devices) != "" {
		t.Fatalf("unexpected ALSA selection: %+v", devices)
	}
}

func TestAudioSettingsPlaybackAndCancellation(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.audio.close)
	g.audio.devices = func() []audioDevice { return []audioDevice{{"CARD=MAX98357A,DEV=0", "MAX98357A"}} }
	started := make(chan audioJob, 3)
	finished := make(chan struct{}, 3)
	release := make(chan struct{}, 1)
	g.audio.play = func(ctx context.Context, job audioJob) error {
		started <- job
		select {
		case <-ctx.Done():
		case <-release:
		}
		finished <- struct{}{}
		return ctx.Err()
	}
	g.sessions["audio-admin"] = time.Now().Add(time.Minute)
	routes := g.routes()
	request := func(method, path, body string, want int, authenticated bool) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.AddCookie(&http.Cookie{Name: adminCookie, Value: "audio-admin"})
		}
		out := httptest.NewRecorder()
		routes.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s got %d, expected %d: %s", method, path, out.Code, want, out.Body)
		}
	}
	waitJob := func() audioJob {
		t.Helper()
		select {
		case job := <-started:
			return job
		case <-time.After(2 * time.Second):
			t.Fatal("playback did not start")
			return audioJob{}
		}
	}
	request("POST", "/api/audio/playback", `{"action":"test"}`, 401, false)
	request("PUT", "/api/audio", `{"device":"CARD=Missing,DEV=0","volume":0}`, 400, true)
	request("PUT", "/api/audio", `{"device":"","volume":37}`, 200, true)
	raw, err := os.ReadFile(filepath.Join(g.data, audioSettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	var saved audioSettings
	if err := json.Unmarshal(raw, &saved); err != nil || saved.Volume != 37 {
		t.Fatalf("wrong persisted settings: %s, %v", raw, err)
	}
	request("POST", "/api/audio/playback", `{"action":"test"}`, 200, true)
	if job := waitJob(); job.source != "" || job.volume != 37 || job.device != "CARD=MAX98357A,DEV=0" {
		t.Fatalf("wrong test job: %+v", job)
	}
	request("POST", "/api/command", `{"binding":"panel.audio_player","action":"audio.play","data":{"source":"assets/audio/first.MP3"}}`, 200, true)
	request("POST", "/api/audio/playback", `{"action":"play","source":"assets/audio/second.wav"}`, 200, true)
	request("POST", "/api/audio/playback", `{"action":"play","source":"assets/../account.json"}`, 400, true)
	release <- struct{}{}
	if job := waitJob(); job.source != "assets/audio/first.MP3" {
		t.Fatalf("jobs played out of order: %+v", job)
	}
	request("POST", "/api/audio/playback", `{"action":"stop"}`, 200, true)
	g.audio.close()
	g.audio.mu.Lock()
	defer g.audio.mu.Unlock()
	if len(finished) != 2 || len(started) != 0 || len(g.audio.queue) != 0 || g.audio.current != "" || g.audio.lastErr != "" {
		t.Fatal("stop did not cancel playback and clear the queue")
	}
}

func TestAudioWAVGainAndRoot(t *testing.T) {
	g := testGateway(t)
	root := t.TempDir()
	var err error
	g.assetRoot, err = os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer g.assetRoot.Close()
	var wave bytes.Buffer
	wave.WriteString("RIFF")
	write := func(v any) {
		if err := binary.Write(&wave, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	write(uint32(40))
	wave.WriteString("WAVEfmt ")
	write(uint32(16))
	write(uint16(1))
	write(uint16(1))
	write(uint32(48000))
	write(uint32(96000))
	write(uint16(2))
	write(uint16(16))
	wave.WriteString("data")
	write(uint32(4))
	write(int16(2000))
	write(int16(-4000))
	if err := os.WriteFile(filepath.Join(root, "tone.wav"), wave.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	result, rate, err := g.audioPCM("assets/tone.wav", 25)
	want := []int16{500, 500, -1000, -1000}
	if err != nil || rate != 48000 || len(result) != 2*len(want) {
		t.Fatalf("wrong PCM result: %v %d %v", result, rate, err)
	}
	for i, sample := range want {
		if got := int16(binary.LittleEndian.Uint16(result[2*i:])); got != sample {
			t.Fatalf("sample %d: got %d, expected %d", i, got, sample)
		}
	}
	if _, _, err := wavStereoPCM(wave.Bytes()[:46], 25); err == nil {
		t.Fatal("truncated WAV was accepted")
	}
	outside := filepath.Join(g.data, "outside.wav")
	if err := os.WriteFile(outside, wave.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escaped.wav")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.audioPCM("assets/escaped.wav", 25); err == nil {
		t.Fatal("an asset symlink escaped the configured root")
	}
}

func TestAudioSDAndVolumeEntities(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.audio.close)
	g.audio.devices = func() []audioDevice {
		return []audioDevice{
			{max98357ADevice, "MAX98357A"}, {"CARD=Analog,DEV=0", "Analog"},
		}
	}
	started := make(chan audioJob, 3)
	g.audio.play = func(ctx context.Context, job audioJob) error {
		started <- job
		<-ctx.Done()
		return ctx.Err()
	}
	nextJob := func() audioJob {
		t.Helper()
		select {
		case job := <-started:
			return job
		case <-time.After(time.Second):
			t.Fatal("queued playback did not start")
			return audioJob{}
		}
	}
	if err := g.audioCommand("audio.test", ""); err != nil {
		t.Fatal(err)
	}
	if nextJob().device != max98357ADevice {
		t.Fatal("MAX98357A was not selected")
	}
	if err := g.audioCommand("audio.play", "assets/audio/amp.mp3"); err != nil {
		t.Fatal(err)
	}

	g.audio.mu.Lock()
	next := g.audio.config
	next.Device = "CARD=Analog,DEV=0"
	err := g.saveAudioLocked(next)
	g.audio.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.localCommand(audioVolumeEntity, "number.set_value", object{"value": float64(63)}); err != nil {
		t.Fatal(err)
	}
	if err := g.audioCommand("audio.play", "assets/audio/analog.mp3"); err != nil {
		t.Fatal(err)
	}
	if err := g.localCommand(audioSDEnabledEntity, "switch.turn_off", nil); err != nil {
		t.Fatal(err)
	}
	if job := nextJob(); job.device != "CARD=Analog,DEV=0" || job.volume != 63 {
		t.Fatalf("shutdown did not preserve only the analog playback: %+v", job)
	}

	g.audio.mu.Lock()
	next = g.audio.config
	next.Device = max98357ADevice
	err = g.saveAudioLocked(next)
	g.audio.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.audioCommand("audio.test", ""); err == nil {
		t.Fatal("disabled MAX98357A accepted a new playback")
	}
	states := g.snapshot()["entities"].(map[string]entity)
	if states[audioSDEnabledEntity].State != "off" || states[audioVolumeEntity].State != 63 {
		t.Fatalf("unexpected published audio state: %+v / %+v", states[audioSDEnabledEntity], states[audioVolumeEntity])
	}
	var saved audioSettings
	if err := readJSON(filepath.Join(g.data, audioSettingsFile), &saved); err != nil || saved.SDEnabled || saved.Volume != 63 {
		t.Fatalf("audio config was not persisted: %+v, %v", saved, err)
	}
	if err := g.localCommand(audioSDEnabledEntity, "switch.turn_on", nil); err != nil {
		t.Fatal(err)
	}
	if err := g.audioCommand("audio.test", ""); err != nil {
		t.Fatal(err)
	}
}

func TestTouchAudioUsesAwakePhysicalPress(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.audio.close)
	g.audio.devices = func() []audioDevice { return []audioDevice{{max98357ADevice, "MAX98357A"}} }
	played := make(chan audioJob, 4)
	g.audio.play = func(_ context.Context, job audioJob) error {
		played <- job
		return nil
	}
	if err := g.localCommand(audioTouchEntity, "switch.turn_on", nil); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.backlightPrefs.WakeTouch = true
	g.local[powerEntity] = entity{State: "off"}
	g.mu.Unlock()
	now := time.Now()
	g.recordDeviceInput(now, true, true)
	g.mu.Lock()
	pending := g.backlightRuntime.inputPending
	g.local[powerEntity] = entity{State: "on"}
	g.mu.Unlock()
	if !pending {
		t.Fatal("first touch did not schedule screen wake")
	}
	g.recordInputActivity(now, true)      // Panel-reported interaction
	g.recordDeviceInput(now, true, false) // keyboard or mouse
	g.recordDeviceInput(now, false, true) // held finger or release
	g.recordDeviceInput(now.Add(time.Second), true, true)
	select {
	case job := <-played:
		if job.source != builtinTouchAudio {
			t.Fatalf("unexpected touch sound: %+v", job)
		}
	case <-time.After(time.Second):
		t.Fatal("awake physical touch did not play")
	}
	if len(played) != 0 {
		t.Fatal("a non-press or wake input played sound")
	}
	if err := g.localCommand(audioTouchEntity, "switch.turn_off", nil); err != nil {
		t.Fatal(err)
	}
	if got := g.snapshot()["entities"].(map[string]entity)[audioTouchEntity].State; got != "off" {
		t.Fatalf("unexpected entity state: %v", got)
	}
}

func TestTouchVolumeIndependentOfMainVolume(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.audio.close)
	if err := os.WriteFile(filepath.Join(g.data, audioSettingsFile), []byte("{\"volume\":37,\"touch_enabled\":true}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := g.loadAudio(context.Background()); err != nil || g.audio.config.TouchVolume != 37 {
		t.Fatalf("existing audio volume was not carried over: %+v, %v", g.audio.config, err)
	}
	g.audio.devices = func() []audioDevice { return []audioDevice{{max98357ADevice, "MAX98357A"}} }
	var jobs []audioJob
	g.audio.play = func(_ context.Context, job audioJob) error {
		jobs = append(jobs, job)
		return nil
	}
	set := func(id string, volume float64) {
		t.Helper()
		if err := g.localCommand(id, "number.set_value", object{"value": volume}); err != nil {
			t.Fatal(err)
		}
	}
	wait := func() {
		t.Helper()
		g.audio.mu.Lock()
		done := g.audio.finished
		g.audio.mu.Unlock()
		if done != nil {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("playback did not finish")
			}
		}
	}
	set(audioVolumeEntity, 0)
	now := time.Now()
	g.audio.playTouch(now)
	wait()
	if len(jobs) != 1 || jobs[0].source != builtinTouchAudio || jobs[0].volume != 37 {
		t.Fatalf("main mute changed the built-in click: %+v", jobs)
	}
	set(audioTouchVolumeEntity, 65)
	g.audio.mu.Lock()
	next := g.audio.config
	next.TouchSource = "assets/tap.mp3"
	err := g.saveAudioLocked(next)
	g.audio.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	g.audio.playTouch(now.Add(time.Second))
	wait()
	if len(jobs) != 2 || jobs[1].source != "assets/tap.mp3" || jobs[1].volume != 65 {
		t.Fatalf("custom click used the wrong volume: %+v", jobs)
	}
	set(audioTouchVolumeEntity, 0)
	set(audioVolumeEntity, 42)
	g.audio.playTouch(now.Add(2 * time.Second))
	if err := g.audioCommand("audio.play", "assets/notice.wav"); err != nil {
		t.Fatal(err)
	}
	wait()
	if len(jobs) != 3 || jobs[2].source != "assets/notice.wav" || jobs[2].volume != 42 {
		t.Fatalf("touch mute changed ordinary playback: %+v", jobs)
	}
	var saved audioSettings
	if err := readJSON(filepath.Join(g.data, audioSettingsFile), &saved); err != nil || saved.Volume != 42 || saved.TouchVolume != 0 {
		t.Fatalf("volumes were not independently saved: %+v, %v", saved, err)
	}
}

func TestRollerSoundFollowsTouchSettings(t *testing.T) {
	raw, err := adminFiles.ReadFile("web/roller-tick.wav")
	if err != nil {
		t.Fatal(err)
	}
	pcm, rate, err := wavStereoPCM(raw, 50)
	if err != nil || rate != 48000 || len(pcm) != rate*4*12/1000 {
		t.Fatalf("embedded sound: %v, %d Hz, %d bytes", err, rate, len(pcm))
	}
	now := time.Now()
	jobs := make(chan audioJob, 10)
	a := audioRuntime{
		ctx:     context.Background(),
		config:  audioSettings{TouchEnabled: true, TouchVolume: 31, TouchSource: "assets/click.wav", SDEnabled: true},
		devices: func() []audioDevice { return []audioDevice{{max98357ADevice, "speaker"}} },
		play:    func(_ context.Context, j audioJob) error { jobs <- j; return nil },
	}
	defer a.close()
	click := func(ms int, ratchet bool) {
		a.playFeedback(now.Add(time.Duration(ms)*time.Millisecond), ratchet)
		a.mu.Lock()
		end := a.finished
		a.mu.Unlock()
		if end != nil {
			<-end
		}
	}
	click(0, true)
	click(5, true)
	a.config.TouchVolume = 73
	click(60, true)
	click(200, false)
	a.config.TouchVolume = 0
	click(400, true)
	a.config.TouchEnabled = false
	a.config.TouchVolume = 92
	click(600, true)
	a.config.TouchEnabled = true
	a.config.SDEnabled = false
	click(800, true)
	if len(jobs) != 3 {
		t.Fatalf("unexpected plays %d", len(jobs))
	}
	for _, v := range []audioJob{{builtinRollerAudio, max98357ADevice, 31}, {builtinRollerAudio, max98357ADevice, 73}, {"assets/click.wav", max98357ADevice, 73}} {
		if j := <-jobs; j != v {
			t.Errorf("got %+v want %+v", j, v)
		}
	}
}

// A press and the first detent arrive on independent input paths. Simulate
// an ALSA output that remains busy until the previous player releases it.
func TestFirstRatchetAfterPhysicalPress(t *testing.T) {
	for _, source := range []string{"", "assets/tap.mp3"} {
		t.Run("touch/"+source, func(t *testing.T) {
			g := testGateway(t)
			a := &g.audio
			defer a.close()
			a.devices = func() []audioDevice { return []audioDevice{{max98357ADevice, "speaker"}} }
			next := a.config
			next.TouchEnabled = true
			next.TouchSource = source
			next.TouchVolume = 42
			a.mu.Lock()
			err := g.saveAudioLocked(next)
			a.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			g.mu.Lock()
			g.local[powerEntity] = entity{State: "on"}
			g.mu.Unlock()
			started := make(chan audioJob, 4)
			stopped := make(chan struct{})
			a.play = func(ctx context.Context, j audioJob) error {
				started <- j
				if j.source != builtinRollerAudio {
					<-ctx.Done()
					close(stopped)
					return ctx.Err()
				}
				select {
				case <-stopped:
				default:
					t.Error("two players overlapped")
				}
				return nil
			}
			now := time.Now()
			g.recordDeviceInput(now, true, true)
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("missing press")
			}
			a.playFeedback(now.Add(12*time.Millisecond), true)
			select {
			case j := <-started:
				if j.source != builtinRollerAudio || j.volume != 42 {
					t.Fatal(j)
				}
			case <-time.After(250 * time.Millisecond):
				t.Fatal("first ratchet lost to active touch sound")
			}
			a.playFeedback(now.Add(17*time.Millisecond), true)
			a.close()
			if len(started) > 0 {
				t.Fatal("duplicate click")
			}
		})
	}
}

func TestRatchetRateIndependentOfCompletedPress(t *testing.T) {
	a := audioRuntime{ctx: context.Background(), config: audioSettings{TouchEnabled: true, TouchVolume: 42, SDEnabled: true},
		devices: func() []audioDevice { return []audioDevice{{max98357ADevice, "speaker"}} }}
	var played []string
	a.play = func(_ context.Context, j audioJob) error { played = append(played, j.source); return nil }
	defer a.close()
	now := time.Now()
	for _, ms := range []int{0, 10, 15, 27, 32} {
		a.playFeedback(now.Add(time.Duration(ms)*time.Millisecond), ms != 0)
		a.mu.Lock()
		ch := a.finished
		a.mu.Unlock()
		if ch != nil {
			<-ch
		}
	}
	if len(played) != 3 || played[0] != builtinTouchAudio || played[1] != builtinRollerAudio || played[2] != builtinRollerAudio {
		t.Fatal("touch sound consumed first ratchet interval", played)
	}
}

func TestRatchetRespectsAudioOwnership(t *testing.T) {
	// A custom touch WAV can also be explicitly played as a notification.
	// It must not be interrupted when the user scrolls.
	const source = "assets/notify.wav"
	for _, scenario := range []string{"notification", "queue", "stop", "mute", "expired", "volume"} {
		t.Run(scenario, func(t *testing.T) {
			g := testGateway(t)
			a := &g.audio
			a.config = audioSettings{TouchEnabled: true, TouchVolume: 40, TouchSource: source, Volume: 85, SDEnabled: true}
			a.devices = func() []audioDevice { return []audioDevice{{max98357ADevice, "speaker"}} }
			played := make(chan audioJob, 4)
			release := make(chan struct{})
			var first context.Context
			a.play = func(ctx context.Context, j audioJob) error {
				if first == nil {
					first = ctx
					played <- j
					<-release
					return ctx.Err()
				}
				played <- j
				return nil
			}
			once := sync.OnceFunc(func() { close(release) })
			defer a.close()
			defer once()
			notify := func() {
				if err := a.enqueue(source); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "notification" {
				notify()
			} else {
				a.playTouch(time.Now())
			}
			select {
			case <-played:
			case <-time.After(time.Second):
				t.Fatal("no first player")
			}
			if scenario == "queue" {
				notify()
			}
			now := time.Now()
			if scenario == "expired" {
				now = now.Add(-time.Second)
			}
			a.playFeedback(now, true)
			if scenario == "notification" || scenario == "queue" {
				if first.Err() != nil {
					t.Fatal("ratchet interrupted ordinary playback")
				}
			} else if first.Err() == nil {
				t.Fatal("touch was not cancelled")
			}
			switch scenario {
			case "stop":
				a.stop()
			case "mute", "volume":
				level := float64(0)
				if scenario == "volume" {
					level = 65
				}
				if err := g.localCommand(audioTouchVolumeEntity, "number.set_value", object{"value": level}); err != nil {
					t.Fatal(err)
				}
			}
			a.mu.Lock()
			done := a.finished
			a.mu.Unlock()
			once()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("player did not exit")
			}
			switch scenario {
			case "queue":
				if len(played) != 1 || (<-played).volume != 85 {
					t.Fatal("notification queue changed")
				}
			case "volume":
				if len(played) != 1 || (<-played).volume != 65 {
					t.Fatal("stale touch volume")
				}
			default:
				if len(played) > 0 {
					t.Fatal("late feedback")
				}
			}
		})
	}
}

func TestRatchetBurstPCM(t *testing.T) {
	pcm, err := tickPCM()
	if err != nil {
		t.Fatal(err)
	}
	// Model one detent every display frame, including the fractional ms.
	// Compare actual samples at each gain, not just the number of requests.
	for _, rate := range []int{15, 30, 40, 50, 60, 80} {
		now := time.Now()
		s := ratchetStream{ctx: context.Background(), pcm: pcm, volume: 50}
		triggers, starts := 1, 0
		offset := len(pcm)
		volume := 0
		for i := 0; i < 300; i++ {
			elapsed := time.Duration(i) * tickPeriod
			if triggers < rate && elapsed >= time.Duration(triggers)*time.Second/time.Duration(rate) {
				if !s.offer(now.Add(elapsed), 50+triggers%25) {
					t.Fatal("closed too early")
				}
				triggers++
			}
			if !s.period(now.Add(elapsed)) {
				break
			}
			if s.offset == tickBytes {
				if offset != len(pcm) {
					t.Fatal("sample truncated")
				}
				offset = 0
				volume = 50 + starts%25
				starts++
			}
			for j := 0; j < len(s.block); j += 2 {
				want := 0
				if offset < len(pcm) {
					want = int(int16(binary.LittleEndian.Uint16(pcm[offset:]))) * volume / 100
					offset += 2
				}
				if int(int16(binary.LittleEndian.Uint16(s.block[j:]))) != want {
					t.Fatal("PCM mismatch")
				}
			}
		}
		if starts != rate || triggers != rate || !s.drained || s.offer(now, 80) {
			t.Fatalf("%d Hz: %d/%d, EOF=%t", rate, starts, triggers, s.drained)
		}
	}
}

func TestRatchetStreamReusesOutput(t *testing.T) {
	a := audioRuntime{ctx: context.Background(), config: audioSettings{TouchEnabled: true, TouchVolume: 50, SDEnabled: true}}
	scans := 0
	a.devices = func() []audioDevice { scans++; return []audioDevice{{max98357ADevice, "speaker"}} }
	started := make(chan audioJob, 4)
	a.play = func(ctx context.Context, j audioJob) error {
		started <- j
		if j.source == builtinRollerAudio {
			<-ctx.Done()
		}
		return ctx.Err()
	}
	defer a.close()
	start := time.Now()
	a.playFeedback(start, true)
	if j := <-started; j.source != builtinRollerAudio {
		t.Fatal(j)
	}
	for i := 1; i < 60; i++ {
		a.playFeedback(start.Add(time.Duration(i)*time.Second/60), true)
	}
	a.mu.Lock()
	s := a.ratchet
	a.mu.Unlock()
	if scans != 1 || len(started) > 0 || s == nil || s.pending != start.Add(59*time.Second/60) {
		t.Fatalf("did not coalesce into one output, scans=%d", scans)
	}
	if err := a.enqueue("assets/notice.wav"); err != nil {
		t.Fatal(err)
	}
	select {
	case j := <-started:
		if j.source != "assets/notice.wav" {
			t.Fatal(j)
		}
	case <-time.After(time.Second):
		t.Fatal("notification blocked by stream")
	}
}
