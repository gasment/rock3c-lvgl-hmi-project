package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const (
	radarSettingsFile    = "radar-sensor.json"
	radarOccupancyEntity = "panel.occupancy"
	radarMovingEntity    = "panel.moving_target"
	radarStillEntity     = "panel.still_target"
	radarBluetoothEntity = "panel.radar_bluetooth"
)

type radarConfig struct {
	Source        string `json:"source"`
	Model         string `json:"model"`
	Bus           int    `json:"uart_bus"`
	Baud          int    `json:"baud_rate"`
	DataBits      int    `json:"data_bits"`
	Parity        string `json:"parity"`
	StopBits      int    `json:"stop_bits"`
	FlowControl   bool   `json:"flow_control"`
	TestMoving    bool   `json:"test_moving"`
	TestStill     bool   `json:"test_still"`
	TestBluetooth bool   `json:"test_bluetooth"`
	EntityID      string `json:"entity_id"`
}

type radarTargets struct {
	Occupancy bool `json:"occupancy"`
	Moving    bool `json:"moving_target"`
	Still     bool `json:"still_target"`
}

type radarReading struct {
	Status         string        `json:"status"`
	Targets        *radarTargets `json:"targets"`
	Bluetooth      *bool         `json:"bluetooth"`
	Error          string        `json:"error,omitempty"`
	BluetoothError string        `json:"bluetooth_error,omitempty"`
}

type radarBluetoothRequest struct {
	ctx      context.Context
	revision uint64
	action   string
	reply    chan error
}

type radarSensor struct {
	route    sensorRoute
	stats    sensorDiagnostics
	mu       sync.Mutex
	config   radarConfig
	revision uint64
	wake     chan struct{}
	commands chan radarBluetoothRequest
	cancel   context.CancelFunc
	pending  bool
}

func defaultRadarConfig() radarConfig {
	return radarConfig{Source: "disabled", Model: "ld2410b", Bus: 4, Baud: 256000, DataBits: 8, Parity: "NONE", StopBits: 1}
}

func (c *radarConfig) validate() error {
	switch c.Source {
	case "ha":
		if !validSource(c.EntityID, "binary_sensor") {
			return errors.New("HA 雷达实体须为 binary_sensor，例如 binary_sensor.presence")
		}
		return nil
	case "disabled", "test", "sensor":
	default:
		return errors.New("雷达数据来源无效")
	}
	if c.Model != "ld2410b" {
		return errors.New("请选择 LD2410B")
	}
	if c.Bus < 0 || c.Baud <= 0 || c.Baud > 4000000 {
		return errors.New("UART 总线号须为非负整数，波特率须在 1 到 4000000 之间")
	}
	if c.DataBits < 5 || c.DataBits > 8 || (c.StopBits != 1 && c.StopBits != 2) {
		return errors.New("数据位须在 5 到 8 之间，停止位须为 1 或 2")
	}
	c.Parity = strings.ToUpper(strings.TrimSpace(c.Parity))
	switch c.Parity {
	case "NONE", "EVEN", "ODD":
		return nil
	default:
		return errors.New("校验须为 NONE、EVEN 或 ODD")
	}
}

func (c radarConfig) initialReading() radarReading {
	switch c.Source {
	case "test":
		return radarReading{Status: "ready", Bluetooth: &c.TestBluetooth,
			Targets: &radarTargets{Occupancy: c.TestMoving || c.TestStill, Moving: c.TestMoving, Still: c.TestStill}}
	case "sensor", "ha":
		return radarReading{Status: "waiting"}
	default:
		return radarReading{Status: "disabled"}
	}
}

func (g *gateway) loadRadar() error {
	config := defaultRadarConfig()
	if err := optionalJSON(filepath.Join(g.data, radarSettingsFile), &config); err != nil {
		return err
	}
	if err := config.validate(); err != nil {
		return err
	}
	g.radarSensor.config = config
	g.radarSensor.wake = make(chan struct{}, 1)
	g.radarSensor.commands = make(chan radarBluetoothRequest, 1)
	g.routeSensor(&g.radarSensor.route, config.Source, config.EntityID)
	g.radar = config.initialReading()
	return nil
}

func (g *gateway) publishRadar(next radarReading) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !reflect.DeepEqual(next, g.radar) {
		prefs := g.backlightPrefs
		wakeChanged := prefs.WakeRadar && localRadarSource(prefs.RadarEntity) &&
			g.radar.active(prefs.RadarEntity) != next.active(prefs.RadarEntity)
		g.radar = next
		g.publishLocalLocked(nil, radarOccupancyEntity)
		if wakeChanged {
			signalUpdate(g.backlightInput)
		}
	}
}

// saveRadarLocked serializes changes from the settings form and the test switch.
func (g *gateway) saveRadarLocked(config radarConfig) error {
	s := &g.radarSensor
	if config == s.config {
		return nil
	}
	if err := writeJSON(filepath.Join(g.data, radarSettingsFile), config); err != nil {
		return fmt.Errorf("无法保存雷达传感器设置：%w", err)
	}
	s.config = config
	s.revision++
	s.stats = sensorDiagnostics{}
	g.routeSensor(&s.route, config.Source, config.EntityID)
	if s.cancel != nil {
		s.cancel()
	}
	g.publishRadar(config.initialReading())
	signalUpdate(s.wake)
	return nil
}

func (g *gateway) radarSettings(w http.ResponseWriter, r *http.Request) {
	var input radarConfig
	if r.Method == http.MethodPut {
		input = defaultRadarConfig()
		if !decode(w, r, &input) {
			return
		}
		if err := input.validate(); err != nil {
			failure(w, 400, err)
			return
		}
	}
	s := &g.radarSensor
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodPut {
		if err := g.saveRadarLocked(input); err != nil {
			failure(w, 500, err)
			return
		}
	}
	g.mu.Lock()
	reading := g.radar
	g.mu.Unlock()
	jsonResponse(w, 200, object{"config": s.config, "reading": reading})
}

func radarBluetoothTarget(action string, current *bool) (bool, error) {
	switch action {
	case "switch.turn_on":
		return true, nil
	case "switch.turn_off":
		return false, nil
	case "switch.toggle", "toggle":
		if current == nil {
			return false, errors.New("尚未读取到雷达蓝牙状态")
		}
		return !*current, nil
	default:
		return false, errors.New("雷达蓝牙仅支持开关操作")
	}
}

func (g *gateway) radarCommand(action string) error {
	s := &g.radarSensor
	s.mu.Lock()
	config, revision := s.config, s.revision
	switch config.Source {
	case "test":
		defer s.mu.Unlock()
		on, err := radarBluetoothTarget(action, &config.TestBluetooth)
		if err != nil {
			return err
		}
		config.TestBluetooth = on
		return g.saveRadarLocked(config)
	case "sensor":
		if s.cancel == nil || s.pending {
			s.mu.Unlock()
			return errors.New("雷达串口未就绪或已有蓝牙操作")
		}
		s.pending = true
		s.mu.Unlock()
	default:
		s.mu.Unlock()
		return errors.New("HA 雷达不支持 UART 蓝牙操作或雷达传感器已禁用")
	}

	defer func() {
		s.mu.Lock()
		s.pending = false
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	request := radarBluetoothRequest{ctx, revision, action, make(chan error, 1)}
	select {
	case s.commands <- request:
	default:
		return errors.New("已有雷达蓝牙操作等待执行")
	}
	select {
	case err := <-request.reply:
		return err
	case <-ctx.Done():
		return errors.New("雷达蓝牙操作超时")
	}
}

func (g *gateway) runRadar(ctx context.Context) {
	s := &g.radarSensor
	for ctx.Err() == nil {
		s.mu.Lock()
		select {
		case <-s.wake:
		default:
		}
		config, revision := s.config, s.revision
		if config.Source == "ha" {
			session, cancel := context.WithCancel(ctx)
			s.cancel = cancel
			s.mu.Unlock()
			for session.Err() == nil {
				next := g.haRadarReading(config.EntityID)
				s.mu.Lock()
				if s.revision == revision {
					s.stats.record(time.Now(), next.Error, false)
					g.publishRadar(next)
				}
				s.mu.Unlock()
				select {
				case <-s.wake:
				case <-session.Done():
				}
			}
			cancel()
			s.mu.Lock()
			s.cancel = nil
			s.mu.Unlock()
			continue
		}
		if config.Source != "sensor" {
			s.mu.Unlock()
			select {
			case <-s.wake:
			case <-ctx.Done():
			}
			continue
		}
		session, cancel := context.WithCancel(ctx)
		s.cancel = cancel
		s.mu.Unlock()

		stale := false
		publish := func(reading radarReading) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.revision == revision && session.Err() == nil {
				if reading.Status == "error" || (reading.Status == "stale" && !stale) {
					s.stats.record(time.Now(), reading.Error, false)
				}
				stale = reading.Status == "stale"
				g.publishRadar(reading)
			}
		}
		// Count actual target frames, including unchanged values. Bluetooth
		// command acknowledgements are not sensor measurements.
		frame := func() {
			s.mu.Lock()
			if s.revision == revision && session.Err() == nil {
				s.stats.record(time.Now(), "", false)
			}
			s.mu.Unlock()
		}
		err := runLD2410(session, config, revision, s.commands, publish, frame)
		if err != nil {
			publish(radarReading{Status: "error", Error: err.Error()})
		}
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-s.wake:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
	}
}

func runLD2410(ctx context.Context, config radarConfig, revision uint64, commands <-chan radarBluetoothRequest, publish func(radarReading), frame func()) error {
	fd, err := openRadarUART(config)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	return monitorLD2410(ctx, fd, revision, commands, publish, frame)
}

func monitorLD2410(ctx context.Context, fd int, revision uint64, commands <-chan radarBluetoothRequest, publish func(radarReading), frame func()) error {
	reading := radarReading{Status: "waiting"}
	link := ldLink{fd: fd, lastReport: time.Now(), report: func(targets radarTargets) {
		frame()
		if reading.Targets == nil || *reading.Targets != targets || reading.Status != "ready" {
			reading.Status, reading.Targets = "ready", &targets
			reading.Error = ""
			publish(reading)
		}
	}}
	probeBluetooth := func() error {
		on, err := link.readBluetooth(ctx)
		reading.Bluetooth, reading.BluetoothError = nil, ""
		if err != nil {
			reading.BluetoothError = err.Error()
		} else {
			reading.Bluetooth = &on
		}
		publish(reading)
		return err
	}
	_ = probeBluetooth()
	for ctx.Err() == nil {
		select {
		case request := <-commands:
			if request.revision != revision || request.ctx.Err() != nil {
				request.reply <- errors.New("雷达设置已变更或请求已过期")
				continue
			}
			on, err := radarBluetoothTarget(request.action, reading.Bluetooth)
			if err == nil && (reading.Bluetooth == nil || *reading.Bluetooth != on) {
				err = link.setBluetooth(ctx, on, func() {
					reading = radarReading{Status: "waiting"}
					publish(reading)
				})
				if err == nil {
					// Do not re-enter UART config mode right after the module restarts:
					// a BLE debug client may already be connecting, and the readback
					// query can leave the module in config mode. The set command ACK
					// is the source of truth here.
					reading.Bluetooth = &on
					reading.BluetoothError = ""
					publish(reading)
				}
				if err != nil {
					reading.BluetoothError = err.Error()
					publish(reading)
				}
			}
			request.reply <- err
			link.lastReport = time.Now()
		default:
			if err := link.receive(ctx, nil); err != nil {
				return err
			}
			if reading.Status != "stale" && time.Since(link.lastReport) > ldStaleAfter {
				// Silence is not necessarily a connection loss: LD2410B can pause
				// periodic UART frames while a BLE client is writing configuration.
				// Mark the data stale, but keep the UART open and do not probe/config.
				reading.Status = "stale"
				reading.Targets = nil
				reading.Error = "超过 15 秒未收到 LD2410B 状态帧"
				publish(reading)
			}
		}
	}
	return ctx.Err()
}

func localRadarSource(id string) bool {
	return id == radarOccupancyEntity || id == radarMovingEntity || id == radarStillEntity
}

func (r radarReading) active(id string) bool {
	if r.Targets == nil {
		return false
	}
	switch id {
	case radarOccupancyEntity:
		return r.Targets.Occupancy
	case radarMovingEntity:
		return r.Targets.Moving
	case radarStillEntity:
		return r.Targets.Still
	default:
		return false
	}
}

func (r radarReading) addEntities(entities map[string]entity) {
	for _, item := range []struct {
		id, class string
	}{
		{radarOccupancyEntity, "occupancy"},
		{radarMovingEntity, "motion"},
		{radarStillEntity, "occupancy"},
	} {
		state := any("unavailable")
		if r.Targets != nil {
			state = r.active(item.id)
		}
		entities[item.id] = entity{state, object{"device_class": item.class, "status": r.Status}}
	}
	state := "unavailable"
	if r.Bluetooth != nil {
		state = "off"
		if *r.Bluetooth {
			state = "on"
		}
	}
	entities[radarBluetoothEntity] = entity{state, object{"status": r.Status}}
}
