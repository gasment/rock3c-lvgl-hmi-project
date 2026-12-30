package main

import (
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Persist fingerprints only. Entity values and attributes can contain private data.
type historyRecord struct {
	State      string `json:"state"`
	Attributes string `json:"attributes"`
	entityTimes
}

type historyFile struct {
	Version  int                      `json:"version"`
	Entities map[string]historyRecord `json:"entities"`
}

const (
	historyVersion    = 1
	historyFastDelay  = 2 * time.Second
	historySlowDelay  = 5 * time.Minute
	historyRetryDelay = 10 * time.Second
)

var historyID = regexp.MustCompile(`^panel\.[A-Za-z0-9_-]+$`)
var historyDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (r historyRecord) valid() bool {
	changed, err := time.Parse(time.RFC3339Nano, r.Changed)
	if err != nil || changed.IsZero() {
		return false
	}
	updated, err := time.Parse(time.RFC3339Nano, r.Updated)
	return err == nil && !updated.Before(changed) && historyDigest.MatchString(r.State) && historyDigest.MatchString(r.Attributes)
}

type historyBatch struct {
	due     time.Time
	records map[string]historyRecord
}

type historyStore struct {
	file       string
	loaded     map[string]historyRecord // startup snapshot, never used by the writer
	wake, done chan struct{}
	mu         sync.Mutex
	fast, slow historyBatch
	closing    bool
	err        error // read after done
}

func openHistoryStore(dir string) *historyStore {
	s := &historyStore{
		file:   filepath.Join(dir, "entity_history.json"),
		loaded: make(map[string]historyRecord),
		wake:   make(chan struct{}, 1), done: make(chan struct{}),
	}
	if err := s.load(); err != nil {
		// Never overwrite a newer schema or a file we couldn't read.
		log.Printf("entity history persistence disabled: %v", err)
		s.err, s.closing = err, true
		close(s.done)
		return s
	}
	go s.run(maps.Clone(s.loaded))
	return s
}

func (s *historyStore) load() error {
	data, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc struct {
		Version  json.RawMessage `json:"version"`
		Entities json.RawMessage `json:"entities"`
	}
	if json.Unmarshal(data, &doc) != nil || len(doc.Version) == 0 {
		log.Print("ignoring malformed entity history")
		return nil
	}
	var version int
	if json.Unmarshal(doc.Version, &version) != nil || version != historyVersion {
		return errors.New("unsupported entity history version")
	}
	var records map[string]json.RawMessage
	if json.Unmarshal(doc.Entities, &records) != nil {
		log.Print("ignoring malformed entity history entries")
		return nil
	}
	for id, raw := range records {
		var rec historyRecord
		if historyID.MatchString(id) && json.Unmarshal(raw, &rec) == nil && rec.valid() {
			s.loaded[id] = rec
		}
	}
	return nil
}

// Deadlines are set by the first change in each batch. Frequent sensor samples
// neither postpone their own checkpoint nor hitch a ride on unrelated fast writes.
func (s *historyStore) put(id string, rec historyRecord, fast bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return
	}
	b, delay := &s.slow, historySlowDelay
	_, pendingFast := s.fast.records[id]
	if fast || pendingFast {
		delete(s.slow.records, id)
		b, delay = &s.fast, historyFastDelay
	}
	if b.records == nil {
		b.records = make(map[string]historyRecord)
		b.due = time.Now().Add(delay)
		signalUpdate(s.wake)
	}
	b.records[id] = rec
}

func (s *historyStore) close() error {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	signalUpdate(s.wake)
	<-s.done
	return s.err
}

// Only the writer touches the working snapshot. It survives failed writes and
// is merged with later updates before retrying, never requeuing stale values.
func (s *historyStore) run(saved map[string]historyRecord) {
	defer close(s.done)
	current := maps.Clone(saved)
	var retry time.Time
	for {
		s.mu.Lock()
		closing, now := s.closing, time.Now()
		next := retry
		flush := !retry.IsZero() && !retry.After(now)
		for _, b := range []*historyBatch{&s.fast, &s.slow} {
			if b.records == nil {
				continue
			}
			if !closing && b.due.After(now) {
				if next.IsZero() || b.due.Before(next) {
					next = b.due
				}
				continue
			}
			for id, rec := range b.records {
				if rec == (historyRecord{}) {
					delete(current, id)
				} else {
					current[id] = rec
				}
			}
			*b = historyBatch{}
			flush = true
		}
		s.mu.Unlock()
		if closing || (flush && !retry.After(now)) {
			retry = time.Time{}
			if !maps.Equal(current, saved) {
				if err := writeJSON(s.file, historyFile{Version: historyVersion, Entities: current}); err != nil {
					if closing {
						s.err = err
						return
					}
					log.Printf("entity history write failed, retrying: %v", err)
					retry = time.Now().Add(historyRetryDelay)
				} else {
					saved = maps.Clone(current)
				}
			}
			if closing {
				return
			}
			continue
		}
		var timer <-chan time.Time
		if !next.IsZero() {
			timer = time.After(time.Until(next))
		}
		select {
		case <-s.wake:
		case <-timer:
		}
	}
}
