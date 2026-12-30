package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	da "rock3c_lvgl_hmi/backend/deviceassistant"
	"rock3c_lvgl_hmi/backend/deviceassistant/encoder"
)

type assistantStep struct {
	Name   string  `json:"name"`
	MS     float64 `json:"ms"`
	Detail string  `json:"detail"`
}

type assistantTarget struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

type assistantResult struct {
	readback   any
	mode       string
	resumed    bool
	Targets    []assistantTarget `json:"targets,omitempty"`
	Request    uint64            `json:"request_id"`
	At         time.Time         `json:"at"`
	Source     string            `json:"source"`
	Text       string            `json:"text"`
	Status     string            `json:"status"`
	Message    string            `json:"message"`
	ID         string            `json:"id"`
	Intent     string            `json:"intent"`
	Service    string            `json:"service"`
	Data       object            `json:"data,omitempty"`
	Candidates []da.Candidate    `json:"candidates,omitempty"`
	Steps      []assistantStep   `json:"steps,omitempty"`
	Token      string            `json:"token,omitempty"`
}

func (r *assistantResult) step(name, detail string, start time.Time) {
	r.Steps = append(r.Steps, assistantStep{name, float64(time.Since(start).Microseconds()) / 1000, detail})
}

func (r *assistantResult) finish(status, message string) {
	r.Status, r.Message = status, message
}

type assistantJob struct {
	owner, text, confirm string
	debug, cancel        bool
	seq, revision        uint64
	ctx                  context.Context
	reply                chan assistantResult
}

type deviceAssistant struct {
	apply                  sync.Mutex
	mu                     sync.Mutex
	ctx, epoch             context.Context
	stop                   context.CancelFunc
	cfg                    assistantSettings
	engine, warning, owner string
	indexed                int
	busy                   bool
	last                   assistantResult
	expires                time.Time
	seq, revision          uint64
	jobs                   chan assistantJob
	wake                   chan struct{}
	listeners              map[chan entity]struct{}
	// Guarded by gateway.mu only. Snapshot readers never wait on inference.
	input, output entity
}

func (g *gateway) initAssistant(ctx context.Context) {
	a := &g.assistant
	a.ctx = ctx
	a.jobs = make(chan assistantJob, 16)
	a.wake = make(chan struct{}, 1)
	var cfg assistantSettings
	warning := ""
	if optionalJSON(filepath.Join(g.data, assistantFile), &cfg) != nil || cfg.validate() != nil {
		cfg = assistantSettings{Devices: []assistantGrant{}, Blocked: []string{}}
		warning = "控制助手配置无效，已停用，请重新配置"
	}
	g.replaceAssistant(cfg, warning)
	go (&assistantWorker{g: g, index: da.NewIndex()}).run()
}

// Called at initialization or under apply. A saved grant set cancels work
// from the previous generation, including any queued confirmation.
func (g *gateway) replaceAssistant(cfg assistantSettings, warning string) {
	a := &g.assistant
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stop != nil {
		a.stop()
	}
	a.epoch, a.stop = context.WithCancel(a.ctx)
	a.revision++
	a.cfg, a.warning, a.engine, a.indexed = cfg, warning, "off", 0
	a.owner, a.expires = "", time.Time{}
	a.last = assistantResult{}
	status := "disabled"
	if cfg.Enabled {
		a.engine = "loading"
		status = "ready"
	}
	g.mu.Lock()
	a.input = entity{"", object{"enabled": cfg.Enabled}}
	a.output = entity{"", object{"status": status, "request_id": a.seq}}
	g.sendAssistantLocked()
	g.mu.Unlock()
	a.refresh()
}

func (a *deviceAssistant) refresh() { signalUpdate(a.wake) }

func (g *gateway) addAssistantEntitiesLocked(out map[string]entity, id string) {
	if id == "" || id == assistantInput {
		out[assistantInput] = g.assistant.input
	}
	if id == "" || id == assistantOutput {
		out[assistantOutput] = g.assistant.output
	}
	if id == "" || id == "panel.ai_assistant" {
		out["panel.ai_assistant"] = entity{"", object{"status": "disabled", "messages": []any{}, "count": 0, "has_message": false}}
	}
}

func (g *gateway) assistantWrite(ctx context.Context, action string, data object) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	value, ok := data["value"].(string)
	if action != "text.set_value" || !ok {
		return errors.New("请使用 text.set_value 写入指令字符串")
	}
	return g.assistantSubmit("entity", value)
}

func (g *gateway) assistantSubmit(owner, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if !validAssistantText(text, assistantMaxText) {
		return errors.New("请输入 1～128 个字符的单行指令")
	}
	return g.enqueueAssistant(assistantJob{owner: owner, text: text})
}

// Commands are events, not state transitions. Never coalesce equal input.
// Only indexing invalidations use the separate, coalescing wake channel.
func (g *gateway) enqueueAssistant(j assistantJob) error {
	a := &g.assistant
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.cfg.Enabled || a.ctx.Err() != nil {
		return errors.New("请先启用控制助手")
	}
	j.seq, j.revision = a.seq+1, a.revision
	if j.ctx == nil {
		j.ctx = a.epoch
	}
	select {
	case a.jobs <- j:
		a.seq = j.seq
		return nil
	default:
		return errors.New("控制助手繁忙，请稍后重试")
	}
}

// A single consumer owns the RKNN context, index and one outstanding write.
// It never blocks the native socket, HA state reader or a UI action slot.
type assistantWorker struct {
	g        *gateway
	revision uint64
	index    *da.Index
	model    *encoder.Encoder
	modelDir string
	location da.Location
	devices  map[string]assistantDevice
	grants   map[string]assistantGrant
	excluded da.Exclusions
	pending  *assistantPending
}

func (w *assistantWorker) closeModel() {
	if w.model != nil {
		w.model.Close()
		w.model = nil
	}
	w.index = da.NewIndex()
	w.index.Location = w.location
}

func (w *assistantWorker) embedder() da.Embedder {
	if w.model == nil {
		return nil
	}
	return w.model
}

func (w *assistantWorker) update() {
	g, a := w.g, &w.g.assistant
	a.mu.Lock()
	cfg, rev, ctx := a.cfg, a.revision, a.epoch
	a.mu.Unlock()
	if rev != w.revision {
		w.pending = nil
	}
	if !cfg.Enabled {
		w.closeModel()
		w.devices, w.grants, w.excluded = nil, nil, nil
		w.revision = rev
		return
	}
	filter := cfg.Devices
	// Also reserve the names of excluded devices, even if they never had
	// a grant. Only approved labels enter the model.
	if len(cfg.Blocked) > 0 {
		filter = nil
	}
	rows, warning := g.assistantCatalog(ctx, false, filter)
	if ctx.Err() != nil {
		return
	}
	list, grants := assistantDevices(rows, cfg)
	w.location = cfg.Location
	w.index.Location = w.location
	if !cfg.NPU || len(list) == 0 {
		w.closeModel()
	} else if w.model == nil {
		var err error
		w.model, err = encoder.Open(w.modelDir)
		if err != nil {
			warning = strings.TrimSpace(warning + " 语义模型不可用，已使用名称匹配。" + err.Error())
		}
	}
	if err := w.index.Update(ctx, list, w.embedder()); err != nil {
		if ctx.Err() != nil {
			return
		}
		w.closeModel()
		if err := w.index.Update(ctx, list, nil); err != nil {
			return
		}
		warning = "语义索引创建失败，已使用名称匹配"
	}
	w.devices = make(map[string]assistantDevice, len(list))
	w.excluded = da.Exclusions{}
	for _, d := range cfg.Devices {
		if cfg.denied(d.ID) {
			for _, alias := range d.Aliases {
				w.excluded.Add("", alias)
			}
		}
	}
	for _, row := range rows {
		if _, ok := grants[row.ID]; ok {
			w.devices[row.ID] = row
		} else if cfg.denied(row.ID) {
			w.excluded.Add(row.Area, row.Name)
			w.excluded.Add("", row.ID)
		}
	}
	w.revision, w.grants = rev, grants
	a.mu.Lock()
	defer a.mu.Unlock()
	if rev == a.revision {
		a.indexed, a.warning, a.engine = len(list), warning, "exact"
		if w.model != nil {
			a.engine = "npu"
		}
	}
}

func (w *assistantWorker) run() {
	defer w.closeModel()
	a := &w.g.assistant
	var expiry <-chan time.Time
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.wake:
			w.update()
		case <-expiry:
			w.expire()
		case j := <-a.jobs:
			select {
			case <-a.wake:
				w.update()
			default:
			}
			if j.revision > w.revision {
				w.update()
			}
			result := w.handle(j)
			if j.reply != nil {
				j.reply <- result
			}
		}
		expiry = nil
		if w.pending != nil {
			expiry = time.After(time.Until(w.pending.until))
		}
	}
}

func (w *assistantWorker) expire() {
	a := &w.g.assistant
	if w.pending == nil || time.Now().Before(w.pending.until) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if w.revision == a.revision && a.last.Request == w.pending.request {
		r := a.last
		r.Token = ""
		r.finish("expired", "确认已过期，未执行")
		w.publishLocked(r, "")
	}
	w.pending = nil
}

func (w *assistantWorker) publishLocked(r assistantResult, owner string) {
	g, a := w.g, &w.g.assistant
	a.last, a.owner, a.expires = r, owner, time.Time{}
	if w.pending != nil && r.Status == "confirm" {
		a.expires = w.pending.until
	}
	feedback := w.feedback(r)
	g.mu.Lock()
	a.input = entity{"", object{"enabled": true, "request_id": r.Request}}
	a.output = feedback
	g.sendAssistantLocked()
	g.mu.Unlock()
}

// Caller holds assistant.mu and gateway.mu. Never wait on the network.
func (g *gateway) sendAssistantLocked() {
	a := &g.assistant
	g.publishLocalLocked(nil, assistantInput, assistantOutput)
	for ch := range a.listeners {
		select {
		case ch <- a.output:
		default:
			// A stalled reader should still converge to the latest state.
			select {
			case <-ch:
			default:
			}
			ch <- a.output
		}
	}
}

func (w *assistantWorker) handle(j assistantJob) assistantResult {
	g, a := w.g, &w.g.assistant
	source, _, _ := strings.Cut(j.owner, ":")
	r := assistantResult{Request: j.seq, Source: source, At: time.Now(), Text: j.text}
	a.mu.Lock()
	if j.revision != a.revision || j.revision != w.revision || j.ctx.Err() != nil {
		a.mu.Unlock()
		r.finish("cancelled", "配置或会话已变更，请重试")
		return r
	}
	a.busy = true
	epoch := a.epoch
	if !j.debug && j.text != "" && !strings.HasPrefix(j.text, "确认") {
		g.mu.Lock()
		a.input = entity{j.text, object{"enabled": true, "request_id": j.seq}}
		g.publishLocalLocked(nil, assistantInput)
		g.mu.Unlock()
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(epoch, 12*time.Second)
	stop := context.AfterFunc(j.ctx, cancel)
	w.process(ctx, j, &r)
	stop()
	cancel()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.busy = false
	if j.revision != a.revision {
		r.Token = ""
		r.finish("cancelled", "配置已变更，请重试")
	} else if !j.debug && !(j.confirm != "" && r.Status == "rejected" && w.pending != nil) {
		w.publishLocked(r, j.owner)
	}
	return r
}

func (w *assistantWorker) process(ctx context.Context, j assistantJob, r *assistantResult) {
	if !j.debug && j.confirm != "" {
		w.confirm(ctx, j, r)
		return
	}
	if j.text == "取消" || strings.HasPrefix(j.text, "确认") {
		r.finish("rejected", "仅网页调试支持通过确认按钮确认或取消操作")
		return
	}
	if !j.debug {
		w.pending = nil
	}
	start := time.Now()
	if w.excluded.Matches(j.text) {
		r.finish("rejected", "目标在控制助手黑名单中，已拦截")
		return
	}
	result, err := w.index.Resolve(j.text, w.embedder())
	if err != nil {
		w.closeModel()
		a := &w.g.assistant
		a.mu.Lock()
		if a.revision == j.revision {
			a.engine = "exact"
			a.warning = "语义推理失败，已切换为名称匹配，请检查 NPU 并重新保存配置"
		}
		a.mu.Unlock()
		list := make([]da.Device, 0, len(w.devices))
		for _, d := range w.devices {
			list = append(list, d.matchDevice(w.grants[d.ID]))
		}
		if w.index.Update(ctx, list, nil) != nil {
			r.finish("error", "无法建立设备索引")
			return
		}
		result, _ = w.index.Resolve(j.text, nil)
	}
	r.ID, r.Intent, r.Candidates = result.ID, result.Intent, result.Candidates
	method := "名称与类别匹配"
	if result.Semantic {
		method = "NPU 语义检索"
	}
	if result.Detail != "" {
		method += " · " + result.Detail
	}
	r.step("本地解析", method, start)
	if result.Intent == "query" && (result.ID != "" || len(result.IDs) > 0) {
		ids := result.IDs
		if len(ids) == 0 {
			ids = []string{result.ID}
		}
		w.readTargets(ctx, r, ids)
		return
	}
	if result.ID == "" {
		r.finish("rejected", result.Reason)
		return
	}
	start = time.Now()
	if _, ok := w.grants[r.ID]; !ok || ctx.Err() != nil {
		r.finish("rejected", "目标未授权或配置已变更")
		return
	}
	d := w.devices[r.ID]
	parentID := ""
	if result.Intent == "set_fan_percentage" {
		parentID = d.ID
		speed, err := w.speedControl(d)
		if err != nil {
			r.finish("rejected", err.Error())
			return
		}
		d, r.ID = speed, speed.ID
		r.step("同设备风速实体", parentID+" → "+d.ID, start)
	}
	v, ok := w.g.assistantValue(d.ID)
	if !ok {
		r.finish("rejected", d.Name+"当前不可用")
		return
	}
	plan, err := assistantPlanFor(d, w.grants[d.ID], v, result.Intent, result.Value, result.Mode)
	if err != nil {
		r.finish("rejected", err.Error())
		return
	}
	plan.parentID = parentID
	r.Service, r.Data = plan.service, plan.data
	r.step("校验权限与参数", plan.description, start)
	if j.debug {
		r.finish("simulated", "模拟通过，未执行。"+plan.description)
		return
	}
	w.dispatch(ctx, j, r, d, plan)
}

// Keep every authorized result in targets and a bounded summary for Web diagnostics.
func (w *assistantWorker) readTargets(ctx context.Context, r *assistantResult, ids []string) {
	start := time.Now()
	targets := make([]assistantTarget, 0, len(ids))
	var messages []string
	online := 0
	for _, id := range ids {
		d, exists := w.devices[id]
		if _, allowed := w.grants[id]; !allowed || !exists || ctx.Err() != nil {
			r.finish("rejected", "目标未授权或配置已变更")
			return
		}
		name := assistantName(d)
		if strings.HasPrefix(id, "panel.input_gpio") {
			name = strings.TrimSuffix(strings.TrimSuffix(name, "-反馈"), "·反馈")
		}
		state := "不可用"
		if v, ok := w.g.assistantValue(id); ok {
			state = assistantState(d, v)
			if len(ids) == 1 {
				r.readback = v.State
			}
			online++
		}
		targets = append(targets, assistantTarget{id, name, state})
		if len(messages) < 6 {
			switch state {
			case "开启", "关闭":
				messages = append(messages, name+"已"+state)
			case "不可用":
				messages = append(messages, name+"当前不可用")
			default:
				messages = append(messages, name+"当前为"+state)
			}
		}
	}
	r.Targets = targets
	if len(ids) > len(messages) {
		messages = append(messages, fmt.Sprintf("另有 %d 台，详见查询结果", len(ids)-len(messages)))
	}
	r.step("读取状态", fmt.Sprintf("共 %d 台，可用 %d 台", len(ids), online), start)
	status := "ok"
	if online == 0 {
		status = "rejected"
	}
	r.finish(status, strings.Join(messages, "，"))
}
