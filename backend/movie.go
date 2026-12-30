package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"io"
	"os"
	"regexp"
	"strconv"

	"rock3c_lvgl_hmi/backend/scene"
)

const movieMagic = 0x31544f4d

var spritePattern = regexp.MustCompile("(?i)_sprite_fw([0-9]+)_fh([0-9]+)_fc([0-9]+)_fps([0-9]+)[.]webp$")

type spriteSpec struct {
	Type   string `yaml:"type"`
	Width  int    `yaml:"frame_width"`
	Height int    `yaml:"frame_height"`
	Count  int    `yaml:"frame_count"`
	FPS    int    `yaml:"fps"`
}

func (s *assetSpec) sprite(format string) error {
	m := spritePattern.FindStringSubmatch(s.Path)
	if s.Type == "" && m != nil {
		s.Type = "sprite"
		for i, v := range []*int{&s.Width, &s.Height, &s.Count, &s.FPS} {
			if *v == 0 {
				*v, _ = strconv.Atoi(m[i+1])
			}
		}
	}
	if s.spriteSpec == (spriteSpec{}) {
		return nil
	}
	if s.Type != "sprite" || format != "webp" || s.Width < 1 || s.Height < 1 || s.Width > 8192 || s.Height > 8192 || s.Count < 1 || s.Count > 3600 || s.FPS < 1 || s.FPS > 120 {
		return fmt.Errorf("精灵图需要 WebP、正确帧宽高、1～3600 帧和 1～120 fps")
	}
	return nil
}

// Read dimensions from the normalized asset, including sprite frame size.
func imageInfo(path string, a *scene.Asset, n int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var head [3]uint32
	if err = binary.Read(f, binary.LittleEndian, &head); err != nil {
		return err
	}
	w, h := head[0], head[1]
	if head[0] == movieMagic || head[0] == vectorMagic {
		w, h = head[1], head[2]
		if head[0] == vectorMagic {
			var meta [5]uint32
			if err = binary.Read(f, binary.LittleEndian, &meta); err != nil {
				return err
			}
			if meta[0] > 3600 || meta[1] > 32 || (meta[0] == 0) != (meta[1] == 0) {
				return fmt.Errorf("SVG 元数据无效")
			}
			a.Vector, a.Frames, a.Layers = true, int(meta[0]), int(meta[1])
			if meta[3] != 0 && meta[3] != (meta[0]*meta[1]+3)&^3 {
				return fmt.Errorf("SVG 透明度表长度无效")
			}
			a.AlphaBytes = int(meta[3])
		}
		if !a.Vector || a.Layers > 0 {
			a.Movie = n
		}
	}
	if w == 0 || h == 0 || w > 8192 || h > 8192 {
		return fmt.Errorf("图像尺寸无效")
	}
	a.Width, a.Height = int(w), int(h)
	return nil
}
func movieHeader(out io.Writer, w, h, n, layers, loops, aw, ah int, ends []uint32) error {
	if err := binary.Write(out, binary.LittleEndian, [8]uint32{movieMagic, uint32(w), uint32(h), uint32(n), uint32(layers), uint32(loops), uint32(aw), uint32(ah)}); err != nil {
		return err
	}
	return binary.Write(out, binary.LittleEndian, ends)
}
func (s assetSpec) atlas(tmp *os.File) error {
	b, e := os.ReadFile(tmp.Name())
	if e != nil {
		return e
	}
	w, h, ok := imageSize(b, int64(len(b)))
	if !ok || w/s.Width*(h/s.Height) < s.Count || w%s.Width != 0 || h%s.Height != 0 {
		return fmt.Errorf("WebP 图集尺寸与单帧或帧数不符")
	}
	if _, e = tmp.Seek(0, 0); e != nil {
		return e
	}
	ends := make([]uint32, s.Count)
	for i := range ends {
		ends[i] = uint32(((i+1)*1000 + s.FPS/2) / s.FPS)
	}
	if e = movieHeader(tmp, s.Width, s.Height, s.Count, 0, 0, w, h, ends); e != nil {
		return e
	}
	_, e = tmp.Write(b[8:])
	return e
}

// Walk sub-block lengths before DecodeAll, bounding even highly compressed GIFs.
func gifLimits(b []byte) error {
	bad := fmt.Errorf("GIF 格式无效或超出 64 MiB / 3600 帧限制")
	if len(b) < 14 {
		return bad
	}
	w, h := int(binary.LittleEndian.Uint16(b[6:])), int(binary.LittleEndian.Uint16(b[8:]))
	if w < 1 || h < 1 || w > 8192 || h > 8192 {
		return bad
	}
	palette := func(c byte) int {
		if c&128 != 0 {
			return 6 << (c & 7)
		}
		return 0
	}
	i, n := 13+palette(b[10]), 0
	for i < len(b) {
		switch b[i] {
		case 0x3b:
			if n > 0 {
				return nil
			}
			return bad
		case 0x21:
			i += 2
		case 0x2c:
			if i+10 >= len(b) {
				return bad
			}
			n++
			if n > 3600 || int64(n)*int64(w*h*4+4)+32 > 64<<20 {
				return bad
			}
			i += 11 + palette(b[i+9])
		default:
			return bad
		}
		for i < len(b) {
			size := int(b[i])
			i += 1 + size
			if size == 0 {
				break
			}
		}
	}
	return bad
}
func gifMovie(out io.Writer, data []byte) error {
	if e := gifLimits(data); e != nil {
		return e
	}
	g, e := gif.DecodeAll(bytes.NewReader(data))
	if e != nil {
		return e
	}
	n := len(g.Image)
	w, h := g.Config.Width, g.Config.Height
	ends := make([]uint32, n)
	var elapsed uint32
	for i, d := range g.Delay {
		elapsed += uint32(max(1, d) * 10)
		ends[i] = elapsed
	}
	loops := g.LoopCount
	if loops < 0 {
		loops = 1
	} else if loops > 0 {
		loops++
	}
	if e = movieHeader(out, w, h, n, 0, loops, 0, 0, ends); e != nil {
		return e
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	pixels := make([]byte, w*h*4)
	for i, p := range g.Image {
		var previous []byte
		if g.Disposal[i] == gif.DisposalPrevious {
			previous = bytes.Clone(canvas.Pix)
		}
		draw.Draw(canvas, p.Rect, p, p.Rect.Min, draw.Over)
		copy(pixels, canvas.Pix)
		for j := 0; j < len(pixels); j += 4 {
			pixels[j], pixels[j+2] = pixels[j+2], pixels[j]
		}
		if _, e = out.Write(pixels); e != nil {
			return e
		}
		switch g.Disposal[i] {
		case gif.DisposalBackground:
			draw.Draw(canvas, p.Rect, image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			copy(canvas.Pix, previous)
		}
	}
	return nil
}
