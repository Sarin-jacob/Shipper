// backend/internal/poller.go
package internal

import (
	"database/sql"
	"log"
	"time"
)

// Scheduler manages the background polling job
type Scheduler struct {
	db       *sql.DB
	cfg      Config
	interval time.Duration
}

func NewScheduler(db *sql.DB, cfg Config) *Scheduler {
	return &Scheduler{
		db:       db,
		cfg:      cfg,
		interval: cfg.PollInterval,
	}
}

// Start begins the polling loop
func (s *Scheduler) Start() {
	ticker := time.NewTicker(s.interval)
	log.Printf("Scheduler started. Polling every %v", s.interval)

	go func() {
		for range ticker.C {
			s.pollProjects()
		}
	}()
}

func (s *Scheduler) pollProjects() {
	query := `
		SELECT p.id, p.repo_url, p.branch 
		FROM projects p 
		LEFT JOIN builds b ON p.id = b.project_id AND b.status = 'building'
		WHERE p.enabled = 1 AND b.id IS NULL
	`
	rows, err := s.db.Query(query)
	if err != nil {
		log.Printf("Polling error fetching projects: %v", err)
		return
	}

	// Read the whole list and close the query BEFORE any network calls.
	// Holding a read open while running `git ls-remote` for every project used to
	// block the builds this loop starts from writing to SQLite for minutes,
	// which ended in "database is locked" and a crash.
	type pollTarget struct {
		id             int
		repoURL        string
		branch         string
		lastCommit     string
		hasBuiltBefore bool
	}
	var targets []pollTarget
	for rows.Next() {
		var t pollTarget
		if err := rows.Scan(&t.id, &t.repoURL, &t.branch); err == nil {
			targets = append(targets, t)
		}
	}
	rows.Close()

	for i := range targets {
		err := s.db.QueryRow("SELECT last_commit_built FROM state WHERE project_id = ?", targets[i].id).Scan(&targets[i].lastCommit)
		targets[i].hasBuiltBefore = err == nil
	}

	settings := LoadSettings(s.cfg.DataDir)
	for _, t := range targets {
		id := t.id

		// Check remote commit without cloning
		remoteCommit, err := GetRemoteCommitHash(t.repoURL, t.branch, settings.GHToken)
		if err != nil {
			log.Printf("[Project %d] Failed to check remote commit: %v", id, err)
			continue
		}

		if !t.hasBuiltBefore || remoteCommit != t.lastCommit {
			log.Printf("[Project %d] Update detected! Queuing build.", id)
			go func(projectID int) {
				if err := ExecuteBuild(s.db, s.cfg, projectID, false, false); err != nil {
					log.Printf("[Project %d] Automated build failed: %v", projectID, err)
				}
			}(id)
		}
	}
}