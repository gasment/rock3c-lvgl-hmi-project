package main

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flynn/noise"
	"google.golang.org/protobuf/encoding/protowire"
)

// ESPHome's api.proto defines the framing, message IDs and the core entity subset.
const nativeName = "rock3c-lvgl-hmi"
const nativeFriendlyName = "ROCK 3C LVGL HMI"
const nativeServerInfo = "ROCK 3C LVGL HMI"
const (
	helloRequest       = 1
	helloResponse      = 2
	disconnectRequest  = 5
	disconnectResponse = 6
	pingRequest        = 7
	pingResponse       = 8
	infoRequest        = 9
	infoResponse       = 10
	listRequest        = 11
	listBinarySensor   = 12
	listLight          = 15
	listSensor         = 16
	listSwitch         = 17
	listTextSensor     = 18
	listDone           = 19
	subscribeStates    = 20
	stateBinarySensor  = 21
	stateLight         = 24
	stateSensor        = 25
	stateSwitch        = 26
	stateTextSensor    = 27
	lightCommand       = 32
	switchCommand      = 33
	listNumber         = 49
	stateNumber        = 50
	numberCommand      = 51
	listSelect         = 52
	stateSelect        = 53
	selectCommand      = 54
	listButton         = 61
	buttonCommand      = 62
	listText           = 97
	stateText          = 98
	textCommand        = 99
)

type nativeAPI struct {
	mu                    sync.Mutex
	bind, mac, key, phase string
	names                 nativeDeviceNames
	port                  int
	gateway               *gateway
	listener              net.Listener
	clients               map[net.Conn]bool
	exposed               map[string]bool
	items                 []panelEntity
}

func newNativeAPI(bind string, port int, mac string, g *gateway) *nativeAPI {
	return &nativeAPI{bind: bind, port: port, mac: mac, gateway: g, phase: "disabled", clients: map[net.Conn]bool{}}
}

func (n *nativeAPI) status() string { n.mu.Lock(); defer n.mu.Unlock(); return n.phase }

// Snapshot both names at accept time. A connection must see the same node
// name in Noise, HelloResponse and DeviceInfoResponse, even during a rename.
type nativeDeviceNames struct {
	node, friendly string
}

func (n *nativeAPI) updateDeviceName(config settings) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.updateDeviceNameLocked(config)
}

func (n *nativeAPI) updateDeviceNameLocked(config settings) {
	names := nativeDeviceNames{node: config.nativeNodeName(), friendly: config.nativeDisplayName()}
	if n.names == names {
		return
	}
	n.names = names
	// ESPHome clients normally request DeviceInfo only once after connecting.
	if len(n.clients) > 0 {
		n.disconnectLocked()
	}
}

func nativeManufacturer(hostname string) string {
	// DeviceInfoResponse.manufacturer allows up to 20 bytes. Keep the
	// operating system's actual hostname independent of the user label.
	return strings.ToValidUTF8(hostname[:min(len(hostname), 20)], "")
}

func (n *nativeAPI) configure(config settings) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !config.NativeEnabled {
		n.closeLocked()
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(config.NativeKey)
	if err != nil || len(key) != 32 {
		return errors.New("ESPHome Noise 密钥格式无效")
	}
	if n.listener == nil {
		listener, err := net.Listen("tcp", net.JoinHostPort(n.bind, strconv.Itoa(n.port)))
		if err != nil {
			n.phase = "bind_failed"
			return fmt.Errorf("无法监听 ESPHome 端口：%w", err)
		}
		n.listener = listener
		go n.accept(listener)
	} else if config.NativeKey != n.key {
		n.disconnectLocked()
	}
	n.updateDeviceNameLocked(config)
	n.key, n.phase = config.NativeKey, "listening"
	return nil
}

func (n *nativeAPI) disconnectLocked() {
	for peer := range n.clients {
		peer.Close()
	}
	clear(n.clients)
	n.updateConnectedLocked()
}

func (n *nativeAPI) updateConnectedLocked() {
	connected := false
	for _, authenticated := range n.clients {
		if authenticated {
			connected = true
			break
		}
	}
	n.gateway.setNativeConnected(connected)
}

func (n *nativeAPI) disconnect() { n.mu.Lock(); defer n.mu.Unlock(); n.disconnectLocked() }
func (n *nativeAPI) close()      { n.mu.Lock(); defer n.mu.Unlock(); n.closeLocked() }
func (n *nativeAPI) closeLocked() {
	if n.listener != nil {
		n.listener.Close()
		n.listener = nil
	}
	n.disconnectLocked()
	n.key, n.phase = "", "disabled"
}

func (n *nativeAPI) accept(listener net.Listener) {
	for {
		peer, err := listener.Accept()
		if err != nil {
			return
		}
		n.mu.Lock()
		if n.listener != listener || len(n.clients) >= 8 {
			n.mu.Unlock()
			peer.Close()
			continue
		}
		key, _ := base64.StdEncoding.DecodeString(n.key)
		names := n.names
		n.clients[peer] = false
		n.mu.Unlock()
		go n.serve(peer, key, names)
	}
}

type packet struct {
	kind    uint16
	payload []byte
}
type nativePeer struct {
	conn   net.Conn
	rx, tx *noise.CipherState
}

func (p *nativePeer) frame(max int) ([]byte, error) {
	var header [3]byte
	if _, err := io.ReadFull(p.conn, header[:1]); err != nil {
		return nil, err
	}
	if header[0] != 1 {
		if p.rx == nil {
			_ = p.writeFrame([]byte("\x01Encryption required"))
		}
		return nil, errors.New("invalid ESPHome frame")
	}
	if _, err := io.ReadFull(p.conn, header[1:]); err != nil {
		return nil, err
	}
	size := int(binary.BigEndian.Uint16(header[1:]))
	if size > max {
		return nil, errors.New("ESPHome frame too large")
	}
	payload := make([]byte, size)
	_, err := io.ReadFull(p.conn, payload)
	return payload, err
}

func (p *nativePeer) writeFrame(data []byte) error {
	header := []byte{1, byte(len(data) >> 8), byte(len(data))}
	p.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := p.conn.Write(append(header, data...))
	return err
}

func (p *nativePeer) handshake(key []byte, node, mac string) error {
	hello, err := p.frame(256)
	if err != nil {
		return err
	}
	if err := p.writeFrame([]byte("\x01" + node + "\x00" + mac + "\x00")); err != nil {
		return err
	}
	prologue := append([]byte("NoiseAPIInit"), byte(len(hello)>>8), byte(len(hello)))
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:     noise.HandshakeNN, PresharedKey: key, PresharedKeyPlacement: 0, Prologue: append(prologue, hello...),
	})
	if err != nil {
		return err
	}
	request, err := p.frame(256)
	if err != nil {
		return err
	}
	if len(request) == 0 || request[0] != 0 {
		return errors.New("invalid Noise handshake")
	}
	if _, _, _, err := hs.ReadMessage(nil, request[1:]); err != nil {
		_ = p.writeFrame([]byte("\x01Handshake MAC failure"))
		return err
	}
	reply, rx, tx, err := hs.WriteMessage([]byte{0}, nil)
	if err != nil {
		return err
	}
	p.rx, p.tx = rx, tx
	return p.writeFrame(reply)
}

func (p *nativePeer) read() (packet, error) {
	frame, err := p.frame(65535)
	if err != nil {
		return packet{}, err
	}
	message, err := p.rx.Decrypt(nil, nil, frame)
	if err != nil || len(message) < 4 || int(binary.BigEndian.Uint16(message[2:])) != len(message)-4 {
		return packet{}, errors.New("invalid ESPHome packet")
	}
	return packet{binary.BigEndian.Uint16(message), message[4:]}, nil
}

func (p *nativePeer) send(kind uint16, payload proto) error {
	plain := make([]byte, 4, len(payload)+4)
	binary.BigEndian.PutUint16(plain, kind)
	binary.BigEndian.PutUint16(plain[2:], uint16(len(payload)))
	frame, err := p.tx.Encrypt(nil, nil, append(plain, payload...))
	if err != nil {
		return err
	}
	return p.writeFrame(frame)
}

type proto []byte

func (p proto) str(key protowire.Number, val string) proto {
	return protowire.AppendString(protowire.AppendTag(p, key, protowire.BytesType), val)
}
func (p proto) num(key protowire.Number, val uint64) proto {
	return protowire.AppendVarint(protowire.AppendTag(p, key, protowire.VarintType), val)
}
func (p proto) fixed(key protowire.Number, val uint32) proto {
	return protowire.AppendFixed32(protowire.AppendTag(p, key, protowire.Fixed32Type), val)
}
func (p proto) float(key protowire.Number, val float32) proto {
	return p.fixed(key, math.Float32bits(val))
}
func (p proto) boolean(key protowire.Number, val bool) proto {
	if val {
		return p.num(key, 1)
	}
	return p
}

type panelEntity struct {
	binding, id, name string
	key               uint32
	list, state       uint16
}

const (
	themeModeKey     uint32 = 4
	themeSourceKey   uint32 = 5
	darkStartKey     uint32 = 6
	darkEndKey       uint32 = 7
	darkThresholdKey uint32 = 8
)

const backlightLightKey uint32 = 9
const brightnessColorMode = 3

var legacyPanelEntities = []panelEntity{
	{cpuUsageEntity, "cpu_usage", "CPU 占用", 13, listSensor, stateSensor},
	{illuminanceEntity, "illuminance", "光照强度", 14, listSensor, stateSensor},
	{temperatureEntity, "temperature", "温度", 15, listSensor, stateSensor},
	{humidityEntity, "humidity", "湿度", 16, listSensor, stateSensor},
	{cpuTemperatureEntity, "cpu_temperature", "CPU 温度", 17, listSensor, stateSensor},
	{gpuTemperatureEntity, "gpu_temperature", "GPU 温度", 18, listSensor, stateSensor},
	{radarOccupancyEntity, "occupancy", "雷达占用", 19, listBinarySensor, stateBinarySensor},
	{radarMovingEntity, "moving_target", "雷达运动目标", 20, listBinarySensor, stateBinarySensor},
	{radarStillEntity, "still_target", "雷达静止目标", 21, listBinarySensor, stateBinarySensor},
	{radarBluetoothEntity, "radar_bluetooth", "雷达蓝牙", 22, listSwitch, stateSwitch},
	{nativeLightEntity, "backlight_light", "屏幕背光", backlightLightKey, listLight, stateLight},
	{brightnessModeEntity, "brightness_mode", "亮度控制模式", 10, listSelect, stateSelect},
	{idleTimeoutEntity, "screen_idle_timeout", "自动息屏超时", 11, listNumber, stateNumber},
	{wakeRadarEntity, "wake_on_radar", "雷达亮屏", 12, listSwitch, stateSwitch},
	{themeModeEntity, "theme", "主题", themeModeKey, listSelect, stateSelect},
	{themeSourceEntity, "auto_theme_source", "自动主题依据", themeSourceKey, listSelect, stateSelect},
	{darkStartEntity, "dark_start", "深色开始时间", darkStartKey, listText, stateText},
	{darkEndEntity, "dark_end", "深色结束时间", darkEndKey, listText, stateText},
	{darkThresholdEntity, "dark_threshold", "深色光照阈值", darkThresholdKey, listNumber, stateNumber},
}

func (n *nativeAPI) serve(conn net.Conn, key []byte, names nativeDeviceNames) {
	defer func() {
		conn.Close()
		n.mu.Lock()
		delete(n.clients, conn)
		n.updateConnectedLocked()
		n.mu.Unlock()
	}()
	peer := nativePeer{conn: conn}
	conn.SetReadDeadline(time.Now().Add(6 * time.Second))
	if err := peer.handshake(key, names.node, n.mac); err != nil {
		return
	}
	first, err := peer.read()
	if err != nil || first.kind != helloRequest {
		return
	}
	if peer.send(helloResponse, proto(nil).num(1, 1).num(2, 10).str(3, nativeServerInfo).str(4, names.node)) != nil {
		return
	}
	n.mu.Lock()
	if _, tracked := n.clients[conn]; !tracked {
		n.mu.Unlock()
		return
	}
	n.clients[conn] = true
	items := n.items
	n.updateConnectedLocked()
	n.mu.Unlock()
	conn.SetReadDeadline(time.Time{})
	stopped := make(chan struct{})
	defer close(stopped)
	incoming := make(chan packet, 1)
	go func() {
		defer close(incoming)
		for {
			conn.SetReadDeadline(time.Now().Add(2 * time.Minute))
			msg, err := peer.read()
			if err != nil {
				return
			}
			select {
			case incoming <- msg:
			case <-stopped:
				return
			}
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	subscribed := false
	assistantOwner := "native:" + token()
	var feedback chan entity
	var feedbackKey uint32
	for _, item := range items {
		if item.binding != assistantOutput {
			continue
		}
		feedbackKey = item.key
		break
	}
	last := map[string]string{}
	for {
		select {
		case msg, ok := <-incoming:
			if !ok {
				return
			}
			switch msg.kind {
			case disconnectRequest:
				_ = peer.send(disconnectResponse, nil)
				return
			case pingRequest:
				err = peer.send(pingResponse, nil)
			case infoRequest:
				err = peer.send(infoResponse, proto(nil).str(2, names.node).str(3, n.mac).str(6, "Linux HMI").
					str(12, nativeManufacturer(systemHostname())).str(13, names.friendly).num(19, 1))
			case listRequest:
				err = n.list(&peer, items)
			case subscribeStates:
				subscribed = true
				if feedback == nil && feedbackKey != 0 {
					feedback = make(chan entity, 32)
					a := &n.gateway.assistant
					a.mu.Lock()
					if a.listeners == nil {
						a.listeners = make(map[chan entity]struct{})
					}
					a.listeners[feedback] = struct{}{}
					a.mu.Unlock()
					defer func() { a.mu.Lock(); delete(a.listeners, feedback); a.mu.Unlock() }()
				}
				clear(last)
			case numberCommand, switchCommand, selectCommand, textCommand, lightCommand, buttonCommand:
				n.mu.Lock()
				connected := n.clients[conn]
				n.mu.Unlock()
				if !connected {
					return
				}
				if binding := n.applyFrom(msg, items, assistantOwner); binding != "" {
					delete(last, binding)
				}
			}
		case result := <-feedback:
			key := fmt.Sprint(result.Attributes["request_id"], ":", result.State)
			if last[assistantOutput] != key {
				if peer.send(stateTextSensor, proto(nil).fixed(1, feedbackKey).str(2, fmt.Sprint(result.State))) != nil {
					return
				}
				last[assistantOutput] = key
			}
			continue
		case <-tick.C:
		}
		if err != nil {
			return
		}
		if subscribed && len(items) != 0 && n.states(&peer, items, last) != nil {
			return
		}
	}
}

func (n *nativeAPI) list(p *nativePeer, items []panelEntity) error {
	if len(items) == 0 {
		return p.send(listDone, nil)
	}
	current := n.gateway.nativeStates()
	for _, item := range items {
		value := current[item.binding]
		response := proto(nil).str(1, item.id).fixed(2, item.key).str(3, item.name)
		switch item.list {
		case listButton:
			response = response.num(7, 1)
			if item.binding == systemRebootEntity || item.binding == panelRestartEntity {
				response = response.str(8, "restart")
			}
		case listLight:
			response = response.boolean(5, true).num(12, brightnessColorMode)
		case listSwitch:
			if item.binding == radarBluetoothEntity {
				response = response.str(5, "mdi:bluetooth").num(8, 1).str(9, "switch")
			}
		case listBinarySensor:
			class, _ := value.Attributes["device_class"].(string)
			response = response.str(5, class)
		case listSensor:
			unit, _ := value.Attributes["unit_of_measurement"].(string)
			switch item.binding {
			case cpuUsageEntity:
				unit = "%"
			case memoryUsedEntity:
				unit = "MB"
			case diskUsedEntity:
				unit = "GB"
			case wifiSignalEntity:
				unit = "dBm"
			case wifiSpeedEntity, wifiRxRateEntity, wifiTxRateEntity, ethSpeedEntity:
				unit = "Mbit/s"
			}
			class, _ := value.Attributes["device_class"].(string)
			response = response.str(6, unit).num(7, 1).str(9, class).num(10, 1)
		case listNumber:
			minimum, maximum, step, unit := float32(0), float32(100), float32(1), "%"
			switch item.binding {
			case darkThresholdEntity:
				maximum, step, unit = maxLightThreshold, 0.1, "lx"
			case idleTimeoutEntity:
				maximum, unit = maxIdleSeconds, "s"
			case durationEntity:
				minimum, maximum, unit = 1, maxCaptureSeconds, "s"
			case brightnessMaxLuxEntity:
				minimum, maximum, step, unit = 0.1, maxLightThreshold, 0.1, "lx"
			}
			response = response.float(6, minimum).float(7, maximum).float(8, step).str(11, unit)
		case listSelect:
			options, _ := value.Attributes["options"].([]string)
			for _, option := range options {
				response = response.str(6, option)
			}
		case listText:
			if item.binding == assistantInput {
				response = response.num(8, 0).num(9, assistantMaxText).num(11, 0)
			} else {
				response = response.num(8, 4).num(9, 4).str(10, "^(?:[01][0-9]|2[0-3])[0-5][0-9]$").num(11, 0)
			}
		}
		if err := p.send(item.list, response); err != nil {
			return err
		}
	}
	return p.send(listDone, nil)
}

func (n *nativeAPI) states(p *nativePeer, items []panelEntity, last map[string]string) error {
	current := n.gateway.nativeStates()
	for _, item := range items {
		if item.state == 0 {
			continue
		}
		value, ok := current[item.binding]
		if item.binding == assistantInput {
			// HA must see an empty editor immediately, including while indexing.
			value.State = ""
		}
		if item.binding == assistantOutput {
			// After the initial snapshot, deliver each completion in order,
			// including multiple identical responses within the same tick.
			if _, seen := last[assistantOutput]; seen {
				continue
			}
		}
		state := fmt.Sprint(value.State)
		brightness, _ := value.Attributes["brightness"].(float64)
		if item.state == stateLight {
			state = fmt.Sprintf("%t:%g", value.State == "on", brightness)
		}
		key := state
		if item.binding == assistantOutput {
			key = fmt.Sprint(value.Attributes["request_id"], ":", state)
		}
		if previous, seen := last[item.binding]; seen && previous == key {
			continue
		}
		last[item.binding] = key
		payload := proto(nil).fixed(1, item.key)
		switch item.state {
		case stateLight:
			payload = payload.boolean(2, value.State == "on").float(3, float32(brightness/100)).num(11, brightnessColorMode)
		case stateBinarySensor:
			active, available := value.State.(bool)
			payload = payload.boolean(2, active).boolean(3, !ok || !available)
		case stateSwitch:
			payload = payload.boolean(2, state == "on" || value.State == true).boolean(4, !ok || state == "unavailable" || state == "unknown")
		case stateSelect, stateText, stateTextSensor:
			payload = payload.str(2, state).boolean(3, !ok || state == "unavailable")
		default:
			level, err := strconv.ParseFloat(state, 32)
			payload = payload.float(2, float32(level)).boolean(3, !ok || err != nil || !finite(level))
		}
		if err := p.send(item.state, payload); err != nil {
			return err
		}
	}
	return nil
}

func commandFields(payload []byte, kind uint16) (uint32, any, bool) {
	var key uint32
	var value any = float64(0)
	if kind == textCommand {
		value = ""
	}
	for len(payload) > 0 {
		number, wire, length := protowire.ConsumeTag(payload)
		if length < 0 {
			return 0, 0, false
		}
		payload = payload[length:]
		switch {
		case wire == protowire.Fixed32Type && number == 1:
			key, length = protowire.ConsumeFixed32(payload)
		case wire == protowire.Fixed32Type && number == 2 && kind == numberCommand:
			bits, size := protowire.ConsumeFixed32(payload)
			value, length = float64(math.Float32frombits(bits)), size
		case wire == protowire.VarintType && number == 2 && kind == switchCommand:
			state, size := protowire.ConsumeVarint(payload)
			value, length = float64(state), size
		case wire == protowire.BytesType && number == 2 && (kind == selectCommand || kind == textCommand):
			text, size := protowire.ConsumeString(payload)
			value, length = text, size
		default:
			length = protowire.ConsumeFieldValue(number, wire, payload)
		}
		if length < 0 {
			return 0, 0, false
		}
		payload = payload[length:]
	}
	return key, value, true
}

func (n *nativeAPI) apply(msg packet, items []panelEntity) string {
	return n.applyFrom(msg, items, "native")
}

func (n *nativeAPI) applyFrom(msg packet, items []panelEntity, owner string) string {
	if msg.kind == lightCommand {
		for _, item := range items {
			if item.binding == nativeLightEntity {
				return n.applyLight(msg.payload)
			}
		}
		return ""
	}
	key, value, ok := commandFields(msg.payload, msg.kind)
	if !ok {
		return ""
	}
	for _, item := range items {
		if item.key != key {
			continue
		}
		var action string
		data := object{"value": value}
		switch {
		case msg.kind == selectCommand && item.state == stateSelect:
			action, data = "select.select_option", object{"option": value}
		case msg.kind == textCommand && item.state == stateText:
			action = "text.set_value"
		case msg.kind == switchCommand && item.state == stateSwitch:
			action = "switch.turn_off"
			if value != float64(0) {
				action = "switch.turn_on"
			}
		case msg.kind == buttonCommand && item.list == listButton:
			action, data = "button.press", nil
		case msg.kind == numberCommand && item.state == stateNumber:
			action = "number.set_value"
		default:
			return ""
		}
		if item.binding == assistantInput {
			text, _ := value.(string)
			_ = n.gateway.assistantSubmit(owner, text)
		} else if strings.HasPrefix(item.binding, "panel.output_gpio") {
			_ = n.gateway.scheduleCommand(n.gateway.automation.ctx, item.binding, action, data, nil)
		} else {
			_ = n.gateway.localCommand(item.binding, action, data)
		}
		return item.binding
	}
	return ""
}

func (n *nativeAPI) applyLight(payload []byte) string {
	var key uint32
	var hasState, on, hasBrightness bool
	var level float64
	for len(payload) > 0 {
		number, wire, length := protowire.ConsumeTag(payload)
		if length < 0 {
			return ""
		}
		payload = payload[length:]
		switch {
		case number == 1 && wire == protowire.Fixed32Type:
			key, length = protowire.ConsumeFixed32(payload)
		case number >= 2 && number <= 4 && wire == protowire.VarintType:
			var bit uint64
			bit, length = protowire.ConsumeVarint(payload)
			switch number {
			case 2:
				hasState = bit != 0
			case 3:
				on = bit != 0
			case 4:
				hasBrightness = bit != 0
			}
		case number == 5 && wire == protowire.Fixed32Type:
			var bits uint32
			bits, length = protowire.ConsumeFixed32(payload)
			level = float64(math.Float32frombits(bits))
		default:
			length = protowire.ConsumeFieldValue(number, wire, payload)
		}
		if length < 0 {
			return ""
		}
		payload = payload[length:]
	}
	if key != backlightLightKey {
		return ""
	}
	switch {
	case hasState && !on:
		_ = n.gateway.localCommand(powerEntity, "turn_off", nil)
	case hasBrightness && finite(level) && level >= 0 && level <= 1:
		_ = n.gateway.backlightLightLevel(math.Round(level * 100))
	case hasState && !hasBrightness:
		_ = n.gateway.localCommand(powerEntity, "turn_on", nil)
	default:
		return ""
	}
	return nativeLightEntity
}
