package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestLD2410UARTAndBluetooth(t *testing.T) {
	master, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(master)
	if err := unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(master, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err := unix.Open(fmt.Sprintf("/dev/pts/%d", number), unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(slave)
	if err := configureRadarUART(slave, defaultRadarConfig()); err != nil {
		t.Fatal(err)
	}
	port, err := unix.IoctlGetTermios(slave, unix.TCGETS2)
	if err != nil || port.Ispeed != 256000 || port.Ospeed != 256000 || port.Cflag&unix.CSIZE != unix.CS8 {
		t.Fatalf("expected 256000 8N1, got %+v / %v", port, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	deferred := make(chan error, 1)
	readings := make(chan radarReading, 24)
	frames := make(chan struct{}, 24)
	commands := make(chan radarBluetoothRequest, 1)
	go func() {
		deferred <- monitorLD2410(ctx, slave, 1, commands, func(reading radarReading) { readings <- reading }, func() { frames <- struct{}{} })
	}()
	defer func() { cancel(); <-deferred }()

	module := ldLink{fd: master}
	write := func(data []byte) {
		t.Helper()
		n, err := unix.Write(master, data)
		if err != nil || n != len(data) {
			t.Fatalf("simulate serial input: %d / %v", n, err)
		}
	}
	expect := func(command byte, args []byte) {
		t.Helper()
		expected := ldCommand(command, args...)
		wire := make([]byte, len(expected))
		for offset := 0; offset < len(wire); {
			ready, err := module.wait(ctx, unix.POLLIN)
			if err != nil {
				t.Fatalf("wait for command %#02x: %v", command, err)
			}
			if ready {
				n, err := unix.Read(master, wire[offset:])
				if err != nil || n == 0 {
					t.Fatalf("read command %#02x: %v", command, err)
				}
				offset += n
			}
		}
		if !bytes.Equal(wire, expected) {
			t.Fatalf("wire command %#02x: got %x, want %x", command, wire, expected)
		}
	}
	answer := func(command byte, args, data []byte) {
		t.Helper()
		expect(command, args)
		ack := []byte{0xfd, 0xfc, 0xfb, 0xfa}
		ack = binary.LittleEndian.AppendUint16(ack, uint16(4+len(data)))
		ack = append(ack, command, 1, 0, 0)
		ack = append(ack, data...)
		write(append(ack, 4, 3, 2, 1))
	}
	config := []byte{1, 0}
	answer(ldConfigOn, config, nil)
	answer(ldReadMAC, config, []byte{8, 5, 4, 3, 2, 1})
	answer(ldConfigOff, nil, nil)

	report := []byte{0xf4, 0xf3, 0xf2, 0xf1, 13, 0, 2, 0xaa, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0x55, 0, 0xf8, 0xf7, 0xf6, 0xf5}
	write([]byte{0xaa, 0xff, 0xf4})
	write(report[:11])
	write(report[11:])
	waitFor := func(match func(radarReading) bool) {
		t.Helper()
		for {
			select {
			case reading := <-readings:
				if match(reading) {
					return
				}
			case <-ctx.Done():
				t.Fatal("expected radar state was not published")
			}
		}
	}
	waitFor(func(r radarReading) bool {
		return r.Targets != nil && *r.Targets == (radarTargets{true, true, true}) && r.Bluetooth != nil && !*r.Bluetooth
	})
	write(report) // identical frame must still count, without republishing
	for range 2 {
		select {
		case <-frames:
		case <-ctx.Done():
			t.Fatal("missing UART event")
		}
	}
	request := radarBluetoothRequest{ctx: ctx, revision: 1, action: "switch.turn_on", reply: make(chan error, 1)}
	commands <- request
	answer(ldConfigOn, config, nil)
	answer(ldSetBluetooth, []byte{1, 0}, nil)
	answer(ldRestart, nil, nil)
	// Simulate late startup. The switch itself is authoritative; no config
	// readback is issued after restart.
	time.Sleep(1250 * time.Millisecond)
	answer(ldConfigOff, nil, nil)
	write(report)
	select {
	case err := <-request.reply:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("Bluetooth switch did not complete")
	}
	waitFor(func(r radarReading) bool { return r.Bluetooth != nil && *r.Bluetooth })
	report[8] = 2
	write(report)
	waitFor(func(r radarReading) bool {
		return r.Targets != nil && *r.Targets == (radarTargets{true, false, true}) && r.Bluetooth != nil && *r.Bluetooth
	})
	request.action = "switch.turn_off"
	commands <- request
	answer(ldConfigOn, config, nil)
	answer(ldSetBluetooth, []byte{0, 0}, nil)
	answer(ldRestart, nil, nil)
	time.Sleep(1100 * time.Millisecond)
	answer(ldConfigOff, nil, nil)
	write(report)
	select {
	case err := <-request.reply:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("Bluetooth off did not complete")
	}
	waitFor(func(r radarReading) bool { return r.Bluetooth != nil && !*r.Bluetooth })
}

func TestLD2410IgnoresMalformedAndCalibrationReports(t *testing.T) {
	normal := []byte{2, 0xaa, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0x55, 0}
	if bits, ok := ldTargetBits(normal); !ok || bits != 1 {
		t.Fatalf("moving target decoded as %d, valid=%t", bits, ok)
	}
	normal[2] = 5
	if bits, ok := ldTargetBits(normal); !ok || bits != 5 {
		t.Fatal("valid calibration frame was discarded")
	}
	normal[2], normal[12] = 0, 1
	if _, ok := ldTargetBits(normal); ok {
		t.Fatal("bad check byte accepted")
	}
}
