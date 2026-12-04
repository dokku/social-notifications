package main

import (
	"context"
	"testing"
	"time"

	"github.com/robfig/cron/v3"
)

func TestMissedRun(t *testing.T) {
	app, _ := newTestApp(t)
	source := staticSource("reddit", nil)
	schedule, err := cron.ParseStandard("0 12 * * *")
	if err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	missed := func(now time.Time) bool {
		t.Helper()
		result, err := missedRun(app.DB, source, schedule, now)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	if missed(started) {
		t.Error("a service that never ran should wait for its schedule")
	}
	app.DB.Create(&ServiceRun{Service: "reddit", StartedAt: started, FinishedAt: &started, Result: RunFailed})
	if missed(started.Add(23 * time.Hour)) {
		t.Error("nothing was missed within a day")
	}
	if !missed(started.Add(25 * time.Hour)) {
		t.Error("a scheduled run was missed")
	}

	app.DB.Create(&ServiceRun{Service: "reddit", StartedAt: started})
	if err := interruptRuns(app.DB); err != nil {
		t.Fatal(err)
	}
	if !missed(started.Add(time.Hour)) {
		t.Error("an interrupted run should be repeated")
	}
}

func TestSchedulesAreValid(t *testing.T) {
	for _, source := range sources {
		if _, err := cron.ParseStandard(source.Schedule); err != nil {
			t.Errorf("%s: %v", source.Name, err)
		}
	}
}

func TestWorkerRunsAServiceOnceAtATime(t *testing.T) {
	app, _ := newTestApp(t)
	started, release := make(chan struct{}), make(chan struct{})
	source := Source{Name: "reddit", Fetch: func(ctx context.Context, _ *Fetcher) ([]Candidate, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	}}
	app.Sources = []Source{source}
	worker := NewWorker(app)

	if !worker.RunService(source, TriggerManual) || worker.RunService(source, TriggerManual) {
		t.Fatal("only the first run should be queued")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		worker.Work(ctx)
		close(done)
	}()
	<-started
	if worker.State("reddit") != "running" || worker.RunService(source, TriggerManual) {
		t.Error("a running service shouldn't be queued again")
	}

	cancel()
	<-done
	if worker.State("reddit") != "" {
		t.Error("the service should be idle again")
	}
	var run ServiceRun
	if err := app.DB.First(&run).Error; err != nil || run.Result != RunInterrupted {
		t.Errorf("unexpected run %+v, %v", run, err)
	}
}
