package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHTTP answers every request of an App, and records what Slack was sent.
type fakeHTTP struct {
	mu       sync.Mutex
	respond  func(*http.Request) (int, string)
	slackErr string
	posts    []url.Values
}

func (f *fakeHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	status, body := 404, "{}"
	if r.URL.Host == "slack.com" {
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		status, body = 200, `{"ok":true,"channel":"C","ts":"1"}`
		if f.slackErr != "" {
			body = `{"ok":false,"error":"` + f.slackErr + `"}`
		} else {
			f.posts = append(f.posts, form)
		}
	} else if f.respond != nil {
		status, body = f.respond(r)
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}, nil
}

func (f *fakeHTTP) sent() []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]url.Values{}, f.posts...)
}

func testConfig(t *testing.T) *Config {
	t.Helper()
	return &Config{
		DatabaseFile:   filepath.Join(t.TempDir(), "test.db"),
		NotifySlack:    true,
		SlackChannelID: "C",
		SlackToken:     "token",
		Tag:            "dokku",
		WebUsername:    "user",
		WebPassword:    "secret",
	}
}

func newTestApp(t *testing.T) (*App, *fakeHTTP) {
	t.Helper()
	config := testConfig(t)
	db, err := CreateDB(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	})

	fake := &fakeHTTP{}
	app := NewApp(config, db)
	app.HTTP = &http.Client{Transport: fake, Timeout: 5 * time.Second}
	return app, fake
}

// staticSource returns the given candidates and error on every run.
func staticSource(name string, err error, candidates ...Candidate) Source {
	return Source{Name: name, Label: name, Schedule: "0 * * * *", Fetch: func(context.Context, *Fetcher) ([]Candidate, error) {
		return candidates, err
	}}
}

func candidate(id string, title string) Candidate {
	return Candidate{ExternalID: id, Title: title, URL: "https://example.com/" + id, Message: SlackMessage{Text: title, Username: "Test", IconEmoji: ":test:"}}
}

func mentionByID(t *testing.T, app *App, externalID string) Mention {
	t.Helper()
	var mention Mention
	if err := app.DB.First(&mention, "external_id = ?", externalID).Error; err != nil {
		t.Fatalf("mention %s: %v", externalID, err)
	}
	return mention
}
