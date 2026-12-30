package main

import (
	"encoding/binary"
	"testing"
)

func TestPipe(t *testing.T) {
	if len(statusRoutes()) != 64 {
		t.Fatal("route count")
	}
	routes := map[uint32]uint32{1: 64, 2: 15, 3: 65}
	p, err := encode(frame{At: 11, Eval: 22, Values: map[uint32]any{1: "温度"}}, routes)
	if err != nil || len(p) != 34 || binary.LittleEndian.Uint32(p) != 1 || binary.LittleEndian.Uint64(p[4:]) != 11 || binary.LittleEndian.Uint64(p[12:]) != 22 || binary.LittleEndian.Uint32(p[20:]) != 64 || binary.LittleEndian.Uint32(p[24:]) != 6 || string(p[28:]) != "温度" {
		t.Fatal(p, err)
	}
	for _, m := range []map[uint32]any{{1: true}, {2: 1000.0}, {2: 1.1}, {3: -1.0}, {4: 1.0}} {
		if _, err := encode(frame{Values: m}, routes); err == nil {
			t.Fatal(m)
		}
	}
}
