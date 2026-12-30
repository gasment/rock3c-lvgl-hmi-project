package npu

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProbeRemappedDRM(t *testing.T) {
	root := t.TempDir()
	write := func(path, value string) {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const status = "/proc/device-tree/npu@fde40000/status"
	const base = "/sys/bus/platform/devices/fde40000.npu/"
	if s := detect(root, true); s.Enabled || s.Available {
		t.Fatal(s)
	}
	write(status, "disabled\x00")
	if s := detect(root, true); s.Enabled || s.Available {
		t.Fatal(s)
	}
	write(status, "okay\x00")
	if s := detect(root, true); !s.Enabled || s.Available {
		t.Fatal(s)
	}
	write(base+"drm/renderD133", "")
	if err := os.Mkdir(filepath.Join(root, base, "RKNPU"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("RKNPU", filepath.Join(root, base, "driver")); err != nil {
		t.Fatal(err)
	}
	write("/sys/module/rknpu/version", "0.9.8\n")
	write("/dev/dri/renderD128", "unrelated")
	write("/dev/dri/renderD133", "")
	if s := detect(root, true); s.Device != "/dev/dri/renderD133" || s.Available {
		t.Fatal(s)
	}
	write(library+".2.3.0", "")
	if err := os.Symlink("librknnrt.so.2.3.0", filepath.Join(root, library)); err != nil {
		t.Fatal(err)
	}
	if s := detect(root, true); !s.Available || s.Driver != "RKNPU 0.9.8" || s.Runtime != "librknnrt.so.2.3.0" {
		t.Fatal(s)
	}
	if s := detect(root, false); s.Available {
		t.Fatal(s)
	}
}

func TestStub(t *testing.T) {
	if compiled {
		t.Skip("native build")
	}
	if _, err := New().Score(t.Context(), [][]float32{make([]float32, 32)}); err == nil {
		t.Fatal("stub produced scores")
	}
}
