package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestChangedSince(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-2 * time.Hour)
	mk := func(rel string, mt time.Time) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	mk("src/a.ts", old)
	mk("node_modules/pkg/index.js", time.Now())  // pruned: never counts
	mk("README.md", time.Now().Add(5*time.Hour)) // future mtime: ignored
	mk("data/metrics.db-wal", time.Now())        // SQLite WAL: excluded by the filter
	_ = os.Chtimes(filepath.Join(root, "data"), old, old)
	// Directory mtimes were bumped by the writes above; push them back.
	for _, d := range []string{"src", "node_modules/pkg", "node_modules", "."} {
		_ = os.Chtimes(filepath.Join(root, d), old, old)
	}
	since := time.Now().Add(-time.Hour)
	if changedSince(root, since, time.Now()) {
		t.Fatal("pruned and future-dated files must not count as pending")
	}
	mk("src/b.ts", time.Now())
	if !changedSince(root, since, time.Now()) {
		t.Fatal("a new file after the stamp must count as pending")
	}
}

func TestFolderSyncInfoAndLoopState(t *testing.T) {
	cache := t.TempDir()
	root := t.TempDir()
	t.Setenv("SYNC_STAMPS", filepath.Join(cache, "stamps"))
	t.Setenv("SYNC_STATE", filepath.Join(cache, "state"))
	if err := os.MkdirAll(filepath.Join(root, "otras apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, known := folderSyncInfo(root, "otras apps"); known {
		t.Fatal("no stamp yet: pending state must be unknown")
	}
	_ = os.MkdirAll(stampsDir(), 0o755)
	if err := os.WriteFile(stampPath("otras apps"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(stampPath("otras apps")) != "otras_apps" {
		t.Fatal("spaces must map to underscores like the loop script")
	}
	last, _, known := folderSyncInfo(root, "otras apps")
	if !known || last == 0 {
		t.Fatal("stamp must be read")
	}
	os.WriteFile(loopStatePath(), []byte(`{"phase":"idle","nextFull":1,"tick":60,"updated":`+
		strconv.FormatInt(time.Now().Unix(), 10)+`}`), 0o644)
	if s := readLoopState(); s == nil || !s.Alive {
		t.Fatalf("fresh idle state must be alive: %+v", s)
	}
	os.WriteFile(loopStatePath(), []byte(`{"phase":"idle","tick":60,"updated":1}`), 0o644)
	if s := readLoopState(); s == nil || s.Alive {
		t.Fatalf("old idle state must not be alive: %+v", s)
	}
}
