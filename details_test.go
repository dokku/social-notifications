package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func importItem(t *testing.T, app *App, service string, id string) {
	t.Helper()
	err := app.DB.Create(&Mention{Service: service, ExternalID: id, Status: StatusAccepted, NotifyState: NotifySkipped, Imported: true}).Error
	if err != nil {
		t.Fatal(err)
	}
}

func TestFillDetails(t *testing.T) {
	app, fake := newTestApp(t)
	fake.respond = func(r *http.Request) (int, string) {
		switch {
		case r.URL.Host == "hn.algolia.com":
			return 200, `{"hits":[{"objectID":"1","author":"a","comment_text":"<p>dokku</p>","story_title":"S"}]}`
		case r.URL.Path == "/api/v1/statuses/116983411936202346":
			return 404, `{"error":"Not Found"}`
		case r.URL.Host == "mastodon.social":
			return 200, `{"id":"3","url":"https://mastodon.social/@a/3","content":"<p>hi</p>","account":{"acct":"a"}}`
		case strings.HasSuffix(r.URL.Query().Get("url"), "/1637601604307234817"):
			return 403, `{"error":"Sorry, you are not authorized to see this status."}`
		default:
			return 200, `{"author_url":"https://x.com/a","html":"<blockquote><p lang=\"en\" dir=\"ltr\">I &lt;3<br><a href=\"https://t.co/x\">#dokku</a></p>&mdash; A (@a)</blockquote>"}`
		}
	}
	importItem(t, app, "hackernews_comment", "1")
	importItem(t, app, "hackernews_comment", "2")
	importItem(t, app, "mastodon", "3")
	importItem(t, app, "mastodon", "116983411936202346")
	importItem(t, app, "twitter", "2038120412987711764")
	importItem(t, app, "twitter", "1637601604307234817")

	if more, err := app.FillDetails(context.Background()); err != nil || !more {
		t.Fatalf("got %v, %v", more, err)
	}
	for id, want := range map[string]struct{ title, author, published string }{
		"1":                   {`Comment on "S"`, "a", ""},
		"2":                   {"Unavailable comment", "", ""},
		"3":                   {"Toot by a", "a", ""},
		"116983411936202346":  {"Unavailable toot", "", "2026-07-26"},
		"2038120412987711764": {"I <3\n#dokku", "a", "2026-03-29"},
		"1637601604307234817": {"Unavailable tweet", "", "2023-03-19"},
	} {
		mention := mentionByID(t, app, id)
		published := ""
		if mention.PublishedAt != nil {
			published = mention.PublishedAt.Format("2006-01-02")
		}
		if mention.Title != want.title || mention.Author != want.author || published != want.published {
			t.Errorf("%s: got %q by %q on %q", id, mention.Title, mention.Author, published)
		}
		if !mention.Imported || mention.NotifyState != NotifySkipped {
			t.Errorf("%s: unexpected state %+v", id, mention)
		}
	}

	if more, err := app.FillDetails(context.Background()); err != nil || more {
		t.Errorf("nothing should be left, got %v, %v", more, err)
	}
	if err := app.SendPending(context.Background()); err != nil || len(fake.sent()) != 0 {
		t.Errorf("slack was notified: %v, %v", fake.sent(), err)
	}
}

func TestFillDetailsTriesAgainAfterAFailure(t *testing.T) {
	for _, status := range []int{403, 429, 500} {
		app, fake := newTestApp(t)
		fake.respond = func(*http.Request) (int, string) { return status, `{}` }
		for _, source := range detailSources {
			importItem(t, app, source.service, source.service)
		}

		if more, err := app.FillDetails(context.Background()); err == nil || more {
			t.Errorf("%d: got %v, %v", status, more, err)
		}
		for _, source := range detailSources {
			if title := mentionByID(t, app, source.service).Title; title != "" {
				t.Errorf("%d: %s was given the title %q", status, source.service, title)
			}
		}
	}
}
