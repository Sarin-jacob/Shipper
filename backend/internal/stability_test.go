package internal

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Reproduces the hourly crash: many builds starting at the same moment used to get
// "database is locked" and then panic on a nil result in recordBuildStart.
func TestConcurrentBuildStartsDoNotLockOrPanic(t *testing.T) {
	db, err := InitDB(filepath.Join(t.TempDir(), "shipper.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const projects = 12
	const perProject = 20

	var wg sync.WaitGroup
	errs := make(chan error, projects*perProject)
	for p := 1; p <= projects; p++ {
		wg.Add(1)
		go func(projectID int) {
			defer wg.Done()
			for i := 0; i < perProject; i++ {
				commit := fmt.Sprintf("%040d", i%3)
				id, err := recordBuildStart(db, projectID, "0.1.0", commit)
				if err != nil {
					errs <- err
					return
				}
				// Mark it failed so the next start for this commit replaces it.
				recordBuildFinish(db, id, "failed")
			}
		}(p)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("recordBuildStart failed under concurrency: %v", err)
	}

	// Each project should keep exactly one failed build per distinct commit.
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM builds").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if want := projects * 3; n != want {
		t.Errorf("got %d build rows, want %d (old failed builds should be replaced)", n, want)
	}
}

// The real production failure: the poller held a SELECT open (for minutes, while it
// ran `git ls-remote` per project) and the builds it started could not write.
// In the old rollback-journal mode an open reader blocks every writer, so after the
// driver's 5s busy timeout the write failed with "database is locked".
func TestWriteSucceedsWhileReadIsOpen(t *testing.T) {
	db, err := InitDB(filepath.Join(t.TempDir(), "shipper.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for i := 0; i < 3; i++ {
		if _, err := db.Exec("INSERT INTO projects (name, repo_url, branch) VALUES (?, 'x', 'main')", fmt.Sprintf("p%d", i)); err != nil {
			t.Fatal(err)
		}
	}

	// Open a read and leave it mid-iteration, like the old poller did.
	rows, err := db.Query("SELECT id FROM projects")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("expected a row")
	}

	done := make(chan error, 1)
	go func() {
		_, err := recordBuildStart(db, 1, "0.1.0", fmt.Sprintf("%040d", 1))
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("write failed while a read was open: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("write blocked by an open read (rollback-journal behaviour)")
	}
}

func TestBuildSlotsLimitConcurrency(t *testing.T) {
	cfg := Config{MaxConcurrentBuilds: 2}
	var mu sync.Mutex
	running, peak := 0, 0

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release := acquireBuildSlot(cfg)
			mu.Lock()
			running++
			if running > peak {
				peak = running
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			running--
			mu.Unlock()
			release()
		}()
	}
	wg.Wait()
	if peak != 2 {
		t.Errorf("peak concurrent builds = %d, want 2", peak)
	}
}

// A browser tab that stops reading must not block BroadcastEvent (and with it, builds).
func TestBroadcastDoesNotBlockOnStuckClient(t *testing.T) {
	stuck := make(chan string, 1)
	clientsMu.Lock()
	clients[stuck] = true
	clientsMu.Unlock()
	defer func() {
		clientsMu.Lock()
		delete(clients, stuck)
		clientsMu.Unlock()
	}()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			BroadcastEvent("update")
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("BroadcastEvent blocked on a client that is not reading")
	}
}
