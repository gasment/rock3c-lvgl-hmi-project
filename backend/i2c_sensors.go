package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Linux i2c-dev associates the target address with an open file descriptor.
const i2cSlave = 0x0703

func sensorAddress(value string) (string, error) {
	raw := strings.TrimSpace(value)
	base := 10
	if strings.HasPrefix(strings.ToLower(raw), "0x") {
		raw, base = raw[2:], 16
	}
	address, err := strconv.ParseUint(raw, base, 8)
	if err != nil || address < 0x08 || address > 0x77 {
		return "", errors.New("I²C 地址须为 0x08–0x77，例如 0x23")
	}
	return fmt.Sprintf("0x%02X", address), nil
}

func openSensor(bus int, addr string) (*os.File, error) {
	address, err := strconv.ParseUint(strings.TrimPrefix(addr, "0x"), 16, 8)
	if err != nil {
		return nil, fmt.Errorf("I²C 地址 %s 无效：%w", addr, err)
	}
	file, err := os.OpenFile(fmt.Sprintf("/dev/i2c-%d", bus), os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	// Use I2C_SLAVE so the kernel rejects addresses claimed by its drivers.
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), i2cSlave, uintptr(address)); errno != 0 {
		file.Close()
		return nil, fmt.Errorf("i2c-%d 地址 %s：%w", bus, addr, errno)
	}
	return file, nil
}

func waitSensor(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Each I²C write and read is a single transaction.
func writeSensor(device io.Writer, data []byte) error {
	n, err := device.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}

func readSensor(device io.Reader, data []byte) error {
	n, err := device.Read(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

const (
	bh1750Low       = 0x23
	bh1750High      = 0x20
	bh1750High2     = 0x21
	bh1750DefaultMT = 69
	bh1750MinMT     = 31
	bh1750MaxMT     = 254
)

func bh1750Measure(ctx context.Context, device io.ReadWriter, mode, mt byte) (float64, error) {
	for _, command := range []byte{0x01, 0x40 | mt>>5, 0x60 | mt&0x1f, mode} {
		if err := writeSensor(device, []byte{command}); err != nil {
			return 0, fmt.Errorf("BH1750 写入命令 0x%02X：%w", command, err)
		}
	}
	maxTime := 180 * time.Millisecond
	if mode == bh1750Low {
		maxTime = 24 * time.Millisecond
	}
	if err := waitSensor(ctx, maxTime*time.Duration(mt)/bh1750DefaultMT+time.Millisecond); err != nil {
		return 0, err
	}
	var data [2]byte
	if err := readSensor(device, data[:]); err != nil {
		return 0, fmt.Errorf("BH1750 读取光照：%w", err)
	}
	counts := binary.BigEndian.Uint16(data[:])
	lux := float64(counts) / 1.2 * (bh1750DefaultMT / float64(mt))
	if mode == bh1750High2 {
		lux /= 2
	}
	return lux, nil
}

func readBH1750(ctx context.Context, device io.ReadWriter) (float64, error) {
	coarse, err := bh1750Measure(ctx, device, bh1750Low, bh1750MinMT)
	if err != nil {
		return 0, err
	}
	mode, mt := byte(bh1750High2), byte(bh1750MaxMT)
	if coarse > 7000 {
		mode = bh1750High
		mt = byte(max(bh1750MinMT, min(bh1750MaxMT, 50000*10*bh1750DefaultMT/(12*int(coarse)))))
	}
	return bh1750Measure(ctx, device, mode, mt)
}

func shtCRC(data []byte, crc byte) byte {
	for _, value := range data {
		crc ^= value
		for range 8 {
			if crc&0x80 != 0 {
				crc = crc<<1 ^ 0x31
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func readSHT30(ctx context.Context, device io.ReadWriter) (temperature, humidity float64, err error) {
	if err := writeSensor(device, []byte{0x24, 0x00}); err != nil {
		return 0, 0, fmt.Errorf("SHT30 写入测量命令：%w", err)
	}
	if err := waitSensor(ctx, 16*time.Millisecond); err != nil {
		return 0, 0, err
	}
	var data [6]byte
	if err := readSensor(device, data[:]); err != nil {
		return 0, 0, fmt.Errorf("SHT30 读取温湿度：%w", err)
	}
	if shtCRC(data[:2], 0xff) != data[2] || shtCRC(data[3:5], 0xff) != data[5] {
		return 0, 0, errors.New("SHT30 温湿度 CRC 校验失败")
	}
	temperature = 175*float64(binary.BigEndian.Uint16(data[:2]))/65535 - 45
	humidity = 100 * float64(binary.BigEndian.Uint16(data[3:5])) / 65535
	return temperature, humidity, nil
}

func sht2xMeasure(ctx context.Context, device io.ReadWriter, command byte, delay time.Duration, humidity bool) (uint16, error) {
	if err := writeSensor(device, []byte{command}); err != nil {
		return 0, err
	}
	if err := waitSensor(ctx, delay); err != nil {
		return 0, err
	}
	var data [3]byte
	if err := readSensor(device, data[:]); err != nil {
		return 0, err
	}
	if shtCRC(data[:2], 0) != data[2] {
		return 0, errors.New("CRC 校验失败")
	}
	if (data[1]&0x02 != 0) != humidity {
		return 0, errors.New("读取结果的测量类型不匹配")
	}
	return binary.BigEndian.Uint16(data[:2]) & 0xfffc, nil
}

func readSHT2x(ctx context.Context, device io.ReadWriter) (temperature, humidity float64, err error) {
	t, err := sht2xMeasure(ctx, device, 0xf3, 86*time.Millisecond, false)
	if err != nil {
		return 0, 0, fmt.Errorf("SHT2x 读取温度：%w", err)
	}
	rh, err := sht2xMeasure(ctx, device, 0xf5, 50*time.Millisecond, true)
	if err != nil {
		return 0, 0, fmt.Errorf("SHT2x 读取湿度：%w", err)
	}
	temperature = -46.85 + 175.72*float64(t)/65536
	humidity = min(100, max(0, -6+125*float64(rh)/65536))
	return temperature, humidity, nil
}
