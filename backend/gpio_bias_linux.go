package main

import (
	"context"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The board kernel's GPIO v2 API accepts bias flags even though the
// Rockchip GPIO driver does not forward them to pinctrl.
const (
	gpioBiasDevice   = "/dev/hmi_gpio_bias"
	gpioBiasUnit     = "rock3c-lvgl-hmi-gpio-bias.service"
	gpioBiasExchange = 0xc0084801 // HMI_EXCHANGE_PULL
)

type gpioBiasRequest struct {
	GPIO uint32
	Bias uint32
}

func exchangeGPIOBias(number int, bias gpioBias) (gpioBias, error) {
	modes := [...]gpioBias{gpioBiasDisabled, gpioBiasUp, gpioBiasDown}
	var request gpioBiasRequest
	request.GPIO = uint32(number)
	switch bias {
	case gpioBiasDisabled:
	case gpioBiasUp:
		request.Bias = 1
	case gpioBiasDown:
		request.Bias = 2
	default:
		return "", fmt.Errorf("未知偏置 %q", bias)
	}
	const flags = unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW
	fd, err := unix.Open(gpioBiasDevice, flags, 0)
	if err == unix.ENOENT && os.Getenv("HMI_SYSTEMD_MANAGEMENT") == "1" {
		if err = runSystemControl(context.Background(), "start", gpioBiasUnit); err != nil {
			return "", fmt.Errorf("无法加载板级偏置模块，请检查内核版本和服务日志：%w", err)
		}
		fd, err = unix.Open(gpioBiasDevice, flags, 0)
	}
	if err != nil {
		return "", fmt.Errorf("无法访问偏置模块：%w", err)
	}
	defer unix.Close(fd)
	if err = gpioIoctl(fd, gpioBiasExchange, unsafe.Pointer(&request)); err != nil {
		return "", fmt.Errorf("pinctrl 配置或回读失败：%w", err)
	}
	if request.Bias >= uint32(len(modes)) {
		return "", fmt.Errorf("无效的偏置回读值 %d", request.Bias)
	}
	return modes[request.Bias], nil
}
