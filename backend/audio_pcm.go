package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const maxAudioBytes = 16 << 20

func audioSourceName(source string) (string, error) {
	name, ok := strings.CutPrefix(source, "assets/")
	ext := strings.ToLower(filepath.Ext(name))
	if !ok || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") || (ext != ".wav" && ext != ".mp3") {
		return "", errors.New("音频文件须使用 assets/ 下的 WAV 或 MP3 相对路径")
	}
	return name, nil
}

func (g *gateway) openAudioSource(name string) (*os.File, error) {
	const mode = os.O_RDONLY | syscall.O_NONBLOCK
	if g.assetRoot != nil {
		file, err := g.assetRoot.OpenFile(name, mode, 0)
		if !errors.Is(err, os.ErrNotExist) {
			return file, err
		}
	}
	root, err := os.OpenRoot(filepath.Join(g.dist, "assets"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenFile(name, mode, 0)
}

func (g *gateway) openAudioAsset(source string) (*os.File, error) {
	name, err := audioSourceName(source)
	if err != nil {
		return nil, err
	}
	file, err := g.openAudioSource(name)
	if err != nil {
		return nil, fmt.Errorf("无法打开音频 %s：%w", source, err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxAudioBytes {
		file.Close()
		return nil, errors.New("音频须为不超过 16 MiB 的常规文件")
	}
	return file, nil
}

func (g *gateway) audioPCM(source string, volume int) ([]byte, int, error) {
	if source == "" {
		const rate = 48000
		return audioTone(rate, 1000, 440, 12000, volume), rate, nil
	}
	file, err := g.openAudioAsset(source)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxAudioBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if len(raw) > maxAudioBytes {
		return nil, 0, errors.New("音频文件超过 16 MiB")
	}
	return wavStereoPCM(raw, volume)
}

func audioTone(rate, durationMS, frequency, amplitude, volume int) []byte {
	frames := rate * durationMS / 1000
	fadeFrames := min(rate/50, frames/4)
	data := make([]byte, frames*4)
	for i := 0; i < frames; i++ {
		fade := min(1, float64(i)/float64(fadeFrames), float64(frames-1-i)/float64(fadeFrames))
		sample := int16(float64(amplitude*volume) / 100 * fade * math.Sin(2*math.Pi*float64(frequency*i)/float64(rate)))
		binary.LittleEndian.PutUint16(data[i*4:], uint16(sample))
		binary.LittleEndian.PutUint16(data[i*4+2:], uint16(sample))
	}
	return data
}

func wavStereoPCM(raw []byte, volume int) ([]byte, int, error) {
	le := binary.LittleEndian
	invalid := errors.New("WAV 内容不完整或格式无效")
	if len(raw) < 12 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, 0, invalid
	}
	size := int(le.Uint32(raw[4:8]))
	if size < 4 || size > len(raw)-8 {
		return nil, 0, invalid
	}
	var format, data []byte
	for chunks := raw[12 : size+8]; len(chunks) >= 8; {
		n := int(le.Uint32(chunks[4:8]))
		padded := n + n%2
		if n < 0 || padded < n || padded > len(chunks)-8 {
			return nil, 0, invalid
		}
		switch string(chunks[:4]) {
		case "fmt ":
			format = chunks[8 : 8+n]
		case "data":
			data = chunks[8 : 8+n]
		}
		chunks = chunks[8+padded:]
	}
	if len(format) < 16 || len(data) == 0 {
		return nil, 0, invalid
	}
	channels, rate := int(le.Uint16(format[2:4])), int(le.Uint32(format[4:8]))
	if le.Uint16(format[:2]) != 1 || le.Uint16(format[14:16]) != 16 ||
		(channels != 1 && channels != 2) || int(le.Uint16(format[12:14])) != 2*channels ||
		(rate != 8000 && rate != 16000 && rate != 32000 && rate != 44100 && rate != 48000 && rate != 88200 && rate != 96000) {
		return nil, 0, errors.New("请使用标准 16 位 PCM WAV，单声道或立体声，采样率 8/16/32/44.1/48/88.2/96 kHz")
	}
	if len(data)%(2*channels) != 0 {
		return nil, 0, invalid
	}
	out := data
	if channels == 1 {
		out = make([]byte, 2*len(data))
	}
	for i := 0; i < len(data); i += 2 {
		scaled := uint16(int16(int(int16(le.Uint16(data[i:]))) * volume / 100))
		if channels == 2 {
			le.PutUint16(out[i:], scaled)
		} else {
			le.PutUint16(out[2*i:], scaled)
			le.PutUint16(out[2*i+2:], scaled)
		}
	}
	return out, rate, nil
}
