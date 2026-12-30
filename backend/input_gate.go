package main

import (
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"
)

// One aligned shared word for the lifetime of a panel attempt. The gateway and
// renderer consume evdev independently. A queued press can arrive in either
// order, so a boolean alone would leak taps after the gateway wakes the panel.
// 0 = initially awake, all ones = asleep, otherwise the last wake in monotonic µs.
const inputAsleep = ^uint64(0)

type inputGate struct {
	file *os.File
	page []byte
}

func (g *gateway) openInputGate() (*inputGate, error) {
	fd, err := unix.MemfdCreate("hmi-input", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "hmi-input")
	if err = unix.Ftruncate(fd, 8); err != nil {
		f.Close()
		return nil, err
	}
	page, err := unix.Mmap(fd, 0, 8, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, err
	}
	gate := &inputGate{file: f, page: page}
	g.mu.Lock()
	g.panel.inputGate = gate
	g.syncInputGateLocked()
	g.mu.Unlock()
	return gate, nil
}

func (g *gateway) closeInputGate(gate *inputGate) {
	g.mu.Lock()
	if g.panel.inputGate == gate {
		g.panel.inputGate = nil
	}
	g.mu.Unlock()
	unix.Munmap(gate.page)
	gate.file.Close()
}

func (gate *inputGate) attach(cmd *exec.Cmd) {
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "HMI_INPUT_FD="+strconv.Itoa(3+len(cmd.ExtraFiles)))
	cmd.ExtraFiles = append(cmd.ExtraFiles, gate.file)
}

func (gate *inputGate) word() *uint64 {
	return (*uint64)(unsafe.Pointer(unsafe.SliceData(gate.page)))
}

// Update before blanking starts and only reopen after the hardware reports on.
func (g *gateway) syncInputGateLocked() {
	gate := g.panel.inputGate
	if gate == nil {
		return
	}
	if g.screenAsleepLocked() {
		atomic.StoreUint64(gate.word(), inputAsleep)
	} else if atomic.LoadUint64(gate.word()) == inputAsleep {
		var ts unix.Timespec
		if unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts) == nil {
			atomic.StoreUint64(gate.word(), uint64(ts.Nano()/1000))
		}
	}
}
