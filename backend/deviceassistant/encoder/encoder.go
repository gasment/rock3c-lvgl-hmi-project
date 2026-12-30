// Package encoder runs BGE-small-zh-v1.5 locally on a Linux RK3566.
// It produces normalized sentence vectors only, never an action or device ID.
package encoder

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"rock3c_lvgl_hmi/backend/ai/npu"
)

const (
	DefaultDir = "/opt/rock3c-lvgl-hmi/device-assistant"
	Dimension  = 512
	length     = 32
	vocabulary = 21128
	wordSize   = vocabulary * Dimension * 2
	tableSize  = wordSize + (length+2)*Dimension*4
)

var (
	ErrTooLong  = errors.New("语义输入超过模型的 30 个词元限制")
	ErrNoTokens = errors.New("语义输入没有可识别的词元")
)

type model interface {
	run(*[length][Dimension]float32, *[length]float32, *[Dimension]float32) error
	close()
}

// Encoder owns a single synchronous RKNN context. Concurrent calls and Close
// serialize. Reuse it for a catalog and successive queries.
type Encoder struct {
	mu          sync.Mutex
	model       model
	tokens      map[string]uint16
	word        []byte
	position    [length][Dimension]float32
	scale, bias [Dimension]float32
}

// Open checks prerequisites and installed model integrity before loading RKNN.
func Open(dir string) (*Encoder, error) {
	if dir == "" {
		dir = DefaultDir
	}
	if s := npu.Detect(); !s.Available {
		return nil, errors.New(s.Detail)
	}
	e, err := loadTables(dir)
	if err != nil {
		return nil, fmt.Errorf("控制助手模型资源异常: %w", err)
	}
	e.model, err = openNative(filepath.Join(dir, "encoder.rknn"))
	if err != nil {
		return nil, err
	}
	return e, nil
}

func loadTables(dir string) (*Encoder, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return nil, err
	}
	hashes := make(map[string]string)
	for _, line := range strings.Split(string(raw), "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			hashes[f[1]] = f[0]
		}
	}
	// Stream the graph checksum to avoid holding two copies of the model.
	for _, name := range []string{"encoder.rknn", "tables.bin", "vocab.txt"} {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		hash := sha256.New()
		n, err := io.Copy(hash, f)
		f.Close()
		if err != nil {
			return nil, err
		}
		if n == 0 || hex.EncodeToString(hash.Sum(nil)) != hashes[name] {
			return nil, fmt.Errorf("%s 校验失败", name)
		}
	}
	vocab, err := os.ReadFile(filepath.Join(dir, "vocab.txt"))
	if err != nil {
		return nil, err
	}
	words := strings.Split(strings.TrimSuffix(string(vocab), "\n"), "\n")
	if len(words) != vocabulary || words[0] != "[PAD]" || words[100] != "[UNK]" || words[101] != "[CLS]" || words[102] != "[SEP]" {
		return nil, errors.New("词表与 BGE 模型不匹配")
	}
	e := &Encoder{tokens: make(map[string]uint16, vocabulary)}
	for i, word := range words {
		e.tokens[word] = uint16(i)
	}
	data, err := os.ReadFile(filepath.Join(dir, "tables.bin"))
	if err != nil {
		return nil, err
	}
	if len(data) != tableSize {
		return nil, errors.New("词向量文件尺寸不匹配")
	}
	e.word = data[:wordSize]
	data = data[wordSize:]
	readFloats := func(dst []float32) {
		for i := range dst {
			dst[i] = math.Float32frombits(binary.LittleEndian.Uint32(data))
			data = data[4:]
		}
	}
	for i := range e.position {
		readFloats(e.position[i][:])
	}
	readFloats(e.scale[:])
	readFloats(e.bias[:])
	return e, nil
}

func (e *Encoder) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.model != nil {
		e.model.close()
		e.model = nil
	}
	e.word = nil
	e.tokens = nil
}

func (e *Encoder) Encode(text string) ([]float32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.model == nil {
		return nil, errors.New("语义模型未打开")
	}
	if len(text) > 1024 {
		return nil, ErrTooLong
	}
	if !utf8.ValidString(text) {
		return nil, ErrNoTokens
	}
	ids, n, err := e.tokenize(text)
	if err != nil {
		return nil, err
	}
	var x [length][Dimension]float32
	var mask [length]float32
	for i, id := range ids {
		if i >= n {
			mask[i] = -10000
		}
		e.embed(&x[i], i, id)
	}
	var out [Dimension]float32
	if err := e.model.run(&x, &mask, &out); err != nil {
		return nil, err
	}
	var sum float64
	for _, v := range out {
		sum += float64(v) * float64(v)
	}
	if !(sum > 0) || math.IsInf(sum, 0) {
		return nil, errors.New("语义模型输出无效")
	}
	inv := 1 / math.Sqrt(sum)
	for i := range out {
		out[i] = float32(float64(out[i]) * inv)
	}
	return out[:], nil
}

// Half precision is used only for the token table. Avoid expanding 21 MiB
// into 42 MiB on a 1 GiB board. Layer normalization stays in FP32.
func half(v uint16) float32 {
	sign := uint32(v&0x8000) << 16
	exp := uint32(v>>10) & 31
	frac := uint32(v & 1023)
	if exp == 0 {
		x := float32(frac) * (1.0 / (1 << 24))
		if sign != 0 {
			return -x
		}
		return x
	}
	if exp == 31 {
		return math.Float32frombits(sign | 0x7f800000 | frac<<13)
	}
	return math.Float32frombits(sign | (exp+112)<<23 | frac<<13)
}

func (e *Encoder) embed(dst *[Dimension]float32, pos int, id uint16) {
	offset := int(id) * Dimension * 2
	row := e.word[offset : offset+Dimension*2]
	var sum float64
	for i, b := range e.position[pos] {
		dst[i] = half(binary.LittleEndian.Uint16(row[i*2:])) + b
		sum += float64(dst[i])
	}
	mean := float32(sum / Dimension)
	var varSum float64
	for i := range dst {
		dst[i] -= mean
		varSum += float64(dst[i]) * float64(dst[i])
	}
	inv := float32(1 / math.Sqrt(varSum/Dimension+1e-12))
	for i := range dst {
		dst[i] = dst[i]*inv*e.scale[i] + e.bias[i]
	}
}
