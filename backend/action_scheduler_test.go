package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func enqueueTestAction(g *gateway, source, mode string, high bool, run func(context.Context, *actionJob) error) error {
	g.automation.mu.Lock()
	defer g.automation.mu.Unlock()
	return g.submitActionLocked(&actionJob{actionRecord: actionRecord{Source: source}, mode: mode, interactive: high, run: run})
}

func TestActionPool(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gateway{}
		g.automation.ctx = t.Context()
		gate := make(chan struct{})
		entries := make(chan int, 16)
		for i := 0; i < 16; i++ {
			if err := enqueueTestAction(g, fmt.Sprint(i), "", i%2 == 0, func(ctx context.Context, j *actionJob) error {
				entries <- i
				<-gate
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait()
		if len(entries) != 4 || len(g.actions.queue) != 12 {
			t.Fatalf("running %d queued %d", len(entries), len(g.actions.queue))
		}
		close(gate)
		synctest.Wait()
		if s := g.actions.stats; s.Peak != 4 || s.Completed != 16 || len(g.actions.active) > 0 {
			t.Fatal(s)
		}
	})
}

func TestActionModes(t *testing.T) {
	for mode, want := range map[string][]int{"queued": {1, 2, 3}, "latest": {1, 3}, "single": {1}, "restart": {3}} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &gateway{}
				g.automation.ctx = t.Context()
				gate := make(chan struct{})
				var ran []int
				for i := 1; i <= 3; i++ {
					err := enqueueTestAction(g, "same", mode, true, func(ctx context.Context, j *actionJob) error {
						select {
						case <-ctx.Done():
							return ctx.Err()
						case <-gate:
						}
						if ctx.Err() == nil {
							ran = append(ran, i)
						}
						return ctx.Err()
					})
					if (err != nil) != (mode == "single" && i > 1) {
						t.Fatal(i, err)
					}
					synctest.Wait()
				}
				close(gate)
				synctest.Wait()
				if !slices.Equal(want, ran) {
					t.Fatalf("got %v, want %v", ran, want)
				}
			})
		})
	}
}

func TestActionQueueLimitsFairnessAndTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gateway{}
		g.automation.ctx = t.Context()
		gate := make(chan struct{})
		wait := func(ctx context.Context, j *actionJob) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-gate:
				return nil
			}
		}
		for i := 0; i < 4; i++ {
			if err := enqueueTestAction(g, fmt.Sprint(i), "", false, wait); err != nil {
				t.Fatal(err)
			}
		}
		for i := 0; i < 64; i++ {
			if err := enqueueTestAction(g, fmt.Sprintf("group%d", i/8), "", i >= 8, wait); err != nil {
				t.Fatal(err)
			}
			if i == 7 && enqueueTestAction(g, "group0", "", false, wait) == nil {
				t.Fatal("source overflow")
			}
		}
		if enqueueTestAction(g, "extra", "", false, wait) == nil {
			t.Fatal("queue overflow")
		}
		gate <- struct{}{}
		synctest.Wait()
		gate <- struct{}{}
		synctest.Wait()
		gate <- struct{}{}
		synctest.Wait()
		gate <- struct{}{}
		synctest.Wait()
		g.automation.mu.Lock()
		admitted := g.actions.active["group0"] != nil
		g.automation.mu.Unlock()
		if !admitted {
			t.Fatal("normal priority starved")
		}
		time.Sleep(actionLifetime + time.Millisecond)
		synctest.Wait()
		close(gate)
		synctest.Wait()
		st := g.actions.stats
		if st.Timeout != 4 || st.Rejected != 2 || st.Completed != 64 {
			t.Fatalf("timeout=%d rejected=%d completed=%d", st.Timeout, st.Rejected, st.Completed)
		}
	})
}

func TestActionResourceConflicts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var r actionResources
		ctx := t.Context()
		gate := make(chan struct{})
		go r.with(ctx, commandKeys([]any{"light.a", "light.b"}, nil, nil), func() error { <-gate; return nil })
		synctest.Wait()
		for _, key := range []string{"ha:light.b", "ha:*"} {
			limited, cancel := context.WithTimeout(ctx, time.Millisecond)
			err := r.with(limited, []string{key}, func() error { return nil })
			cancel()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(key, err)
			}
		}
		if err := r.with(ctx, []string{"local:panel.test", "ha:light.c"}, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		close(gate)
		synctest.Wait()
		if len(r.held) != 0 {
			t.Fatal("resource leak")
		}
	})
}
