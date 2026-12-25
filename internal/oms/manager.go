package oms

import (
	"context"
	"log"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"socl-x/internal/auth"
	"socl-x/internal/engineclient"
	"socl-x/internal/jwxt"
	"socl-x/internal/store"
	"socl-x/internal/telemetry"
)

type Manager struct {
	store  *store.Store
	vault  *auth.Vault
	jwxt   *jwxt.Client
	engine *engineclient.Client
	hub    *telemetry.Hub

	mu              sync.Mutex
	activeRuns      map[string]context.CancelFunc
	lastSeats       map[string]int
	nonAdminDelayMs int64
}

func NewManager(s *store.Store, v *auth.Vault, j *jwxt.Client, e *engineclient.Client, h *telemetry.Hub) *Manager {
	delay := int64(150)
	if raw := os.Getenv("NON_ADMIN_DELAY_MS"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed >= 0 {
			delay = parsed
		}
	}
	return &Manager{
		store:           s,
		vault:           v,
		jwxt:            j,
		engine:          e,
		hub:             h,
		activeRuns:      make(map[string]context.CancelFunc),
		lastSeats:       make(map[string]int),
		nonAdminDelayMs: delay,
	}
}

func (m *Manager) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.tickScheduled(ctx)
			}
		}
	})
	wg.Go(func() {
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.tickWatch(ctx)
			}
		}
	})
	wg.Wait()
}

func (m *Manager) tickScheduled(ctx context.Context) {
	jobs, err := m.store.ListArmedJobs(ctx)
	if err != nil {
		return
	}
	now := time.Now().UnixMilli()
	for _, job := range jobs {
		if job.Mode != "scheduled" {
			continue
		}
		// Hand off to Rust engine at T - 40s (or immediately if overdue/close)
		if job.FireAt-now <= 40_000 {
			claimed, err := m.store.ClaimJob(ctx, job.ID)
			if err != nil || !claimed {
				continue
			}
			fireAt := job.FireAt
			if job.UserRole != "admin" {
				fireAt += m.nonAdminDelayMs
			}
			go m.executeJob(ctx, job, fireAt)
		}
	}
}

func (m *Manager) tickWatch(ctx context.Context) {
	jobs, err := m.store.ListArmedJobs(ctx)
	if err != nil {
		return
	}
	for _, job := range jobs {
		if job.Mode != "watch" {
			continue
		}
		acc, err := m.store.GetJwxtAccount(ctx, job.UserID)
		if err != nil || acc.Status != "active" {
			continue
		}
		cookie, err := m.vault.Decrypt(acc.SessionCookieCiphertext)
		if err != nil || cookie == "" {
			continue
		}
		courses, err := m.jwxt.SyncCourses(ctx, job.UserID, cookie)
		if err != nil {
			continue
		}
		_ = m.store.UpsertCourses(ctx, job.UserID, courses)
		seatByClass := make(map[string]int, len(courses))
		for _, c := range courses {
			seatByClass[c.ClassID] = c.Seats
			key := job.UserID + ":" + c.ClassID
			m.mu.Lock()
			prev, seen := m.lastSeats[key]
			m.lastSeats[key] = c.Seats
			m.mu.Unlock()
			if seen && prev != c.Seats {
				_ = m.store.RecordObservation(ctx, job.UserID, c.ClassID, c.Seats)
				m.hub.Publish(job.UserID, "seat_delta", map[string]any{
					"classId":    c.ClassID,
					"courseName": c.CourseName,
					"prevSeats":  prev,
					"seats":      c.Seats,
					"delta":      c.Seats - prev,
				})
			}
		}

		// Trigger immediate Rust execution when any pending target has seats > 0
		hasOpening := false
		for _, t := range job.Targets {
			if t.Status == "pending" && seatByClass[t.ClassID] > 0 {
				hasOpening = true
				break
			}
		}
		if hasOpening {
			claimed, err := m.store.ClaimJob(ctx, job.ID)
			if err == nil && claimed {
				go m.executeJob(ctx, job, time.Now().UnixMilli())
			}
		}
	}
}

func (m *Manager) FireNow(ctx context.Context, userID, jobID string) error {
	job, err := m.store.GetJob(ctx, userID, jobID)
	if err != nil {
		return err
	}
	if job.Status == "running" {
		return nil
	}
	_ = m.store.UpdateJobStatus(ctx, job.ID, "running", "")
	go m.executeJob(context.Background(), *job, time.Now().UnixMilli())
	return nil
}

func (m *Manager) Cancel(ctx context.Context, jobID string) {
	m.mu.Lock()
	cancel, ok := m.activeRuns[jobID]
	m.mu.Unlock()
	if ok {
		cancel()
	}
	_ = m.engine.CancelJob(ctx, jobID)
	_ = m.store.UpdateJobStatus(ctx, jobID, "cancelled", "用户手动取消")
}

func (m *Manager) executeJob(parent context.Context, job store.Job, fireAtUnixMs int64) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	m.mu.Lock()
	m.activeRuns[job.ID] = cancel
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.activeRuns, job.ID)
		m.mu.Unlock()
	}()

	acc, err := m.store.GetJwxtAccount(ctx, job.UserID)
	if err != nil {
		_ = m.store.UpdateJobStatus(ctx, job.ID, "failed", "未绑定教务账号")
		m.hub.Publish(job.UserID, "job_finished", map[string]any{"jobId": job.ID, "status": "failed", "reason": "未绑定教务账号"})
		return
	}
	cookie, err := m.vault.Decrypt(acc.SessionCookieCiphertext)
	if err != nil || cookie == "" {
		_ = m.store.UpdateJobStatus(ctx, job.ID, "failed", "教务会话解密失败或为空")
		return
	}

	groupMap := make(map[string][]store.JobTarget)
	for _, t := range job.Targets {
		if t.Status != "pending" {
			continue
		}
		groupMap[t.GroupKey] = append(groupMap[t.GroupKey], t)
	}
	if len(groupMap) == 0 {
		_ = m.store.UpdateJobStatus(ctx, job.ID, "succeeded", "")
		return
	}

	type groupOrder struct {
		key     string
		minPrio int
		items   []store.JobTarget
	}
	ordered := make([]groupOrder, 0, len(groupMap))
	for gk, items := range groupMap {
		sort.Slice(items, func(i, j int) bool { return items[i].Priority < items[j].Priority })
		ordered = append(ordered, groupOrder{key: gk, minPrio: items[0].Priority, items: items})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].minPrio != ordered[j].minPrio {
			return ordered[i].minPrio < ordered[j].minPrio
		}
		return ordered[i].key < ordered[j].key
	})
	groups := make([]engineclient.TargetGroup, 0, len(ordered))
	for _, g := range ordered {
		cands := make([]engineclient.TargetCandidate, 0, len(g.items))
		for _, it := range g.items {
			cands = append(cands, engineclient.TargetCandidate{
				TargetID: it.ID,
				ClassID:  it.ClassID,
				Endpoint: it.Endpoint,
				Name:     it.CourseName,
			})
		}
		groups = append(groups, engineclient.TargetGroup{
			GroupKey:   g.key,
			Candidates: cands,
		})
	}

	req := engineclient.ExecuteJobRequest{
		JobID:               job.ID,
		BaseURL:             m.jwxt.BaseURL,
		JSESSIONID:          cookie,
		FireAtUnixMs:        fireAtUnixMs,
		LeadMs:              job.LeadMs,
		WaveIntervalMs:      job.WaveIntervalMs,
		MaxWaves:            job.MaxWaves,
		MaxConcurrentGroups: job.MaxConcurrentGroups,
		Groups:              groups,
	}

	if err := m.engine.ExecuteJob(ctx, req); err != nil {
		log.Printf("engine ExecuteJob(%s) error: %v", job.ID, err)
		_ = m.store.UpdateJobStatus(ctx, job.ID, "failed", err.Error())
		m.hub.Publish(job.UserID, "job_finished", map[string]any{"jobId": job.ID, "status": "failed", "reason": err.Error()})
		return
	}

	_ = m.engine.StreamEvents(ctx, job.ID, func(evt engineclient.ExecutionEvent) {
		m.handleEngineEvent(ctx, job.UserID, evt)
	})
}

func (m *Manager) handleEngineEvent(ctx context.Context, userID string, evt engineclient.ExecutionEvent) {
	switch evt.Type {
	case "attempt_result":
		_ = m.store.RecordAttempt(ctx, store.Attempt{
			JobID:       evt.JobID,
			TargetID:    evt.TargetID,
			GroupKey:    evt.GroupKey,
			ClassID:     evt.ClassID,
			Wave:        evt.Wave,
			StatusCode:  evt.StatusCode,
			Success:     evt.Success,
			Outcome:     evt.Outcome,
			Message:     evt.Message,
			LatencyUs:   evt.LatencyUs,
			RequestedAt: evt.AtUnixMs,
		})
		switch evt.Outcome {
		case "filled":
			_ = m.store.UpdateTargetStatus(ctx, evt.TargetID, "submitted", "")
			_ = m.store.MarkGroupSkippedExcept(ctx, evt.JobID, evt.GroupKey, evt.ClassID)
		case "full":
			_ = m.store.UpdateTargetStatus(ctx, evt.TargetID, "failed", evt.Message)
		case "auth_expired", "rate_limited", "conflict_or_error":
			_ = m.store.UpdateTargetStatus(ctx, evt.TargetID, "failed", evt.Message)
		}
	case "circuit_tripped":
		_ = m.store.UpdateJobStatus(ctx, evt.JobID, "failed", evt.Reason)
	case "job_finished":
		_ = m.store.UpdateJobStatus(ctx, evt.JobID, evt.Status, "")
	}

	m.hub.Publish(userID, evt.Type, evt)
}
