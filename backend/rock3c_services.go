package main

// Names shared with the fresh-install files in linux/gateway.
const (
	gatewayServiceAccount  = "rock3c-lvgl-hmi"
	displayConsoleMarker   = "/run/rock3c-lvgl-hmi-console"
	displayConsoleUnit     = "rock3c-lvgl-hmi-console.service"
	displayPerformanceUnit = "rock3c-lvgl-hmi-performance.service"
	systemRebootUnit       = "rock3c-lvgl-hmi-reboot.service"
	gpioFDStorePrefix      = "rock3c-lvgl-hmi-gpio-"
	uartActivityFile       = "/run/rock3c-lvgl-hmi-hardware/uart"
	inputActivityProperty  = "LVGL_HMI_INPUT"
)
