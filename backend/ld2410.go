package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"

	"golang.org/x/sys/unix"
)

const (
	ldConfigOn     = 0xff
	ldConfigOff    = 0xfe
	ldRestart      = 0xa3
	ldSetBluetooth = 0xa4
	ldReadMAC      = 0xa5
	ldStaleAfter   = 15 * time.Second
)

var (
	ldDataHeader = []byte{0xf4, 0xf3, 0xf2, 0xf1}
	ldDataFooter = []byte{0xf8, 0xf7, 0xf6, 0xf5}
	ldACKHeader  = []byte{0xfd, 0xfc, 0xfb, 0xfa}
	ldACKFooter  = []byte{0x04, 0x03, 0x02, 0x01}
	ldNoMAC      = []byte{0x08, 0x05, 0x04, 0x03, 0x02, 0x01}
	errLDAck     = errors.New("LD2410B 命令响应超时")
)

type ldDecoder struct{ pending []byte }

// A frame can span reads, and a single read can interleave reports and ACKs.
func (d *ldDecoder) feed(input []byte, accept func(report bool, payload []byte)) {
	d.pending = append(d.pending, input...)
	buf := d.pending
	for len(buf) >= 6 {
		report := bytes.HasPrefix(buf, ldDataHeader)
		footer, minimum := ldACKFooter, 4
		if report {
			footer, minimum = ldDataFooter, 13
		} else if !bytes.HasPrefix(buf, ldACKHeader) {
			buf = buf[1:]
			continue
		}
		length := int(binary.LittleEndian.Uint16(buf[4:6]))
		if length < minimum || length > 128 {
			buf = buf[1:]
			continue
		}
		end := 6 + length
		if len(buf) < end+4 {
			break
		}
		if !bytes.Equal(buf[end:end+4], footer) {
			buf = buf[1:]
			continue
		}
		accept(report, buf[6:end])
		buf = buf[end+4:]
	}
	d.pending = append(d.pending[:0], buf...)
}

func ldTargetBits(payload []byte) (byte, bool) {
	if len(payload) < 13 || payload[1] != 0xaa ||
		payload[len(payload)-2] != 0x55 || payload[len(payload)-1] != 0 ||
		(payload[0] != 2 && (payload[0] != 1 || len(payload) < 35)) {
		return 0, false
	}
	return payload[2], true
}

func ldCommand(command byte, value ...byte) []byte {
	frame := append([]byte{}, ldACKHeader...)
	frame = binary.LittleEndian.AppendUint16(frame, uint16(2+len(value)))
	frame = append(frame, command, 0)
	frame = append(frame, value...)
	return append(frame, ldACKFooter...)
}

func openRadarUART(config radarConfig) (int, error) {
	path := fmt.Sprintf("/dev/ttyS%d", config.Bus)
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("打开 %s：%w", path, err)
	}
	if err := configureRadarUART(fd, config); err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("配置 %s：%w", path, err)
	}
	return fd, nil
}

func configureRadarUART(fd int, config radarConfig) error {
	// TCSETS2/BOTHER accepts the LD2410B default 256000, which has no B256000 constant.
	port := unix.Termios{
		Cflag:  unix.CLOCAL | unix.CREAD | unix.BOTHER,
		Ispeed: uint32(config.Baud), Ospeed: uint32(config.Baud),
	}
	port.Cflag |= [...]uint32{unix.CS5, unix.CS6, unix.CS7, unix.CS8}[config.DataBits-5]
	port.Cc[unix.VMIN] = 1
	if config.Parity != "NONE" {
		port.Cflag |= unix.PARENB
		port.Iflag = unix.INPCK
		if config.Parity == "ODD" {
			port.Cflag |= unix.PARODD
		}
	}
	if config.StopBits == 2 {
		port.Cflag |= unix.CSTOPB
	}
	if config.FlowControl {
		port.Cflag |= unix.CRTSCTS
	}
	return unix.IoctlSetTermios(fd, unix.TCSETS2, &port)
}

type ldLink struct {
	fd         int
	decoder    ldDecoder
	buffer     [1024]byte
	report     func(radarTargets)
	lastReport time.Time
}

func (l *ldLink) wait(ctx context.Context, events int16) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	poll := []unix.PollFd{{Fd: int32(l.fd), Events: events}}
	_, err := unix.Poll(poll, 100)
	if err == unix.EINTR {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if poll[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
		return false, errors.New("雷达串口已断开")
	}
	return poll[0].Revents&events != 0, ctx.Err()
}

func (l *ldLink) receive(ctx context.Context, ack func([]byte)) error {
	ready, err := l.wait(ctx, unix.POLLIN)
	if err != nil || !ready {
		return err
	}
	n, err := unix.Read(l.fd, l.buffer[:])
	if err == unix.EAGAIN || err == unix.EINTR {
		return nil
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return io.EOF
	}
	l.decoder.feed(l.buffer[:n], func(report bool, payload []byte) {
		if report {
			if bits, ok := ldTargetBits(payload); ok {
				l.lastReport = time.Now()
				// Calibration reports keep the link alive but leave the last target state intact.
				if bits <= 3 {
					l.report(radarTargets{Occupancy: bits != 0, Moving: bits&1 != 0, Still: bits&2 != 0})
				}
			}
		} else if ack != nil {
			ack(payload)
		}
	})
	return nil
}

func (l *ldLink) command(ctx context.Context, command byte, args ...byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 650*time.Millisecond)
	defer cancel()
	frame := ldCommand(command, args...)
	for len(frame) > 0 {
		ready, err := l.wait(ctx, unix.POLLOUT)
		if err != nil {
			return nil, err
		}
		if !ready {
			continue
		}
		n, err := unix.Write(l.fd, frame)
		if err == unix.EINTR || err == unix.EAGAIN {
			continue
		}
		if err != nil {
			return nil, err
		}
		frame = frame[n:]
	}
	var result []byte
	for result == nil {
		err := l.receive(ctx, func(payload []byte) {
			if result == nil && payload[0] == command && payload[1] == 1 {
				result = append([]byte{}, payload...)
			}
		})
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w (0x%02X)", errLDAck, command)
		}
		if err != nil {
			return nil, err
		}
	}
	if status := binary.LittleEndian.Uint16(result[2:4]); status != 0 {
		return nil, fmt.Errorf("LD2410B 命令 0x%02X 被拒绝（状态 %d）", command, status)
	}
	return result[4:], nil
}

func (l *ldLink) enterConfig(ctx context.Context) error {
	for attempt := 0; ; attempt++ {
		_, err := l.command(ctx, ldConfigOn, 1, 0)
		if !errors.Is(err, errLDAck) || attempt == 2 {
			return err
		}
		if err := radarWait(ctx, 350*time.Millisecond); err != nil {
			return err
		}
	}
}

func (l *ldLink) readBluetooth(ctx context.Context) (bool, error) {
	if err := l.enterConfig(ctx); err != nil {
		_, _ = l.command(ctx, ldConfigOff)
		return false, err
	}
	mac, queryErr := l.command(ctx, ldReadMAC, 1, 0)
	_, endErr := l.command(ctx, ldConfigOff)
	if err := errors.Join(queryErr, endErr); err != nil {
		return false, err
	}
	if len(mac) < 6 {
		return false, errors.New("LD2410B 蓝牙查询返回的 MAC 不完整")
	}
	return !bytes.Equal(mac[:6], ldNoMAC), nil
}

func (l *ldLink) setBluetooth(ctx context.Context, on bool, restarting func()) error {
	if err := l.enterConfig(ctx); err != nil {
		_, _ = l.command(ctx, ldConfigOff)
		return err
	}
	var value byte
	if on {
		value = 1
	}
	if _, err := l.command(ctx, ldSetBluetooth, value, 0); err != nil {
		_, _ = l.command(ctx, ldConfigOff)
		return err
	}
	// The module applies Bluetooth changes on its next restart.
	if err := radarWait(ctx, 200*time.Millisecond); err != nil {
		return err
	}
	restarting()
	if _, err := l.command(ctx, ldRestart); err != nil && !errors.Is(err, errLDAck) {
		_, _ = l.command(ctx, ldConfigOff)
		return err
	}
	if err := radarWait(ctx, time.Second); err != nil {
		return err
	}
	// The restart normally leaves config mode. Send an explicit exit anyway:
	// some LD2410B firmware stays in config mode when the restart ACK is lost.
	// Do not query MAC here: a BLE debug client may already be connecting.
	_, _ = l.command(ctx, ldConfigOff)
	// Allow the module to resume periodic reports before re-entering configuration.
	boot, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	last := l.lastReport
	for l.lastReport == last {
		if err := l.receive(boot, nil); err != nil {
			if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
				return nil // A configuration query may still work without a report.
			}
			return err
		}
	}
	return nil
}

func radarWait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
