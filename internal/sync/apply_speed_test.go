package sync

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

// TestApplySpeed measures a realistic global apply against a fake GitLab with
// network latency and reports wall time and requests. It is a measurement,
// not a pass/fail check: run it with SYNC_BENCH=1 go test -run ApplySpeed -v.
func TestApplySpeed(t *testing.T) {
	if os.Getenv("SYNC_BENCH") == "" {
		t.Skip("set SYNC_BENCH=1")
	}
	f := newApplyFixture(t)
	for i := 0; i < 12; i++ {
		f.gitlab.labels[fmt.Sprintf("label-%02d", i)] = 100 + i
	}
	linked, modified, created := 300, 30, 12
	if n, err := strconv.Atoi(os.Getenv("SYNC_BENCH_ITEMS")); err == nil && n > 0 {
		linked, modified = n, n/10
	}
	var items []*domain.WorkItem
	for i := 0; i < linked; i++ {
		labels := []string{fmt.Sprintf("label-%02d", i%12)}
		rid := f.gitlab.addRemote("Issue", fmt.Sprintf("Issue %03d", i), "OPEN", labels...)
		items = append(items, f.issue(t, fmt.Sprintf("iss_%03d", i), "", rid))
	}
	f.baseline(t, items...)
	// A recent plan has scanned GitLab, as in normal use.
	snapshot, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	snapshot.RemoteScanAt = time.Now().UTC()
	snapshot.RemoteFullScanAt = time.Now().UTC()
	if err := f.store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < modified; i++ {
		item := items[i*7]
		item.Title += " (edited)"
		item.Labels = []string{fmt.Sprintf("label-%02d", (i+3)%12), "backend"}
		if err := f.repo.Save(item); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < created; i++ {
		i := i
		items = append(items, f.issue(t, fmt.Sprintf("iss_new_%02d", i), fmt.Sprintf("New %02d", i), "", func(w *domain.WorkItem) {
			w.Labels = []string{fmt.Sprintf("label-%02d", i%12), "frontend"}
			if i%3 == 0 {
				w.State = "closed"
			}
		}))
	}
	snapshotPath := f.store.path("gl")
	saves := countingSaves(t, snapshotPath)

	f.gitlab.mu.Lock()
	f.gitlab.calls = map[string]int{}
	f.gitlab.latency = 40 * time.Millisecond
	f.gitlab.maxInFlight = 0
	f.gitlab.mu.Unlock()

	start := time.Now()
	result, err := f.apply(t, items, ApplyOptions{})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	stop := saves()
	var ops []string
	total := 0
	for op, n := range f.gitlab.calls {
		ops = append(ops, fmt.Sprintf("%s=%d", op, n))
		total += n
	}
	sort.Strings(ops)
	info, _ := os.Stat(snapshotPath)
	t.Logf("elapsed=%s requests=%d maxInFlight=%d [%s]", elapsed.Round(time.Millisecond), total, f.gitlab.maxInFlight, strings.Join(ops, " "))
	t.Logf("result: created=%d updated=%d closed=%d skipped=%d failed=%d blocked=%d", result.Created, result.Updated, result.Closed, result.Skipped, result.Failed, result.Blocked)
	t.Logf("snapshot: writes=%d size=%dKB written=%dKB", stop.writes, info.Size()/1024, stop.bytes/1024)
}

type saveStats struct{ writes, bytes int64 }

// countingSaves polls the snapshot file's modification to count rewrites.
func countingSaves(t *testing.T, path string) func() saveStats {
	t.Helper()
	done := make(chan saveStats)
	quit := make(chan struct{})
	go func() {
		var stats saveStats
		var last time.Time
		for {
			select {
			case <-quit:
				done <- stats
				return
			default:
			}
			if info, err := os.Stat(path); err == nil && info.ModTime() != last {
				last = info.ModTime()
				stats.writes++
				stats.bytes += info.Size()
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	return func() saveStats { close(quit); return <-done }
}

func TestApplyWritesConcurrentlyAndCreatesParentsFirst(t *testing.T) {
	f := newApplyFixture(t)
	epic := f.issue(t, "epc_parent", "Parent epic", "", func(i *domain.WorkItem) { i.Kind = domain.KindEpic; i.Project = "" })
	items := []*domain.WorkItem{epic}
	for i := 0; i < 6; i++ {
		items = append(items, f.issue(t, fmt.Sprintf("iss_child_%d", i), fmt.Sprintf("Child %d", i), "", func(w *domain.WorkItem) { w.Parent = epic.ID }))
		items = append(items, f.issue(t, fmt.Sprintf("iss_other_%d", i), fmt.Sprintf("Other %d", i), ""))
	}
	f.gitlab.mu.Lock()
	f.gitlab.latency = 15 * time.Millisecond
	f.gitlab.mu.Unlock()

	result, err := f.apply(t, items, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Created != len(items) {
		t.Fatalf("created=%d want %d: %+v", result.Created, len(items), result)
	}
	parent := f.gitlab.itemByTitle("Parent epic")
	for i := 0; i < 6; i++ {
		child := f.gitlab.itemByTitle(fmt.Sprintf("Child %d", i))
		if child == nil || child.ParentID != parent.ID {
			t.Fatalf("child %d was not created under its parent: %+v", i, child)
		}
	}
	f.gitlab.mu.Lock()
	inFlight := f.gitlab.maxInFlight
	f.gitlab.mu.Unlock()
	if inFlight < 2 || inFlight > writeConcurrency {
		t.Fatalf("max concurrent requests = %d, want between 2 and %d", inFlight, writeConcurrency)
	}
	// Outcomes are reported in dependency order, not completion order.
	order, err := topologicalApplyOrder(items, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, item := range order {
		if result.SyncedIDs[i] != item.ID {
			t.Fatalf("synced[%d]=%s want %s", i, result.SyncedIDs[i], item.ID)
		}
	}
}
