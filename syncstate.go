package main

// syncstate.go — what byte totals cannot show.
//
// The size cache compares local vs remote bytes per folder. That misses edits
// that barely change a folder's size (24 edited files in a 1.9 GB folder still
// round to 100%) and it is only as fresh as its last measurement. The sync loop
// (drive-sync-loop.sh) leaves two cheap, exact signals that fill the gap:
//
//   - a stamp per folder (SYNC_STAMPS/<folder>, spaces as "_") whose mtime is
//     the START of the last successful pass of that folder. Anything in the
//     local tree newer than the stamp has not reached the remote yet.
//   - a state file (SYNC_STATE) with the loop phase and the next full cycle.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type loopState struct {
	Phase    string `json:"phase"`    // idle | full | changes
	NextFull int64  `json:"nextFull"` // epoch of the next full cycle
	Tick     int    `json:"tick"`     // seconds between change scans
	Updated  int64  `json:"updated"`
	Alive    bool   `json:"alive"`
}

func stampsDir() string {
	return envOr("SYNC_STAMPS", filepath.Join(home(), ".cache", "rclone-sync-stamps"))
}

func loopStatePath() string {
	return envOr("SYNC_STATE", filepath.Join(home(), ".cache", "rclone-sync-loop.state"))
}

func stampPath(folder string) string {
	return filepath.Join(stampsDir(), strings.ReplaceAll(folder, " ", "_"))
}

// Directories drive-ignore.txt excludes whole: their churn never reaches the
// remote, so walking them would only produce false "pending" flags (and the
// unreadable trading.db would error). Mirrors PRUNE in drive-sync-loop.sh.
var prunedDirs = map[string]bool{
	"node_modules": true, ".git": true, "target": true, "target_local": true,
	"target-mac": true, "target-win": true, "build": true, ".dart_tool": true,
	"dist": true, ".next": true, ".turbo": true, ".cache": true, ".astro": true,
	"__pycache__": true, ".wrangler": true, "site-packages": true, "trading.db": true,
}

// Files the filter excludes that change constantly (SQLite WAL/SHM, logs,
// DBs). Mirrors SKIP_FILES in drive-sync-loop.sh.
var skippedFiles = []string{"*-wal", "*-shm", "*-journal", "*.db", "*.log", "*.tmp", "*.swp", "*~"}

func isPruned(name string) bool {
	return prunedDirs[name] || strings.HasPrefix(name, ".venv")
}

func isSkippedFile(name string) bool {
	for _, g := range skippedFiles {
		if ok, _ := filepath.Match(g, name); ok {
			return true
		}
	}
	return false
}

var errFound = errors.New("found")

// changedSince reports whether anything under root (files or directories, so
// deletions count through the parent's mtime) was modified after since and not
// after now. Future-dated files are ignored: one bad mtime from an archive
// would otherwise flag the folder forever.
func changedSince(root string, since, now time.Time) bool {
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() && p != root && isPruned(d.Name()) {
			return fs.SkipDir
		}
		if !d.IsDir() && isSkippedFile(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if mt := info.ModTime(); mt.After(since) && !mt.After(now) {
			return errFound
		}
		return nil
	})
	return errors.Is(err, errFound)
}

type pendingEntry struct {
	stamp   time.Time
	pending bool
}

var (
	pendingMu    sync.Mutex
	pendingCache = map[string]pendingEntry{}
	warmOnce     sync.Once
)

// scanPending walks one folder and stores the result.
func scanPending(key string, stamp time.Time) bool {
	p := changedSince(key, stamp, time.Now())
	pendingMu.Lock()
	pendingCache[key] = pendingEntry{stamp: stamp, pending: p}
	pendingMu.Unlock()
	return p
}

// folderSyncInfo returns the last successful pass (epoch, 0 when the loop never
// stamped this folder) and whether local changes are waiting to be uploaded.
// known is false when there is no stamp to compare against.
//
// It never walks the tree on the request path when a result exists: walking
// every folder costs ~1-2 s and made the panel slow to open. The warmer below
// keeps results fresh; a request only walks a folder whose stamp it has never
// seen (first request, or the loop just finished a pass of that folder).
func folderSyncInfo(root, name string) (last int64, pending, known bool) {
	fi, err := os.Stat(stampPath(name))
	if err != nil {
		return 0, false, false
	}
	stamp := fi.ModTime()
	key := filepath.Join(root, name)
	pendingMu.Lock()
	e, ok := pendingCache[key]
	pendingMu.Unlock()
	if ok && e.stamp.Equal(stamp) {
		return stamp.Unix(), e.pending, true
	}
	return stamp.Unix(), scanPending(key, stamp), true
}

// startWarmer refreshes the pending flags of the active mirror and the Drive
// account every interval in the background, so /api/status answers from
// memory. Safe to call more than once.
func startWarmer(interval time.Duration) {
	warmOnce.Do(func() {
		go func() {
			for {
				m := currentMirror()
				for _, name := range m.Folders {
					if fi, err := os.Stat(stampPath(name)); err == nil {
						scanPending(filepath.Join(m.Root, name), fi.ModTime())
					}
				}
				driveAccount(m.RemoteName)
				time.Sleep(interval)
			}
		}()
	})
}

// readLoopState reads the loop's state file. Alive means the loop wrote it
// recently, or it is in the middle of a pass (long passes do not rewrite it).
func readLoopState() *loopState {
	b, err := os.ReadFile(loopStatePath())
	if err != nil {
		return nil
	}
	var s loopState
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	tick := int64(s.Tick)
	if tick <= 0 {
		tick = 60
	}
	age := time.Now().Unix() - s.Updated
	s.Alive = age < 3*tick+30 || (s.Phase != "idle" && age < 3600)
	return &s
}
