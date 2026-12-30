package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

const vectorMagic = 0x31475653 // SVG1
var vectorJobs = make(chan struct{}, 2)

func importerPath() string {
	if path := os.Getenv("HMI_RESOURCE_IMPORT"); path != "" {
		return path
	}
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "hmi-resource-import")
}

// Browser and native workers use the same isolated renderer. Never serve XML.
func previewVector(w http.ResponseWriter, r *http.Request, data []byte) {
	q := r.URL.Query()
	args := []int{int(binary.LittleEndian.Uint32(data[4:])), int(binary.LittleEndian.Uint32(data[8:])), 0, 5100}
	for i, key := range []string{"w", "h", "fit", "pos"} {
		if q.Has(key) {
			v, err := strconv.Atoi(q.Get(key))
			if err != nil || v < 0 || v > []int{8192, 8192, 4, 10200}[i] {
				http.Error(w, "invalid SVG parameters", 400)
				return
			}
			args[i] = v
		}
	}
	x, y := args[0], args[1]
	if x < 1 || y < 1 || x > 8192 || y > 8192 || x*y > 16<<20 {
		http.Error(w, "invalid SVG viewport", 400)
		return
	}
	select {
	case vectorJobs <- struct{}{}:
		defer func() { <-vectorJobs }()
	case <-r.Context().Done():
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, importerPath(), "svg-render", fmt.Sprintf("%d,%d,%d,%d", x, y, args[2], args[3]))
	cmd.Stdin = bytes.NewReader(data)
	pixels, err := cmd.Output()
	if err != nil {
		http.Error(w, "SVG render failed", 422)
		return
	}
	if binary.LittleEndian.Uint32(data[16:]) != 0 {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(pixels)
		return
	}
	if len(pixels) != x*y*4 {
		http.Error(w, "invalid SVG pixels", 422)
		return
	}
	writePreviewPNG(w, pixels, x, y)
}

func writePreviewPNG(w http.ResponseWriter, pixels []byte, x, y int) {
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
	}
	w.Header().Set("Content-Type", "image/png")
	png.Encode(w, &image.NRGBA{Pix: pixels, Stride: x * 4, Rect: image.Rect(0, 0, x, y)})
}
