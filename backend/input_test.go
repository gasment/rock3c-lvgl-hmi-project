package main

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestTouchContactsReportOnlyTouches(t *testing.T) {
	var contacts touchContacts
	for _, step := range []struct {
		name         string
		kind, code   uint16
		value        int32
		active, wake bool
	}{
		{name: "ignore hover", kind: eventAbsolute, code: 0, value: 42},
		{name: "idle frame", kind: eventSync},
		{name: "touch down", kind: eventKey, code: buttonTouch, value: 1},
		{name: "first contact wakes", kind: eventSync, active: true, wake: true},
		{name: "held finger motion", kind: eventSync, active: true},
		{name: "touch up", kind: eventKey, code: buttonTouch},
		{name: "release extends idle deadline", kind: eventSync, active: true},
		{name: "idle after release", kind: eventSync},
		{name: "multitouch first slot", kind: eventAbsolute, code: touchTrackingID, value: 4},
		{name: "multitouch start wakes", kind: eventSync, active: true, wake: true},
		{name: "switch to second slot", kind: eventAbsolute, code: touchSlot, value: 1},
		{name: "multitouch second slot", kind: eventAbsolute, code: touchTrackingID, value: 5},
		{name: "two held contacts", kind: eventSync, active: true},
		{name: "release second slot", kind: eventAbsolute, code: touchTrackingID, value: -1},
		{name: "first contact still down", kind: eventSync, active: true},
		{name: "switch to first slot", kind: eventAbsolute, code: touchSlot},
		{name: "release first slot", kind: eventAbsolute, code: touchTrackingID, value: -1},
		{name: "multitouch release", kind: eventSync, active: true},
		{name: "idle after both released", kind: eventSync},
	} {
		active, wake := contacts.frame(step.kind, step.code, step.value)
		if active != step.active || wake != step.wake {
			t.Fatalf("%s: got activity=%v wake=%v, want activity=%v wake=%v", step.name, active, wake, step.active, step.wake)
		}
	}
}

func TestEvdevTouchStream(t *testing.T) {
	sockets, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(sockets[1])
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reports := make(chan bool, 4)
	go func() {
		defer unix.Close(sockets[0])
		readInputEvents(ctx, sockets[0], "touchscreen", func(_ time.Time, press bool) {
			reports <- press
		})
	}()

	size := binary.Size(inputEvent{})
	packet := make([]byte, 2*size)
	binary.NativeEndian.PutUint16(packet[size-8:], eventKey)
	binary.NativeEndian.PutUint16(packet[size-6:], buttonTouch)
	for _, down := range []bool{true, false} {
		value := uint32(0)
		if down {
			value = 1
		}
		binary.NativeEndian.PutUint32(packet[size-4:], value)
		if _, err := unix.Write(sockets[1], packet); err != nil {
			t.Fatal(err)
		}
		select {
		case press := <-reports:
			if press != down {
				t.Fatalf("touch state %t: got wake request %t", down, press)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing touch report for contact state %t", down)
		}
	}
}

func TestExternalInputActivity(t *testing.T) {
	for _, test := range []struct {
		name                  string
		classify              func(uint16, uint16, int32) (bool, bool, bool)
		kind, code            uint16
		value                 int32
		active, wake, instant bool
	}{
		{"letter press", keyboardActivity, eventKey, 30, 1, true, true, true},
		{"letter release", keyboardActivity, eventKey, 30, 0, true, false, false},
		{"letter repeat", keyboardActivity, eventKey, 30, 2, true, false, false},
		{"power button", keyboardActivity, eventKey, 116, 1, false, false, false},
		{"sleep button", keyboardActivity, eventKey, 142, 1, false, false, false},
		{"headset media button", keyboardActivity, eventKey, 164, 1, false, false, false},
		{"pointer movement", mouseActivity, eventRelative, 0, 4, true, true, false},
		{"scroll wheel", mouseActivity, eventRelative, 8, -1, true, true, false},
		{"pointer button", mouseActivity, eventKey, 0x110, 1, true, true, true},
		{"no movement", mouseActivity, eventRelative, 0, 0, false, false, false},
		{"mouse system control", mouseActivity, eventKey, 116, 1, false, false, false},
	} {
		active, wake, instant := test.classify(test.kind, test.code, test.value)
		if active != test.active || wake != test.wake || instant != test.instant {
			t.Errorf("%s: got activity=%v wake=%v immediate=%v, want %v %v %v",
				test.name, active, wake, instant, test.active, test.wake, test.instant)
		}
	}
}

func TestInputActivityProperty(t *testing.T) {
	for _, test := range []struct {
		properties, want string
	}{
		{"\nE:LVGL_HMI_INPUT=touchscreen\n", "touchscreen"},
		{"\nE:LVGL_HMI_INPUT=keyboard\n", "keyboard"},
		{"\nE:LVGL_HMI_INPUT=mouse\n", "mouse"},
		{"\nE:LVGL_HMI_INPUT=powerkey\n", ""},
	} {
		if got := inputActivity(test.properties); got != test.want {
			t.Errorf("inputActivity(%q) = %q, want %q", test.properties, got, test.want)
		}
	}
}
