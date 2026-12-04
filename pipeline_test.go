package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/slack-go/slack"
)

func TestRunNotifiesOnce(t *testing.T) {
	app, fake := newTestApp(t)
	app.Config.WebURL = "https://example.com/"
	accepted := candidate("1", "dokku")
	accepted.Message.Attachment = slack.Attachment{Title: "kept", Fields: []slack.AttachmentField{{Title: "Type", Value: "x", Short: true}}}
	source := staticSource("twitter", nil, accepted, candidate("2", "sushi"), candidate("", "no id"), accepted)

	for range 2 {
		run, err := app.Run(context.Background(), source, TriggerCommand)
		if err != nil || run.Result != RunOK {
			t.Fatalf("run %+v failed: %v", run, err)
		}
	}

	posts := fake.sent()
	if len(posts) != 1 {
		t.Fatalf("got %d notifications", len(posts))
	}
	attachments := posts[0].Get("attachments")
	if !strings.Contains(attachments, `"title":"kept"`) || !strings.Contains(attachments, "https://example.com/mentions/1|") {
		t.Errorf("the stored attachment or its review link is missing: %s", attachments)
	}
	if posts[0].Get("icon_emoji") != ":test:" || posts[0].Get("username") != "Test" || posts[0].Get("text") != "dokku" {
		t.Errorf("unexpected message %v", posts[0])
	}
	if mention := mentionByID(t, app, "1"); mention.NotifyState != NotifySent {
		t.Errorf("unexpected state %s", mention.NotifyState)
	}
	if mention := mentionByID(t, app, "2"); mention.Status != StatusRejected || mention.NotifyState != NotifySkipped || len(mention.Trace) == 0 {
		t.Errorf("unexpected rejected mention %+v", mention)
	}
}

func TestFailedNotificationIsRetriedByAnyService(t *testing.T) {
	app, fake := newTestApp(t)
	fake.slackErr = "channel_not_found"
	run, err := app.Run(context.Background(), staticSource("reddit", nil, candidate("1", "a"), candidate("2", "b")), TriggerSchedule)
	if err == nil || run.Result != RunFailed || !strings.Contains(run.Error, "channel_not_found") {
		t.Fatalf("unexpected run %+v, %v", run, err)
	}
	if mention := mentionByID(t, app, "1"); mention.NotifyState != NotifyPending || mention.NotifyError == "" {
		t.Errorf("unexpected mention %+v", mention)
	}

	// a false positive isn't worth notifying late
	app.DB.Model(&Mention{}).Where("external_id = ?", "2").Update("false_positive_at", "2026-01-01")
	fake.slackErr = ""
	if _, err := app.Run(context.Background(), staticSource("github", nil), TriggerSchedule); err != nil {
		t.Fatal(err)
	}
	if posts := fake.sent(); len(posts) != 1 || posts[0].Get("text") != "a" {
		t.Errorf("unexpected notifications %v", posts)
	}
	if mention := mentionByID(t, app, "1"); mention.NotifyState != NotifySent || mention.NotifyError != "" {
		t.Errorf("unexpected mention %+v", mention)
	}
}

func TestRunWithSlackOff(t *testing.T) {
	app, fake := newTestApp(t)
	app.Config.NotifySlack = false
	if _, err := app.Run(context.Background(), staticSource("reddit", nil, candidate("1", "a")), TriggerCommand); err != nil {
		t.Fatal(err)
	}
	app.Config.NotifySlack = true
	if err := app.SendPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if posts := fake.sent(); len(posts) != 0 {
		t.Errorf("mentions found with slack off shouldn't be sent later: %v", posts)
	}
}

func TestRunKeepsCandidatesOfAFailedFetch(t *testing.T) {
	app, fake := newTestApp(t)
	run, err := app.Run(context.Background(), staticSource("reddit", errors.New("blocked"), candidate("1", "a")), TriggerSchedule)
	if err == nil || run.Result != RunFailed || run.Accepted != 1 || len(fake.sent()) != 1 {
		t.Errorf("unexpected run %+v, %v", run, err)
	}
}

func TestRunRecoversFromPanics(t *testing.T) {
	app, _ := newTestApp(t)
	source := Source{Name: "reddit", Fetch: func(context.Context, *Fetcher) ([]Candidate, error) { panic("oops") }}
	run, err := app.Run(context.Background(), source, TriggerSchedule)
	if err == nil || run.Result != RunFailed || !strings.Contains(run.Error, "oops") {
		t.Errorf("unexpected run %+v, %v", run, err)
	}
}

func TestRunWithoutSettings(t *testing.T) {
	app, _ := newTestApp(t)
	source, _ := app.source("medium")
	run, err := app.Run(context.Background(), source, TriggerSchedule)
	if err != nil || run.Result != RunSkipped || !strings.Contains(run.Error, "RAPID_API_KEY") {
		t.Errorf("unexpected run %+v, %v", run, err)
	}
}

func TestRulesAreLimitedToTheirService(t *testing.T) {
	app, _ := newTestApp(t)
	app.DB.Create(&Rule{Action: ActionIgnore, Kind: KindWord, Value: "everywhere", Enabled: true})
	source := staticSource("reddit", nil, candidate("1", "a sushi bar"), candidate("2", "ignored everywhere"))
	if _, err := app.Run(context.Background(), source, TriggerSchedule); err != nil {
		t.Fatal(err)
	}
	if mention := mentionByID(t, app, "1"); mention.Status != StatusAccepted {
		t.Error("a twitter rule was applied to reddit")
	}
	if mention := mentionByID(t, app, "2"); mention.Status != StatusRejected {
		t.Error("a rule for all services wasn't applied")
	}
}
