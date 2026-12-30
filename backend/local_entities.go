package main

import (
	"net/http"
	"slices"
	"strings"
)

const (
	panelRuntimeEntity    = "panel.runtime"
	panelRestartEntity    = "panel.lvgl_restart"
	frontendVersionEntity = "panel.frontend_version"
	backendVersionEntity  = "panel.backend_version"
)

type localEntityDescription struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Purpose  string `json:"purpose"`
	Type     string `json:"type"`
	Category string `json:"category"`
}

var localEntityCatalog = []localEntityDescription{
	{assistantInput, "控制助手输入", "每次写入独立处理并自动清空。已授权的控制指令通过校验后直接执行，无需二次确认", "text", "system"},
	{assistantOutput, "控制助手反馈", "主状态为简短播报，完整答复见 message，设备和参数见 device_name、entity_id、data，回读见 state 或 targets", "text_sensor", "system"},
	{deviceNameEntity, "设备名称", "本机显示名称，属性含设备标识 device_id、主机名 hostname 和型号 model", "text_sensor", "system"},
	{panelCalendarEntity, "日历传感器", "本机公历日期，属性含农历、生肖、节气、节假日与组合文本 lunar_text", "text_sensor", "sensors"},
	{panelDateTimeEntity, "本机日期时间", "Unix 时间戳（秒），属性为本地 year、month、day、hour、minute、second、weekday（周一 1 至周日 7）", "sensor", "system"},
	{panelRuntimeEntity, "面板运行时长", "只读，LVGL 主场景进程运行秒数，进程退出后不可用", "sensor", "display"},
	{panelRestartEntity, "重启 LVGL 面板", "仅重启显示面板并加载已保存的布局，网关和系统继续运行", "button", "display"},
	{captureEntity, "开始性能采集", "启动一次限时采集，运行中重复按下不会延时", "button", "system"},
	{durationEntity, "性能采集时长", "单次采集 1–600 秒，修改对下一次采集生效", "number", "system"},
	{captureStatusEntity, "性能采集状态", "只读，idle、collecting、completed、stopped 或 error，附带采集统计", "text_sensor", "system"},
	{frontendVersionEntity, "前端版本", "显示 HMI 前端的发布版本", "text_sensor", "system"},
	{backendVersionEntity, "后端版本", "显示 HMI 网关的发布版本", "text_sensor", "system"},
	{systemRebootEntity, "系统重启", "重启整台设备", "button", "system"},
	{temporaryTTYEntity, "临时控制台", "切换实体屏幕到 tty1，整机重启后恢复 HMI", "button", "system"},
	{kernelVersionEntity, "Linux 内核版本", "显示 HMI 所在系统的内核版本", "text_sensor", "system"},
	{memoryUsedEntity, "内存用量", "Linux 已使用内存，扣除可用内存（MB）", "sensor", "system"},
	{diskUsedEntity, "磁盘用量", "HMI 数据目录所在文件系统的已用空间（GB）", "sensor", "system"},
	{ipv4Entity, "本地 IPv4 地址", "默认 IPv4 路由所用网卡的本机地址", "text_sensor", "connections"},
	{macEntity, "本机网卡 MAC", "默认 IPv4 路由所用网卡的 MAC 地址", "text_sensor", "connections"},
	{wifiScanEntity, "Wi-Fi 扫描", "读取扫描状态，扫描结果保留在本机实体属性中", "text_sensor", "connections"},
	{wifiSwitchEntity, "Wi-Fi 连接", "读取连接状态，开为连接或重连，关为断开", "switch", "connections"},
	{wifiConnectedEntity, "Wi-Fi 连接状态", "本机无线网卡已关联接入点时为 true", "binary_sensor", "connections"},
	{ethConnectedEntity, "以太网连接状态", "任一实体以太网接口检测到链路时为 true", "binary_sensor", "connections"},
	{wifiSSIDEntity, "Wi-Fi SSID", "当前连接的无线网络名称", "text_sensor", "connections"},
	{wifiBSSIDEntity, "Wi-Fi BSSID", "当前连接的无线接入点 MAC 地址", "text_sensor", "connections"},
	{wifiSignalEntity, "Wi-Fi 信号强度", "当前无线链路的接收信号强度（dBm）", "sensor", "connections"},
	{wifiSpeedEntity, "Wi-Fi 理论链路速率", "按网卡、接入点共同支持的模式和当前信道宽度估算的物理层速率上限（Mbit/s），不区分收发方向", "sensor", "connections"},
	{wifiRxRateEntity, "Wi-Fi 接收链路速率", "无线网卡最近的接收物理层速率（Mbit/s）", "sensor", "connections"},
	{wifiTxRateEntity, "Wi-Fi 发送链路速率", "无线网卡最近的发送物理层速率（Mbit/s）", "sensor", "connections"},
	{ethSpeedEntity, "以太网协商速率", "已连接的物理以太网接口协商速率（Mbit/s），优先使用默认路由接口", "sensor", "connections"},
	{haConnectedEntity, "HA API 连接状态", "HA WebSocket API 已认证且在线时为 true", "binary_sensor", "connections"},
	{nativeConnectedEntity, "ESPHome 客户端状态", "至少一个客户端完成 ESPHome 原生 API 握手时为 true", "binary_sensor", "connections"},
	{themeModeEntity, "主题", "选择 auto（自动）、light（浅色）或 dark（深色）", "select", "display"},
	{themeCurrentEntity, "当前生效主题", "只读，当前实际生效的 light（浅色）或 dark（深色）", "text_sensor", "display"},
	{themeSourceEntity, "自动主题依据", "在 time（时间段）和 sensor（光照传感器）之间选一个", "select", "display"},
	{darkStartEntity, "深色开始时间", "自动时间规则的深色开始时间，四位 HHMM 文本", "text", "display"},
	{darkEndEntity, "深色结束时间", "自动时间规则的深色结束时间，四位 HHMM 文本", "text", "display"},
	{temperatureEntity, "温度", "温湿度传感器或测试值经过滤波后的温度（°C）", "sensor", "sensors"},
	{humidityEntity, "湿度", "温湿度传感器或测试值经过滤波后的相对湿度（%）", "sensor", "sensors"},
	{radarOccupancyEntity, "雷达占用", "LD2410B 检测到运动或静止目标", "binary_sensor", "sensors"},
	{radarMovingEntity, "雷达运动目标", "LD2410B 检测到运动目标", "binary_sensor", "sensors"},
	{radarStillEntity, "雷达静止目标", "LD2410B 检测到静止目标", "binary_sensor", "sensors"},
	{radarBluetoothEntity, "雷达蓝牙", "开关 LD2410B 蓝牙，重启雷达模块后回读确认", "switch", "sensors"},
	{illuminanceEntity, "光照强度", "光照传感器或测试值经过滤波后的照度（lx）", "sensor", "sensors"},
	{darkThresholdEntity, "深色光照阈值", "自动光照规则的深色阈值，0–99999 lx", "number", "display"},
	{cpuUsageEntity, "CPU 占用", "整机 CPU 占用（%），附带 memory_used（MB）与 disk_used（GB）", "sensor", "system"},
	{cpuTemperatureEntity, "CPU 温度", "CPU 热区温度（°C），ROCK 3C 使用 SoC 热区", "sensor", "system"},
	{gpuTemperatureEntity, "GPU 温度", "GPU 热区温度（°C）", "sensor", "system"},
	{levelEntity, "屏幕亮度", "读取或设置背光亮度（0–100%，需要配置背光设备）", "number", "display"},
	{brightnessModeEntity, "亮度控制模式", "选择 manual（手动）或 auto（光照调光）", "select", "display"},
	{brightnessMaxLuxEntity, "光照采样上限", "自动亮度映射的光照上限，大于 0 且不超过 99999 lx", "number", "display"},
	{idleTimeoutEntity, "自动息屏超时", "触控空闲多少秒后渐变息屏，0 表示禁用", "number", "display"},
	{wakeTouchEntity, "输入设备亮屏", "允许通过触摸屏、外接键盘或鼠标唤醒屏幕", "switch", "display"},
	{wakeRadarEntity, "雷达亮屏", "允许通过已绑定的本机或 HA 雷达实体唤醒屏幕", "switch", "display"},
	{wakeTestEntity, "测试亮屏", "允许后台手动触发测试唤醒", "switch", "display"},
	{audioSDEnabledEntity, "MAX98357A SD 使能", "关闭时停止并拦截 MAX98357A 播放，播放停止后由驱动拉低 SD", "switch", "audio"},
	{audioTouchVolumeEntity, "触屏提示音音量", "设置内置或自定义触屏提示音的音量（0–100%）", "number", "audio"},
	{audioTouchEntity, "触屏提示音", "开启或关闭实体触摸屏的按下提示音", "switch", "audio"},
	{audioVolumeEntity, "音频音量", "设置后续播放的软件音量（0–100%）", "number", "audio"},
	{nativeLightEntity, "屏幕背光灯", "合并控制背光开关和亮度", "light", "display"},
	{powerEntity, "背光开关", "读取或切换背光开关状态（需要配置背光设备）", "switch", "display"},
}

func (g *gateway) entityCatalog() []localEntityDescription {
	catalog := append([]localEntityDescription{}, localEntityCatalog...)
	g.mu.Lock()
	defer g.mu.Unlock()
	var gpioIDs []string
	for id := range g.gpioEntities {
		gpioIDs = append(gpioIDs, id)
	}
	slices.Sort(gpioIDs)
	for _, id := range gpioIDs {
		catalog = append(catalog, gpioDescription(id, g.gpioEntities[id]))
	}
	return catalog
}

func gpioDescription(id string, v entity) localEntityDescription {
	kind, purpose := "binary_sensor", "读取 GPIO 输入状态（支持反转）"
	if strings.HasPrefix(id, "panel.output_gpio") {
		kind, purpose = "switch", "读取或设置 GPIO 输出状态（支持反转）"
		if v.Attributes["mode"] == "pulse" {
			purpose = "执行命名脉冲序列，状态来自反馈输入"
		}
	}
	name, _ := v.Attributes["friendly_name"].(string)
	return localEntityDescription{id, name, purpose, kind, "gpio"}
}

func (g *gateway) publishedLocalLocked(id string) (entity, bool) {
	if v, ok := g.gpioEntities[id]; ok {
		return v, true
	}
	if v, ok := g.system[id]; ok {
		return v, true
	}
	v, ok := g.local[id]
	return v, ok
}

type localEntitySnapshot struct {
	localEntityDescription
	entity
	entityTimes
	Available bool `json:"available"`
}

// Resolve only a catalog entry and its provider. Never fall through to HA,
// issue a hardware read or trigger a scan when inspecting a local entity.
func (g *gateway) localEntitySnapshot(id string) (localEntitySnapshot, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var detail localEntitySnapshot
	if gpio, ok := g.gpioEntities[id]; ok {
		detail.localEntityDescription = gpioDescription(id, gpio)
	} else {
		i := slices.IndexFunc(localEntityCatalog, func(d localEntityDescription) bool { return d.ID == id })
		if i < 0 {
			return detail, false
		}
		detail.localEntityDescription = localEntityCatalog[i]
	}

	generated := make(map[string]entity)
	g.addPanelEntitiesLocked(generated, id)
	value, ok := generated[id]
	if !ok {
		value, ok = g.publishedLocalLocked(id)
	}
	if ok {
		v := g.localBindingLocked(id, value)
		detail.entity = value
		detail.Available = v.Available
		detail.entityTimes = entityTimes{Changed: v.Changed, Updated: v.Updated}
	} else {
		detail.State = "unavailable"
	}
	if detail.Attributes == nil {
		detail.Attributes = object{}
	}
	return detail, true
}

func (g *gateway) localEntityDetail(w http.ResponseWriter, r *http.Request) {
	detail, ok := g.localEntitySnapshot(r.PathValue("id"))
	if !ok {
		failure(w, http.StatusNotFound, "本机实体不存在或已移除，请刷新实体清单")
		return
	}
	jsonResponse(w, http.StatusOK, detail)
}

func (g *gateway) localEntities(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var req struct {
			IDs []string `json:"ids"`
		}
		if !decode(w, r, &req) {
			return
		}
		if req.IDs == nil {
			failure(w, 400, "请提交完整的 ESPHome 实体清单")
			return
		}
		if err := g.native.saveEntityExposure(req.IDs); err != nil {
			failure(w, 409, err)
			return
		}
	}
	type row struct {
		localEntityDescription
		ESPHome bool `json:"esphome"`
	}
	g.native.mu.Lock()
	defer g.native.mu.Unlock()
	var rows []row
	for _, entry := range g.entityCatalog() {
		rows = append(rows, row{entry, g.native.exposed[entry.ID]})
	}
	jsonResponse(w, http.StatusOK, rows)
}
