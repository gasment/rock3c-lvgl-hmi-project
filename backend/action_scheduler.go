package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	actionSlots          = 4
	actionQueueLimit     = 64
	actionSourceLimit    = 8
	actionStepLimit      = 64
	actionLifetime       = 180 * time.Second
	actionServiceTimeout = 10 * time.Second
)

type actionRecord struct {
	Source string `json:"source"`
	Event  string `json:"event"`
	Step   int    `json:"step,omitempty"`
	Action string `json:"action,omitempty"`
	Status string `json:"status"`
	WaitMS int64  `json:"wait_ms"`
	RunMS  int64  `json:"run_ms"`
	RunUS  int64  `json:"run_us"`
}
type actionJob struct {
	actionRecord
	owner             *automationRuntime
	mode              string
	interactive       bool
	inLoopOrWait      bool // guarded by automation.mu
	superseded        bool
	parent            context.Context
	cancel            context.CancelFunc
	enqueued, started time.Time
	run               func(context.Context, *actionJob) error
	// Called with automation.mu held, only for admitted jobs.
	done func(error)
}
type actionStats struct {
	MaxConcurrency int            `json:"max_concurrency"`
	Running        int            `json:"running"`
	Queued         int            `json:"queued"`
	Peak           int            `json:"peak"`
	Completed      uint64         `json:"completed"`
	Failed         uint64         `json:"failed"`
	Timeout        uint64         `json:"timeout"`
	Cancelled      uint64         `json:"cancelled"`
	Rejected       uint64         `json:"rejected"`
	Recent         []actionRecord `json:"recent"`
}

// Admission, generation changes and completion accounting share automation.mu.
// Only admitted, running lists have goroutines. No lock spans a list execution.
type actionScheduler struct {
	active    map[string]*actionJob
	queue     []*actionJob
	streak    int
	stats     actionStats
	resources actionResources
}

func (s *actionScheduler) record(j *actionJob, status string) {
	st := &s.stats
	switch status {
	case "success":
		st.Completed++
	case "failed":
		st.Failed++
	case "timeout":
		st.Timeout++
	case "cancelled":
		st.Cancelled++
	case "rejected":
		st.Rejected++
	}
	j.Status = status
	if j.started.IsZero() {
		j.WaitMS = time.Since(j.enqueued).Milliseconds()
	} else {
		j.WaitMS = j.started.Sub(j.enqueued).Milliseconds()
		j.RunUS = time.Since(j.started).Microseconds()
		j.RunMS = j.RunUS / 1000
	}
	if len(st.Recent) == 100 {
		st.Recent = st.Recent[1:]
	}
	st.Recent = append(st.Recent, j.actionRecord)
}

func (s *actionScheduler) discard(match func(*actionJob) bool) {
	s.queue = slices.DeleteFunc(s.queue, func(j *actionJob) bool {
		if !match(j) {
			return false
		}
		s.record(j, "cancelled")
		if j.done != nil {
			j.done(context.Canceled)
		}
		return true
	})
}

func (g *gateway) invalidateActionsLocked(rt *automationRuntime) {
	rt.generation++
	s := &g.actions
	s.discard(func(j *actionJob) bool { return j.owner == rt })
	for _, j := range s.active {
		if j.owner == rt {
			j.cancel()
		}
	}
	g.dispatchActionsLocked()
}

func (g *gateway) submitActionLocked(j *actionJob) error {
	s := &g.actions
	j.enqueued = time.Now()
	reject := func(reason string) error { s.record(j, "rejected"); return errors.New(reason) }
	if j.parent == nil {
		j.parent = g.automation.ctx
	}
	if j.parent == nil || j.parent.Err() != nil {
		return reject("动作运行环境已停止")
	}
	if s.active == nil {
		s.active = make(map[string]*actionJob)
	}
	running := s.active[j.Source]
	waiting := 0
	for _, q := range s.queue {
		if q.Source == j.Source {
			waiting++
		}
	}
	switch j.mode {
	case "single":
		if running != nil || waiting > 0 {
			return reject("来源已有动作")
		}
	case "restart", "latest":
		if waiting > 0 {
			s.discard(func(q *actionJob) bool { return q.Source == j.Source })
		}
	case "queued", "":
		if waiting >= actionSourceLimit {
			return reject("来源等待队列已满")
		}
	default:
		return reject("无效动作模式")
	}
	if len(s.queue) >= actionQueueLimit && (len(s.active) >= actionSlots || running != nil) {
		return reject("动作等待队列已满")
	}
	if running != nil {
		if j.mode == "latest" {
			running.superseded = true
		}
		if j.mode == "restart" || j.mode == "latest" && running.inLoopOrWait {
			running.cancel()
		}
	}
	s.queue = append(s.queue, j)
	g.dispatchActionsLocked()
	return nil
}

func (g *gateway) dispatchActionsLocked() {
	s := &g.actions
	s.discard(func(j *actionJob) bool { return j.parent.Err() != nil })
	for len(s.active) < actionSlots {
		high, normal := -1, -1
		for i, j := range s.queue {
			if s.active[j.Source] != nil {
				continue
			}
			if j.interactive {
				if high < 0 {
					high = i
				}
			} else if normal < 0 {
				normal = i
			}
		}
		idx := normal
		if high >= 0 && (normal < 0 || s.streak < 3) {
			idx = high
		}
		if idx < 0 {
			return
		}
		j := s.queue[idx]
		s.queue = slices.Delete(s.queue, idx, idx+1)
		if j.interactive {
			s.streak = min(3, s.streak+1)
		} else {
			s.streak = 0
		}
		ctx, cancel := context.WithTimeout(j.parent, actionLifetime)
		j.started, j.cancel = time.Now(), cancel
		s.active[j.Source] = j
		s.stats.Peak = max(s.stats.Peak, len(s.active))
		go g.runActionJob(ctx, j)
	}
}

func (g *gateway) runActionJob(ctx context.Context, j *actionJob) {
	var err error
	defer func() {
		if recover() != nil {
			err = errors.New("动作执行异常")
		}
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		j.cancel()
		delete(g.actions.active, j.Source)
		status := "success"
		switch {
		case errors.Is(err, context.Canceled):
			status = "cancelled"
		case errors.Is(err, context.DeadlineExceeded):
			status = "timeout"
		case err != nil:
			status = "failed"
		}
		g.actions.record(j, status)
		if j.done != nil {
			j.done(err)
		}
		g.dispatchActionsLocked()
	}()
	if err = ctx.Err(); err == nil {
		err = j.run(ctx, j)
	}
}

func (g *gateway) actionDiagnostics(w http.ResponseWriter, r *http.Request) {
	g.automation.mu.Lock()
	st := g.actions.stats
	st.MaxConcurrency = actionSlots
	st.Running, st.Queued = len(g.actions.active), len(g.actions.queue)
	st.Recent = slices.Clone(st.Recent)
	g.automation.mu.Unlock()
	jsonResponse(w, 200, st)
}

// Reserve the complete target set atomically. A wildcard covers only its
// own domain, so a broad HA call cannot block local or CSS writes.
type actionResources struct {
	mu      sync.Mutex
	held    map[string]bool
	changed chan struct{}
}

func (r *actionResources) conflict(keys []string) bool {
	for _, key := range keys {
		if r.held[key] {
			return true
		}
		if domain, _, ok := strings.Cut(key, ":"); ok && (domain == "ha" || domain == "css") {
			if r.held[domain+":*"] {
				return true
			}
			if key == domain+":*" {
				for k := range r.held {
					if strings.HasPrefix(k, domain+":") {
						return true
					}
				}
			}
		}
	}
	return false
}
func (r *actionResources) with(ctx context.Context, keys []string, fn func() error) error {
	r.mu.Lock()
	if r.held == nil {
		r.held = map[string]bool{}
		r.changed = make(chan struct{})
	}
	for r.conflict(keys) {
		changed := r.changed
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
		r.mu.Lock()
	}
	for _, k := range keys {
		r.held[k] = true
	}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		for _, k := range keys {
			delete(r.held, k)
		}
		close(r.changed)
		r.changed = make(chan struct{})
		r.mu.Unlock()
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn()
}

func (g *gateway) submitProgramLocked(rt *automationRuntime, p automationProgram, trigger automationTrigger, source string, interactive bool, done func(error)) error {
	generation := rt.generation
	job := &actionJob{actionRecord: actionRecord{Source: source, Event: trigger.Kind}, owner: rt, mode: p.Mode, interactive: interactive, done: done}
	if trigger.device != nil {
		job.parent = trigger.device
	}
	job.run = func(ctx context.Context, j *actionJob) error {
		if err := g.runActionList(ctx, j, rt, generation, p, trigger); err != nil {
			return fmt.Errorf("第 %d 步 %s: %w", j.Step, j.Action, err)
		}
		return nil
	}
	return g.submitActionLocked(job)
}
