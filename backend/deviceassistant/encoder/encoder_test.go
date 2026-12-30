package encoder

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTokenizer(t *testing.T) {
	e := Encoder{tokens: map[string]uint16{"空": 1, "调": 2, "2": 3, "##F": 4, "？": 5}}
	ids, n, err := e.tokenize(" 2F 空调？2x")
	if err != nil || !slices.Equal(ids[:n], []uint16{101, 3, 4, 1, 2, 5, 100, 102}) {
		t.Fatal(ids, n, err)
	}
	if _, _, err = e.tokenize(" 2x "); !errors.Is(err, ErrNoTokens) {
		t.Fatal(err)
	}
	if _, _, err = e.tokenize(strings.Repeat("空", 31)); !errors.Is(err, ErrTooLong) {
		t.Fatal(err)
	}
	if _, n, err = e.tokenize(strings.Repeat("空", 30)); err != nil || n != 32 {
		t.Fatal(err, n)
	}
}

type fake struct{ call, closed int }

func (f *fake) close() { f.closed++ }
func (f *fake) run(x *[length][Dimension]float32, mask *[length]float32, out *[Dimension]float32) error {
	f.call++
	if mask[2] != 0 || mask[3] != -10000 || mask[31] != -10000 || x[1][0] != 1 || x[1][1] != -1 {
		return errors.New("unexpected input")
	}
	switch f.call {
	case 1:
		out[0], out[1] = 3, 4
	case 2:
		out[0] = float32(math.NaN())
	case 3:
		return errors.New("fixture error")
	}
	return nil
}

func TestEncode(t *testing.T) {
	if half(0x3c00) != 1 || half(0xbc00) != -1 || half(0x0001) != 1.0/(1<<24) || !math.IsNaN(float64(half(0x7fff))) {
		t.Fatal("invalid half conversion")
	}
	f := new(fake)
	e := &Encoder{tokens: map[string]uint16{"灯": 1}, model: f, word: make([]byte, 103*Dimension*2)}
	for i := range Dimension {
		e.scale[i] = 1
		binary.LittleEndian.PutUint16(e.word[2*(Dimension+i):], 0x3c00|uint16(i%2)<<15)
	}
	out, err := e.Encode("灯")
	if err != nil || len(out) != Dimension || out[0] != .6 || out[1] != .8 {
		t.Fatal(out, err)
	}
	for range 3 {
		if _, err = e.Encode("灯"); err == nil {
			t.Fatal("invalid result accepted")
		}
	}
	if _, err = e.Encode(""); !errors.Is(err, ErrNoTokens) {
		t.Fatal(err)
	}
	e.Close()
	e.Close()
	if f.closed != 1 || f.call != 4 {
		t.Fatal(f)
	}
	if _, err = e.Encode("灯"); err == nil {
		t.Fatal("closed model")
	}
	if _, err = Open(t.TempDir()); err == nil {
		t.Fatal("missing model")
	}
}

func TestFixtures(t *testing.T) {
	dir := os.Getenv("DEVICE_ASSISTANT_FIXTURES")
	if dir == "" {
		t.Skip("optional synthetic fixtures")
	}
	e, err := loadTables(filepath.Join(dir, "deploy"))
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var sentences []string
	if err := json.Unmarshal(read("sentences.json"), &sentences); err != nil {
		t.Fatal(err)
	}
	raw := read("ids.bin")
	if len(sentences) == 0 || len(raw) != len(sentences)*length*2 {
		t.Fatal("invalid fixture size")
	}
	for i, text := range sentences {
		ids, _, err := e.tokenize(text)
		if err != nil {
			t.Fatal(i, err)
		}
		for j, id := range ids {
			if id != binary.LittleEndian.Uint16(raw) {
				t.Fatalf("fixture %d token %d", i, j)
			}
			raw = raw[2:]
		}
	}
	t.Logf("%d Chinese inputs matched the tokenizer", len(sentences))
}

func TestBoard(t *testing.T) {
	dir := os.Getenv("DEVICE_ASSISTANT_MODEL_DIR")
	if dir == "" {
		t.Skip("requires RK3566")
	}
	start := time.Now()
	e, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	t.Log("open", time.Since(start))
	var durations []time.Duration
	var vectors [][]float32
	for _, s := range []string{"打开二楼客厅主灯", "二楼客厅主灯", "主卧空调", "厨房水壶"} {
		v, err := e.Encode(s)
		if err != nil {
			t.Fatal(err)
		}
		vectors = append(vectors, v)
	}
	dot := func(a, b []float32) float64 {
		var z float64
		for i, v := range a {
			z += float64(v) * float64(b[i])
		}
		return z
	}
	matched := dot(vectors[0], vectors[1])
	t.Log("synthetic scores", matched, dot(vectors[0], vectors[2]), dot(vectors[0], vectors[3]))
	if matched < .85 || matched <= max(dot(vectors[0], vectors[2]), dot(vectors[0], vectors[3])) {
		t.Fatal("unsafe ranking")
	}
	fixtures := os.Getenv("DEVICE_ASSISTANT_FIXTURES")
	if fixtures == "" {
		return
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(fixtures, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var sentences []string
	if err := json.Unmarshal(read("sentences.json"), &sentences); err != nil {
		t.Fatal(err)
	}
	raw := read("expected.bin")
	if len(sentences) == 0 || len(raw) != len(sentences)*Dimension*4 {
		t.Fatal("invalid fixture size")
	}
	worst := 1.0
	for i, text := range sentences {
		start = time.Now()
		v, err := e.Encode(text)
		if err != nil {
			t.Fatal(i, err)
		}
		durations = append(durations, time.Since(start))
		var expected [Dimension]float32
		for j := range expected {
			expected[j] = math.Float32frombits(binary.LittleEndian.Uint32(raw))
			raw = raw[4:]
		}
		sim := dot(v, expected[:]) / math.Sqrt(dot(expected[:], expected[:]))
		if !(sim >= .999) {
			t.Fatalf("row %d cosine %g", i, sim)
		}
		worst = min(worst, sim)
		time.Sleep(10 * time.Millisecond)
	}
	slices.Sort(durations)
	n := len(durations)
	t.Logf("%d inputs, minimum cosine %.7f, p50 %v p95 %v max %v", n, worst, durations[n/2], durations[n*95/100], durations[n-1])
}
