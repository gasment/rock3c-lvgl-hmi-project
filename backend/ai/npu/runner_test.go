package npu

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

type fake struct {
	calls, closed int
	before        func(int, *inputBatch, *outputBatch) error
}

func (f *fake) predict(in *inputBatch, out *outputBatch) error {
	f.calls++
	if f.before != nil {
		return f.before(f.calls, in, out)
	}
	return nil
}
func (f *fake) close() { f.closed++ }

func TestTemporalBatches(t *testing.T) {
	x := make([][]float32, 11)
	for i := range x {
		x[i] = make([]float32, 32)
		x[i][23] = float32(i) / 2
		x[i][24] = float32(i) / 2
		x[i][31] = -float32(i) / 2
	}
	x[1][24] = 2
	for j := 24; j < 32; j++ {
		x[2][j] = 2
	}
	f := &fake{before: func(n int, in *inputBatch, _ *outputBatch) error {
		for i, w := range in {
			k := (n-1)*batch + i
			if k < len(x) {
				if !slices.Equal(w[:], x[k][:past]) {
					t.Fatalf("window %d input mismatch", k)
				}
			} else if w != [past]float32{} {
				t.Fatal("stale batch")
			}
		}
		return nil
	}}
	r := &Runner{model: f}
	result, err := r.Score(t.Context(), x)
	if err != nil || len(result) != 11 || result[2] < .5 || result[0] != 0 || result[1] >= .5 || result[10] < .5 || f.calls != 2 {
		t.Fatal(result, err)
	}
	r.Close()
	r.Close()
	if f.closed != 1 {
		t.Fatal("wrong release count")
	}
}

func TestScoreRejectAndCancel(t *testing.T) {
	f := new(fake)
	r := &Runner{model: f}
	bad := func(v float32) []float32 {
		x := make([]float32, 32)
		x[31] = v
		return x
	}
	for _, v := range [][]float32{nil, make([]float32, 33), bad(float32(math.NaN())), bad(-6.1), bad(6.1)} {
		if _, err := r.Score(t.Context(), [][]float32{v}); err == nil {
			t.Fatal("invalid window accepted")
		}
	}
	if f.calls != 0 {
		t.Fatal("invalid input reached backend")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.before = func(int, *inputBatch, *outputBatch) error { cancel(); return nil }
	if scores, err := r.Score(ctx, [][]float32{make([]float32, 32)}); scores != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(scores, err)
	}
	r.Close()
}

func TestFailureReleases(t *testing.T) {
	for _, mode := range []string{"error", "nan"} {
		f := &fake{before: func(n int, _ *inputBatch, out *outputBatch) error {
			if n == 2 {
				if mode == "error" {
					return errors.New("failed")
				}
				out[0][0] = float32(math.NaN())
			}
			return nil
		}}
		r := &Runner{model: f}
		x := make([][]float32, 9)
		for i := range x {
			x[i] = make([]float32, 32)
		}
		if scores, err := r.Score(t.Context(), x); err == nil || scores != nil || f.closed != 1 || r.model != nil {
			t.Fatal(scores, err)
		}
	}
}

// Opt-in board regression against independent RKNN Lite2 predictions.
func TestBoard(t *testing.T) {
	if os.Getenv("AI4_SYNTHETIC_BOARD") != "1" {
		t.Skip("requires RK3566 and synthetic fixtures")
	}
	var fixture struct {
		Synthetic bool
		Series    []struct {
			Alias  string
			Window []float32
		}
	}
	read := func(file string, v any) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, v); err != nil {
			t.Fatal(err)
		}
	}
	read("synthetic.json", &fixture)
	if !fixture.Synthetic || len(fixture.Series) != 160 {
		t.Fatal("synthetic fixture required")
	}
	var reference map[string]float64
	read("scores.json", &reference)
	windows := make([][]float32, len(fixture.Series))
	for i, s := range fixture.Series {
		windows[i] = s.Window
	}
	t.Logf("prerequisites: %+v", Detect())
	r := New()
	defer r.Close()
	var timings []time.Duration
	var maxErr float64
	for i := 0; i < 12; i++ {
		if i == 11 {
			r.Close()
		}
		start := time.Now()
		scores, err := r.Score(t.Context(), windows)
		elapsed := time.Since(start)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 || i == 11 {
			t.Log("cold", elapsed)
		} else {
			timings = append(timings, elapsed)
		}
		for j, x := range scores {
			ref, ok := reference[fixture.Series[j].Alias]
			maxErr = max(maxErr, math.Abs(x-ref))
			if !ok || maxErr > .001 || (x >= .5) != (ref >= .5) {
				t.Fatalf("window %d score %v expected %v", j, x, ref)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	slices.Sort(timings)
	t.Logf("160 windows, warm min %v median %v max %v, max score delta %.8f", timings[0], (timings[4]+timings[5])/2, timings[9], maxErr)
}
