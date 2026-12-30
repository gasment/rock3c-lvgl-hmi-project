package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func sampleHistoryRecord(n int) historyRecord {
	return historyRecord{
		State: fmt.Sprintf("%064x", n), Attributes: strings.Repeat("a", 64),
		entityTimes: entityTimes{Changed: "2026-12-15T12:34:56.123+08:00", Updated: "2026-12-15T12:34:57+08:00"},
	}
}

func readHistoryFile(t *testing.T, file string) map[string]historyRecord {
	t.Helper()
	var doc historyFile
	if err := readJSON(file, &doc); err != nil || doc.Version != 1 {
		t.Fatalf("read v1 history: %v, version %v", err, doc.Version)
	}
	return doc.Entities
}

func TestHistoryStoreSeparateBatches(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := openHistoryStore(dir)
		defer s.close()
		a, b := sampleHistoryRecord(1), sampleHistoryRecord(2)
		s.put("panel.slow", a, false)
		s.put("panel.fast", a, true)
		time.Sleep(time.Second)
		s.put("panel.slow", b, false)
		s.put("panel.fast", b, true)
		synctest.Wait()
		if _, err := os.Stat(s.file); !os.IsNotExist(err) {
			t.Fatal("unexpected write before batch deadline")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		records := readHistoryFile(t, s.file)
		if len(records) != 1 || records["panel.fast"] != b {
			t.Fatalf("fast batch: %+v", records)
		}
		info, err := os.Stat(s.file)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("expected private history file: %v, %v", info, err)
		}
		s.put("panel.fast", b, true)
		time.Sleep(297 * time.Second)
		synctest.Wait()
		if after, err := os.Stat(s.file); err != nil || !os.SameFile(info, after) {
			t.Fatal("identical fast batch rewrote file or slow batch flushed early")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if got := readHistoryFile(t, s.file); len(got) != 2 || got["panel.slow"] != b {
			t.Fatalf("missing slow batch: %+v", got)
		}
		s.put("panel.fast", a, false)
		s.put("panel.fast", historyRecord{}, true)
		s.put("panel.slow", a, false)
		if err := s.close(); err != nil {
			t.Fatal(err)
		}
		reopened := openHistoryStore(dir)
		defer reopened.close()
		if len(reopened.loaded) != 1 || reopened.loaded["panel.slow"] != a {
			t.Fatalf("incorrect shutdown checkpoint: %+v", reopened.loaded)
		}
	})
}

func TestHistoryStoreLoad(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "entity_history.json")
	a, b, c := sampleHistoryRecord(1), sampleHistoryRecord(2), sampleHistoryRecord(3)
	b.Attributes = "unknown"
	c.Updated = "2000-01-01T00:00:00Z"
	if err := writeJSON(file, object{"version": 1, "entities": object{
		"panel.ok": a, "sensor.remote": a, "panel.bad": b, "panel.out_of_order": c, "panel.invalid": false,
	}}); err != nil {
		t.Fatal(err)
	}
	s := openHistoryStore(dir)
	if err := s.close(); err != nil || !maps.Equal(s.loaded, map[string]historyRecord{"panel.ok": a}) {
		t.Fatalf("failed to isolate bad entries: %+v, %v", s.loaded, err)
	}
	if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	s = openHistoryStore(dir)
	s.put("panel.ok", a, false)
	if err := s.close(); err != nil || readHistoryFile(t, file)["panel.ok"] != a {
		t.Fatalf("replacing corrupt checkpoint: %v", err)
	}
	const future = `{"version":2,"entities":["future"]}`
	if err := os.WriteFile(file, []byte(future), 0600); err != nil {
		t.Fatal(err)
	}
	s = openHistoryStore(dir)
	s.put("panel.ok", a, false)
	if err := s.close(); err == nil {
		t.Fatal("unsupported version not reported")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != future {
		t.Fatalf("newer schema overwritten: %q, %v", got, err)
	}
}

func TestHistoryStoreRetries(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := openHistoryStore(dir)
		defer s.close()
		if err := os.Mkdir(s.file, 0700); err != nil {
			t.Fatal(err)
		}
		s.put("panel.a", sampleHistoryRecord(1), true)
		s.put("panel.b", sampleHistoryRecord(2), true)
		time.Sleep(historyFastDelay)
		synctest.Wait()
		if err := os.Remove(s.file); err != nil {
			t.Fatal(err)
		}
		s.put("panel.b", sampleHistoryRecord(3), true)
		time.Sleep(historyRetryDelay)
		synctest.Wait()
		if got := readHistoryFile(t, s.file); got["panel.a"] != sampleHistoryRecord(1) || got["panel.b"] != sampleHistoryRecord(3) {
			t.Fatalf("bad retry: %+v", got)
		}
	})
}

func TestHistoryStoreConcurrent(t *testing.T) {
	s := openHistoryStore(t.TempDir())
	var group sync.WaitGroup
	for i := range 16 {
		group.Go(func() {
			id := fmt.Sprintf("panel.test_%d", i)
			for n := range 50 {
				s.put(id, sampleHistoryRecord(n), n%2 == 0)
			}
		})
	}
	group.Wait()
	for range 3 {
		group.Go(func() {
			if err := s.close(); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	got := readHistoryFile(t, s.file)
	if len(got) != 16 {
		t.Fatalf("expected 16, got %d", len(got))
	}
	for id, rec := range got {
		if rec != sampleHistoryRecord(49) {
			t.Fatalf("stale record for %s", id)
		}
	}
}

func TestHistoryStoreCloseFailure(t *testing.T) {
	dir := t.TempDir()
	s := openHistoryStore(dir)
	if err := os.Mkdir(s.file, 0700); err != nil {
		t.Fatal(err)
	}
	s.put("panel.test", sampleHistoryRecord(1), false)
	if err := s.close(); err == nil {
		t.Fatal("missing final flush failure")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("failed rename left temporary files: %v, %v", entries, err)
	}
}
