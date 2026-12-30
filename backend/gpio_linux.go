package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	gpioBankSize = 32
	maxGPIO      = 5*gpioBankSize - 1

	gpioGetChipInfo = 0x8044b401
	gpioRequestLine = 0xc250b407
	gpioSetConfig   = 0xc110b40d
	gpioGetValues   = 0xc010b40e
	gpioSetValues   = 0xc010b40f

	gpioInputFlag        = 1 << 2
	gpioOutputFlag       = 1 << 3
	gpioPullUpFlag       = 1 << 8
	gpioPullDownFlag     = 1 << 9
	gpioBiasDisabledFlag = 1 << 10
	gpioOutputValues     = 2
)

type gpioChipInfo struct {
	Name, Label [32]byte
	Lines       uint32
}

type gpioLineAttribute struct {
	ID      uint32
	Padding uint32
	Value   uint64
	Mask    uint64
}

type gpioLineConfigABI struct {
	Flags   uint64
	NumAttr uint32
	Padding [5]uint32
	Attrs   [10]gpioLineAttribute
}

type gpioLineRequest struct {
	Offsets     [64]uint32
	Consumer    [32]byte
	Config      gpioLineConfigABI
	NumLines    uint32
	EventBuffer uint32
	Padding     [5]uint32
	FD          int32
}

type gpioLineValues struct {
	Bits uint64
	Mask uint64
}

func gpioIoctl(fd int, request uintptr, arg unsafe.Pointer) error {
	_, _, err := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), request, uintptr(arg))
	if err != 0 {
		return err
	}
	return nil
}

func gpioBit(high bool) uint64 {
	if high {
		return 1
	}
	return 0
}

func gpioABIConfig(output, high bool, bias gpioBias) gpioLineConfigABI {
	if !output {
		// No bias flag leaves the current hardware setting unchanged.
		flags := uint64(gpioInputFlag)
		switch bias {
		case gpioBiasUp:
			flags |= gpioPullUpFlag
		case gpioBiasDown:
			flags |= gpioPullDownFlag
		case gpioBiasDisabled:
			flags |= gpioBiasDisabledFlag
		}
		return gpioLineConfigABI{Flags: flags}
	}
	return gpioLineConfigABI{
		Flags: gpioOutputFlag, NumAttr: 1,
		Attrs: [10]gpioLineAttribute{{ID: gpioOutputValues, Value: gpioBit(high), Mask: 1}},
	}
}

type gpioPort interface {
	read() (bool, error)
	write(bool) error
	configure(output, high bool, bias gpioBias) error
	close()
}

type kernelGPIO int

// ROCK 3C numbers GPIOs by SoC bank. Character-device numbering can vary.
func openGPIO(number int, output, high bool, bias gpioBias) (gpioPort, error) {
	bank := "gpio" + strconv.Itoa(number/gpioBankSize)
	offset := uint32(number % gpioBankSize)
	devices, err := filepath.Glob("/dev/gpiochip*")
	if err != nil {
		return nil, err
	}
	var accessErr error
	for _, device := range devices {
		fd, err := unix.Open(device, unix.O_RDONLY|unix.O_CLOEXEC, 0)
		if err != nil {
			accessErr = err
			continue
		}
		var info gpioChipInfo
		err = gpioIoctl(fd, gpioGetChipInfo, unsafe.Pointer(&info))
		if err != nil || strings.TrimRight(string(info.Label[:]), "\x00") != bank {
			unix.Close(fd)
			continue
		}
		if offset >= info.Lines {
			unix.Close(fd)
			return nil, fmt.Errorf("GPIO %d 不在 %s 的有效范围", number, bank)
		}
		request := gpioLineRequest{NumLines: 1, FD: -1, Config: gpioABIConfig(output, high, bias)}
		request.Offsets[0] = offset
		copy(request.Consumer[:], "rock3c-lvgl-hmi")
		err = gpioIoctl(fd, gpioRequestLine, unsafe.Pointer(&request))
		unix.Close(fd)
		if errors.Is(err, unix.EBUSY) {
			return nil, fmt.Errorf("GPIO %d 已被其他驱动或服务占用", number)
		}
		if err != nil {
			return nil, fmt.Errorf("申请 GPIO %d（%s）：%w", number, device, err)
		}
		return kernelGPIO(request.FD), nil
	}
	if accessErr != nil {
		return nil, fmt.Errorf("无法访问 GPIO 控制器 %s：%w", bank, accessErr)
	}
	return nil, fmt.Errorf("未找到 GPIO 控制器 %s", bank)
}

func (fd kernelGPIO) read() (bool, error) {
	values := gpioLineValues{Mask: 1}
	err := gpioIoctl(int(fd), gpioGetValues, unsafe.Pointer(&values))
	return values.Bits&1 != 0, err
}

func (fd kernelGPIO) write(high bool) error {
	values := gpioLineValues{Mask: 1, Bits: gpioBit(high)}
	return gpioIoctl(int(fd), gpioSetValues, unsafe.Pointer(&values))
}

func (fd kernelGPIO) configure(output, high bool, bias gpioBias) error {
	config := gpioABIConfig(output, high, bias)
	return gpioIoctl(int(fd), gpioSetConfig, unsafe.Pointer(&config))
}

func (fd kernelGPIO) close() { _ = unix.Close(int(fd)) }
