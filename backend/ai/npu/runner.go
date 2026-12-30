// Package npu scores normalized telemetry with the AI2 RK3566 predictor.
package npu

import (
	"context"
	"errors"
	"math"
	"sync"
)

const (
	batch  = 8
	past   = 24
	future = 8
	// Frozen 99.5th percentiles from reports/ai2/forecast/results.json.
	peakLimit = 3.2070447421073913
	biasLimit = 1.9322751063108463
)

type inputBatch [batch][past]float32
type outputBatch [batch][future]float32

type predictor interface {
	predict(*inputBatch, *outputBatch) error
	close()
}

// Runner initializes the runtime lazily, then serializes its use and release.
// Failures never publish partial scores. The caller selects the CPU fallback.
type Runner struct {
	mu    sync.Mutex
	model predictor
}

func New() *Runner { return &Runner{} }

// Close releases resources. Subsequent Score calls may initialize a new model.
func (r *Runner) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.release()
}

func (r *Runner) release() {
	if r.model != nil {
		r.model.close()
		r.model = nil
	}
}

func (r *Runner) Score(ctx context.Context, windows [][]float32) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(windows) == 0 {
		return []float64{}, nil
	}
	if len(windows) > 1024 {
		return nil, errors.New("NPU 单轮最多 1024 个窗口")
	}
	for _, w := range windows {
		if len(w) != past+future {
			return nil, errors.New("NPU 需要 32 点窗口")
		}
		for _, v := range w {
			if !(v >= -6 && v <= 6) {
				return nil, errors.New("NPU 窗口未归一化")
			}
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.model == nil {
		model, err := openModel()
		if err != nil {
			return nil, err
		}
		r.model = model
	}
	scores := make([]float64, len(windows))
	var in inputBatch
	var out outputBatch
	for start := 0; start < len(windows); start += batch {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		group := windows[start:min(start+batch, len(windows))]
		clear(in[:])
		for i, w := range group {
			copy(in[i][:], w[:past])
		}
		if err := r.model.predict(&in, &out); err != nil {
			r.release()
			return nil, err
		}
		for i, w := range group {
			var peak, sum float64
			for j, y := range out[i] {
				d := float64(w[past+j]) - float64(y)
				peak = max(peak, math.Abs(d))
				sum += d
			}
			ratio := max(peak/peakLimit, math.Abs(sum)/future/biasLimit)
			if math.IsNaN(ratio) || math.IsInf(ratio, 0) {
				r.release()
				return nil, errors.New("NPU 返回非有限预测值")
			}
			scores[start+i] = ratio / (1 + ratio)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return scores, nil
}
