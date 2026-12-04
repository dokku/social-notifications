package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/g8rswimmer/go-twitter/v2"
)

func testFetcher(respond func(*http.Request) (int, string)) *Fetcher {
	return &Fetcher{
		Config: &Config{Tag: "dokku", RapidApiKey: "key", TwitterBearerToken: "token"},
		HTTP:   &http.Client{Transport: &fakeHTTP{respond: respond}},
		Seen:   func(string) (bool, error) { return false, nil },
	}
}

// firstPage answers the first request of a paged search, and then nothing.
func firstPage(page string, body string, empty string) func(*http.Request) (int, string) {
	return func(r *http.Request) (int, string) {
		if r.URL.Query().Get("page") == page {
			return 200, body
		}
		return 200, empty
	}
}

func TestSources(t *testing.T) {
	tests := map[string]struct {
		respond func(*http.Request) (int, string)
		id      string
		url     string
		author  string
	}{
		"devto": {
			firstPage("1", `[{"id":1,"title":"T","url":"https://dev.to/a/t","user":{"username":"a"}}]`, `[]`),
			"1", "https://dev.to/a/t", "a",
		},
		"github": {
			firstPage("1", `{"items":[{"id":2,"full_name":"a/dokku","html_url":"https://github.com/a/dokku","description":null,"owner":{"login":"a"}}]}`, `{"items":[]}`),
			"2", "https://github.com/a/dokku", "a",
		},
		"hackernews_comment": {
			firstPage("0", `{"hits":[{"objectID":"3","author":"a","comment_text":"<p>dokku</p>"}]}`, `{"hits":[]}`),
			"3", "https://news.ycombinator.com/item?id=3", "a",
		},
		"hackernews_story": {
			firstPage("0", `{"hits":[{"objectID":"4","author":"a","title":"T"}]}`, `{"hits":[]}`),
			"4", "https://news.ycombinator.com/item?id=4", "a",
		},
		"mastodon": {
			func(*http.Request) (int, string) {
				return 200, `[{"id":"5","url":"https://mastodon.social/@a/5","content":"<p>hi</p>","account":{"acct":"a"}}]`
			},
			"5", "https://mastodon.social/@a/5", "a",
		},
		"medium": {
			func(r *http.Request) (int, string) {
				switch {
				case strings.HasPrefix(r.URL.Path, "/topfeeds/"):
					return 200, `{"topfeeds":["6"]}`
				case strings.HasPrefix(r.URL.Path, "/article/"):
					return 200, `{"id":"6","title":"T","url":"https://medium.com/p/6","author":"u"}`
				}
				return 200, `{"username":"a","fullname":"A"}`
			},
			"6", "https://medium.com/p/6", "a",
		},
		"reddit": {
			func(r *http.Request) (int, string) {
				return 200, `{"data":{"children":[{"data":{"id":"7","title":"T","url":"https://reddit.com/7","author":"a"}}]}}`
			},
			"7", "https://reddit.com/7", "a",
		},
		"stackoverflow": {
			func(*http.Request) (int, string) {
				return 200, `{"items":[{"question_id":8,"title":"T","link":"https://stackoverflow.com/q/8","owner":{"display_name":"a"}}],"has_more":false}`
			},
			"8", "https://stackoverflow.com/q/8", "a",
		},
		"twitter": {
			func(*http.Request) (int, string) {
				return 200, `{"data":[{"id":"9","text":"dokku","author_id":"1"}],"includes":{"users":[{"id":"1","username":"a","name":"A"}]}}`
			},
			"9", "https://twitter.com/a/status/9", "a",
		},
	}

	for _, source := range sources {
		t.Run(source.Name, func(t *testing.T) {
			test, ok := tests[source.Name]
			if !ok {
				t.Fatal("no test for this source")
			}
			candidates, err := source.Fetch(context.Background(), testFetcher(test.respond))
			if err != nil || len(candidates) == 0 {
				t.Fatalf("got %d candidates and error %v", len(candidates), err)
			}
			if c := candidates[0]; c.ExternalID != test.id || c.URL != test.url || c.Author != test.author || c.Message.Text == "" {
				t.Errorf("unexpected candidate %+v", c)
			}
		})
		t.Run(source.Name+" blocked", func(t *testing.T) {
			candidates, err := source.Fetch(context.Background(), testFetcher(func(*http.Request) (int, string) { return 403, `{}` }))
			if err == nil || len(candidates) > 0 {
				t.Errorf("a blocked request should be an error, got %d candidates and %v", len(candidates), err)
			}
		})
	}
}

func TestFetchKeepsResultsBeforeAFailure(t *testing.T) {
	candidates, err := fetchMediumArticles(context.Background(), testFetcher(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/topfeeds/dokku/new":
			return 200, `{"topfeeds":["1","2"]}`
		case "/article/2":
			return 429, `{}`
		}
		return 200, `{}`
	}))
	if err == nil || len(candidates) != 1 || candidates[0].ExternalID != "1" {
		t.Errorf("medium: got %+v and %v", candidates, err)
	}

	candidates, err = fetchRedditPosts(context.Background(), testFetcher(func(r *http.Request) (int, string) {
		if r.URL.Path == "/search.json" {
			return 403, `{}`
		}
		return 200, `{"data":{"children":[{"data":{"id":"1"}}]}}`
	}))
	if err == nil || len(candidates) != 1 {
		t.Errorf("reddit: got %+v and %v", candidates, err)
	}
}

func TestGithubStopsAtItsSearchLimit(t *testing.T) {
	requests := 0
	candidates, err := fetchGithubRepositories(context.Background(), testFetcher(func(r *http.Request) (int, string) {
		requests++
		return 200, fmt.Sprintf(`{"items":[{"id":%d}]}`, requests)
	}))
	if err != nil || requests != githubMaxPages || len(candidates) != githubMaxPages {
		t.Errorf("got %d requests, %d candidates and %v", requests, len(candidates), err)
	}
}

func TestHackernewsRejectsSimilarWords(t *testing.T) {
	var result HackerNewsResult
	result.HighlightResult.CommentText.MatchedWords = []string{"dokku"}
	result.HighlightResult.CommentText.Value = "I use <em>Dokka</em>"
	if status, _ := evaluate(hackernewsCommentCandidate(result, "dokku"), nil); status != StatusRejected {
		t.Error("a similar word should be rejected")
	}
	result.HighlightResult.CommentText.Value = "I use <em>Dokku</em>"
	if status, _ := evaluate(hackernewsCommentCandidate(result, "dokku"), nil); status != StatusAccepted {
		t.Error("the tag should be accepted")
	}
}

func TestTweetWithoutAuthor(t *testing.T) {
	c := tweetCandidate(&twitter.TweetDictionary{
		Tweet:            twitter.TweetObj{ID: "1", Text: "dokku"},
		Mentions:         []*twitter.TweetMention{{}},
		ReferencedTweets: []*twitter.TweetReference{{}},
	}, "dokku")
	if c.URL != "https://twitter.com/i/status/1" {
		t.Errorf("unexpected link %s", c.URL)
	}
}
