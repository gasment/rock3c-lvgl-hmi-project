package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
)

var errActionStop = errors.New("动作链正常结束")

func (x *actionExecution) runFlow(step automationStep) error {
	f := step.flow
	// latest coalesces ordinary lists. Only interrupt an old run if it
	// reaches a loop or a wait, including one nested in a selected branch.
	if step.action == "while" || step.action == "repeat" || step.action == "wait-until" {
		a := &x.g.automation
		a.mu.Lock()
		outer, stale := x.job.inLoopOrWait, x.job.superseded
		x.job.inLoopOrWait = true
		a.mu.Unlock()
		defer func() { a.mu.Lock(); x.job.inLoopOrWait = outer; a.mu.Unlock() }()
		if stale {
			return context.Canceled
		}
	}
	switch step.action {
	case "stop":
		return errActionStop
	case "condition", "if":
		ok, err := x.matches(f.condition, x.observeFlow(f))
		if err != nil {
			return err
		}
		if ok {
			return x.runSteps(f.body)
		}
		if step.action == "condition" {
			return errActionStop
		}
		return x.runSteps(f.fallback)
	case "choose":
		o := x.observeFlow(f)
		for _, branch := range f.branches {
			ok, err := x.matches(branch.test, o)
			if err != nil {
				return err
			}
			if ok {
				return x.runSteps(branch.steps)
			}
		}
		return x.runSteps(f.fallback)
	case "repeat", "while":
		// The compiler requires a nonempty body. Each iteration consumes the
		// parent's finite execution budget, including nested control nodes.
		for i := 0; f.condition != nil || i < f.count; i++ {
			if err := x.ctx.Err(); err != nil {
				return err
			}
			if f.condition != nil {
				x.job.Action = step.action
				ok, err := x.matches(f.condition, x.observeFlow(f))
				if err != nil || !ok {
					return err
				}
			}
			if err := x.runSteps(f.body); err != nil {
				return err
			}
		}
		return nil
	case "wait-until":
		err := x.waitUntil(f)
		if x.ctx.Err() != nil {
			return x.ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) && f.fallback != nil {
			return x.runSteps(f.fallback)
		}
		return err
	}
	return fmt.Errorf("未知控制动作 %s", step.action)
}

func (x *actionExecution) observeFlow(f *actionFlow) *actionObservation {
	return x.observe(f.actionReads)
}

func (x *actionExecution) matches(c *actionCondition, o *actionObservation) (bool, error) {
	x.snapshotReady = false
	x.checking = o
	defer func() { x.checking = nil; x.snapshotReady = false }()
	if o.entities == nil {
		o.entities = map[string]bool{}
		o.css = map[string]bool{}
	}
	return x.testCondition(c)
}

func (x *actionExecution) testCondition(c *actionCondition) (bool, error) {
	if err := x.ctx.Err(); err != nil {
		return false, err
	}
	o := x.checking
	switch c.op {
	case "bool":
		return c.expected.(bool), nil
	case "variable":
		o.css[c.id] = true
		value, ok := o.snapshot.CSS[c.id]
		return (!ok && c.expected == nil) || (ok && value == c.expected), nil
	case "entity":
		o.entities[c.id] = true
		e := o.entity(c.id)
		value := e.State
		if c.attribute != "" {
			value = actionAttribute(e.Attributes, c.attribute)
		}
		switch value.(type) {
		case int, int32, int64, uint, uint32, uint64, float32, float64:
			switch c.expected.(type) {
			case int, int64, float64:
				return fmt.Sprint(value) == fmt.Sprint(c.expected), nil
			}
		}
		return reflect.DeepEqual(value, c.expected), nil
	case "template":
		o.entities[themeCurrentEntity] = true
		result, err := x.evalJS(c.code, false)
		if err != nil {
			return false, err
		}
		b, ok := result.(bool)
		if !ok {
			return false, errors.New("条件模板必须返回布尔值")
		}
		return b, nil
	case "not":
		b, err := x.testCondition(c.children[0])
		return !b, err
	case "and", "or":
		match := c.op == "or"
		for _, child := range c.children {
			ok, err := x.testCondition(child)
			if err != nil || ok == match {
				return ok, err
			}
		}
		return !match, nil
	}
	return false, errors.New("未知条件")
}

// Register before observing so changes between the test and the select
// cannot be lost. Global and session notifications share a buffered channel.
func (x *actionExecution) waitUntil(f *actionFlow) error {
	g, rt := x.g, x.rt
	wake := make(chan struct{}, 1)
	g.mu.Lock()
	if rt.waiters == nil {
		rt.waiters = map[chan struct{}]struct{}{}
	}
	rt.waiters[wake] = struct{}{}
	if g.listeners == nil {
		g.listeners = map[chan struct{}]struct{}{}
	}
	g.listeners[wake] = struct{}{}
	g.mu.Unlock()
	defer func() { g.mu.Lock(); delete(rt.waiters, wake); delete(g.listeners, wake); g.mu.Unlock() }()
	ctx := x.ctx
	if f.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, f.timeout)
		defer cancel()
	}
	var prev *actionObservation
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		next := x.observeFlow(f)
		if prev == nil || prev.changed(next) {
			ok, err := x.matches(f.condition, next)
			if err != nil {
				return err
			}
			if ok {
				return ctx.Err()
			}
			prev = next
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
	}
}

func (o *actionObservation) changed(next *actionObservation) bool {
	a, b := o.snapshot, next.snapshot
	if o.keys && o.count() != next.count() {
		return true
	}
	for id := range o.entities {
		if id == themeCurrentEntity && o.theme != next.theme {
			return true
		}
		if !reflect.DeepEqual(o.entity(id), next.entity(id)) {
			return true
		}
	}
	for id := range o.css {
		old, had := a.CSS[id]
		val, has := b.CSS[id]
		if had != has || old != val {
			return true
		}
	}
	return false
}

// Caller holds gateway.mu.
func (rt *automationRuntime) notifyWaiters() {
	for wake := range rt.waiters {
		signalUpdate(wake)
	}
}
