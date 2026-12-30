package main

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"path/filepath"
	"regexp"
	"rock3c_lvgl_hmi/backend/editor/pinpad"
	"sync"
	"time"
)

type pinStore struct {
	sync.Mutex
	blocked  map[string]time.Time
	failures map[string]int
}

var digitsPIN = regexp.MustCompile("^[0-9]{4,12}$")

// Both backends must read existing PIN records without a migration.
const (
	pinN     = 32768
	pinR     = 8
	pinP     = 3
	pinBytes = 32
)

func derivePIN(pin, salt string) (string, error) {
	key, e := hex.DecodeString(salt)
	if e != nil {
		return "", e
	}
	input := []byte(pin)
	defer clear(input)
	hash, e := pinScrypt(input, key)
	if e != nil {
		return "", e
	}
	defer clear(hash)
	return hex.EncodeToString(hash), nil
}
func (g *gateway) pinFile(id string) string { return filepath.Join(g.data, "pins", id+".json") }
func (g *gateway) setPIN(w http.ResponseWriter, r *http.Request) {
	if !g.admin(r) {
		failure(w, 403, "需要管理员")
		return
	}
	var req struct {
		ID, PIN, Current string
		Remove           bool
	}
	if !decodeLimited(w, r, &req, 2048) {
		return
	}
	if !pinpad.ID.MatchString(req.ID) || !req.Remove && !digitsPIN.MatchString(req.PIN) {
		failure(w, 400, "ID 或 PIN 格式错误")
		return
	}
	g.loginWork.Lock()
	defer g.loginWork.Unlock()
	if !g.recordPasswordAttempt(time.Now()) {
		failure(w, 429, "请稍后重试")
		return
	}
	candidate, err := passwordHash(req.Current, g.account.Salt)
	if err != nil || subtle.ConstantTimeCompare([]byte(candidate), []byte(g.account.Hash)) != 1 {
		failure(w, 403, "管理员密码错误")
		return
	}
	s := &g.pins
	s.Lock()
	defer s.Unlock()
	var a account
	if !req.Remove {
		a.Salt = hex.EncodeToString(randomBytes(16))
		a.Hash, err = derivePIN(req.PIN, a.Salt)
	}
	if err != nil || writeJSON(g.pinFile(req.ID), a) != nil {
		failure(w, 500, "无法保存 PIN")
		return
	}
	delete(s.blocked, req.ID)
	delete(s.failures, req.ID)
	jsonResponse(w, 200, object{"ok": true})
}

// A bounded single verifier is shared by all pads and preview drafts.
// Hashing never holds the automation lock, IPC reader or an action slot.
func (g *gateway) verifyPIN(id, pin string, length int) bool {
	s := &g.pins
	if !pinpad.ID.MatchString(id) || !digitsPIN.MatchString(pin) || len(pin) != length || !s.TryLock() {
		return false
	}
	defer s.Unlock()
	if time.Now().Before(s.blocked[id]) {
		return false
	}
	var a account
	if readJSON(g.pinFile(id), &a) != nil || len(a.Hash) != 2*pinBytes || len(a.Salt) != 32 {
		return false
	}
	hash, err := derivePIN(pin, a.Salt)
	if err == nil && subtle.ConstantTimeCompare([]byte(hash), []byte(a.Hash)) == 1 {
		delete(s.failures, id)
		return true
	}
	if s.failures == nil {
		s.failures = map[string]int{}
		s.blocked = map[string]time.Time{}
	}
	s.failures[id]++
	if s.failures[id] >= 5 {
		s.blocked[id] = time.Now().Add(30 * time.Second)
		delete(s.failures, id)
	}
	return false
}
func (g *gateway) panelInput(b *panelActions, id, event string, seq uint32, label string) {
	a := &g.automation
	a.mu.Lock()
	defer a.mu.Unlock()
	g.mu.Lock()
	current := a.panel == b && g.panel.task == b.task && g.project.Revision == b.project.Revision
	g.mu.Unlock()
	if current && b.project.Actions[id].Events[event] != nil {
		_ = g.triggerButtonLocked(b.runtime, b.project, id, event, 0, seq, label, nil)
	}
}
func (g *gateway) panelPIN(b *panelActions, id string, handle, seq uint32, pin string) {
	w := b.project.Actions[id]
	if w.PIN == "" || w.Input == nil {
		return
	}
	go func() {
		event, op := "error", actionPINResult
		if g.verifyPIN(w.PIN, pin, w.Input.Limit) {
			event = "success"
			op++
		}
		// Renderer accepts only the still-visible challenge with the matching sequence.
		if b.request(context.Background(), op, handle, seq) == nil {
			g.panelInput(b, id, event, seq, "")
		}
	}()
}
