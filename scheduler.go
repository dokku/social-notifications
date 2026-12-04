package main

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

const (
	TriggerSchedule = "schedule"
	TriggerManual   = "manual"
	TriggerCommand  = "command"
)

// Worker does all runs and Slack posts, one at a time.
type Worker struct {
	app  *App
	jobs chan func(context.Context)

	mu     sync.Mutex
	queued map[string]string
}

func NewWorker(app *App) *Worker {
	return &Worker{
		app: app,
		// every service once, one notification job queued and one running, and
		// one details job
		jobs:   make(chan func(context.Context), len(app.Sources)+3),
		queued: map[string]string{},
	}
}

// State is "queued", "running" or empty for a service.
func (w *Worker) State(service string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.queued[service]
}

func (w *Worker) setState(key string, state string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if state == "" {
		delete(w.queued, key)
		return
	}
	w.queued[key] = state
}

func (w *Worker) enqueue(key string, job func(context.Context)) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.queued[key] != "" {
		return false
	}
	w.queued[key] = "queued"
	w.jobs <- job
	return true
}

// RunService queues a run, unless the service is already queued or running.
func (w *Worker) RunService(source Source, trigger string) bool {
	return w.enqueue(source.Name, func(ctx context.Context) {
		w.setState(source.Name, "running")
		defer w.setState(source.Name, "")
		if _, err := w.app.Run(ctx, source, trigger); err != nil {
			log.WithError(err).WithField("service", source.Name).Error("error processing")
		}
	})
}

// Notify queues sending the pending notifications.
func (w *Worker) Notify() {
	const key = "slack notifications"
	w.enqueue(key, func(ctx context.Context) {
		// cleared first, so a mention accepted from now on queues another job
		w.setState(key, "")
		if err := w.app.SendPending(ctx); err != nil {
			log.WithError(err).Error("error sending notifications")
		}
	})
}

// FillDetails queues looking up the imported items without a title. Each batch
// queues the next one, so that other jobs don't wait for all of them.
func (w *Worker) FillDetails() {
	const key = "item details"
	w.enqueue(key, func(ctx context.Context) {
		// cleared first, so the next batch can be queued
		w.setState(key, "")
		more, err := w.app.FillDetails(ctx)
		if err != nil {
			log.WithError(err).Warn("error looking up item details, trying again later")
		}
		if more {
			w.FillDetails()
		}
	})
}

// Work runs jobs until ctx is cancelled.
func (w *Worker) Work(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-w.jobs:
			if ctx.Err() != nil {
				return
			}
			w.do(ctx, job)
		}
	}
}

func (w *Worker) do(ctx context.Context, job func(context.Context)) {
	defer func() {
		if r := recover(); r != nil {
			log.Errorf("panic in a job: %v\n%s", r, debug.Stack())
		}
	}()
	job(ctx)
}

// interruptRuns closes the runs a previous process didn't finish.
func interruptRuns(db *gorm.DB) error {
	return db.Model(&ServiceRun{}).Where("finished_at IS NULL").Updates(map[string]any{
		"result":      RunInterrupted,
		"finished_at": time.Now().UTC(),
	}).Error
}

// missedRun reports whether a service should have run since it last did. A
// service that never ran waits for its schedule.
func missedRun(db *gorm.DB, source Source, schedule cron.Schedule, now time.Time) (bool, error) {
	var runs []ServiceRun
	err := db.Where("service = ?", source.Name).Order("id DESC").Limit(1).Find(&runs).Error
	if err != nil || len(runs) == 0 {
		return false, err
	}
	if runs[0].Result == RunInterrupted {
		return true, nil
	}
	return !schedule.Next(runs[0].StartedAt.In(now.Location())).After(now), nil
}

// startSchedules queues the runs missed while no process was running, and
// each service's runs from now on.
func startSchedules(app *App, worker *Worker) (*cron.Cron, error) {
	if err := interruptRuns(app.DB); err != nil {
		return nil, fmt.Errorf("error closing interrupted runs: %w", err)
	}

	schedules := cron.New()
	for _, source := range app.Sources {
		schedule, err := cron.ParseStandard(source.Schedule)
		if err != nil {
			return nil, fmt.Errorf("error parsing the schedule of %s: %w", source.Name, err)
		}
		missed, err := missedRun(app.DB, source, schedule, time.Now())
		if err != nil {
			return nil, fmt.Errorf("error checking the last run of %s: %w", source.Name, err)
		}
		if missed {
			worker.RunService(source, TriggerSchedule)
		}
		schedules.Schedule(schedule, cron.FuncJob(func() { worker.RunService(source, TriggerSchedule) }))
	}

	worker.FillDetails()
	if _, err := schedules.AddFunc("@hourly", worker.FillDetails); err != nil {
		return nil, fmt.Errorf("error scheduling the item details: %w", err)
	}

	schedules.Start()
	return schedules, nil
}
