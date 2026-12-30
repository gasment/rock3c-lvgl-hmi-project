package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUARTActivityFile(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "current")

	if devices, available := readUARTActivity(current); available || len(devices) != 0 {
		t.Fatalf("missing files: %+v, available=%t", devices, available)
	}
	if err := os.WriteFile(current, []byte("5 36 48\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if devices, available := readUARTActivity(current); !available ||
		!reflect.DeepEqual(devices, []peripheral{{"/dev/ttyS5", "TX 36 / RX 48"}}) {
		t.Fatalf("activity file: %+v, available=%t", devices, available)
	}
}
