package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	md "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/go-resty/resty/v2"
)

// Candidate is an item found on a service, before any rule is applied.
type Candidate struct {
	ExternalID  string
	Title       string
	URL         string
	Author      string
	Body        string
	Language    string
	PublishedAt time.Time
	// Checks are the results of the service's own filters.
	Checks  []CheckResult
	Message SlackMessage
}

// Fetcher is what a source needs to look for candidates.
type Fetcher struct {
	Config *Config
	HTTP   *http.Client
	// Seen reports whether an item is already stored.
	Seen func(externalID string) (bool, error)
}

// Source is a service that is searched for mentions.
type Source struct {
	Name     string
	Label    string
	Schedule string
	// Missing names the setting the source can't work without, if it is unset.
	Missing func(*Config) string
	// Fetch may return candidates along with an error, when it failed partway.
	Fetch func(context.Context, *Fetcher) ([]Candidate, error)
}

var sources = []Source{
	{Name: "devto", Label: "Dev.to", Schedule: "22 17 * * *", Fetch: fetchDevtoArticles},
	{Name: "github", Label: "GitHub", Schedule: "17 17 * * *", Fetch: fetchGithubRepositories},
	{Name: "hackernews_comment", Label: "Hacker News comments", Schedule: "7 */2 * * *", Fetch: fetchHackernewsComments},
	{Name: "hackernews_story", Label: "Hacker News stories", Schedule: "12 */4 * * *", Fetch: fetchHackernewsStories},
	{Name: "mastodon", Label: "Mastodon", Schedule: "12 17 * * *", Fetch: fetchToots},
	{Name: "medium", Label: "Medium", Schedule: "27 17 * * 1", Fetch: fetchMediumArticles, Missing: func(c *Config) string {
		if c.RapidApiKey == "" {
			return "RAPID_API_KEY"
		}
		return ""
	}},
	{Name: "reddit", Label: "Reddit", Schedule: "2 17 * * *", Fetch: fetchRedditPosts},
	{Name: "stackoverflow", Label: "Stack Overflow", Schedule: "2 17 * * *", Fetch: fetchQuestions},
	{Name: "twitter", Label: "Twitter", Schedule: "7 17 * * *", Fetch: fetchTweets, Missing: func(c *Config) string {
		if c.TwitterBearerToken == "" {
			return "TWITTER_BEARER_TOKEN"
		}
		return ""
	}},
}

// responseError is a response without a successful status.
type responseError struct {
	Host   string
	Status string
	Code   int
	Body   string
}

func (e *responseError) Error() string {
	return fmt.Sprintf("%s answered %s", e.Host, e.Status)
}

// getJSON requests url and decodes its JSON response into result. Any other
// response is an error, so a blocked request isn't taken for an empty result.
func (f *Fetcher) getJSON(ctx context.Context, url string, query map[string]string, headers map[string]string, result any) error {
	response, err := resty.NewWithClient(f.HTTP).R().
		SetContext(ctx).
		SetQueryParams(query).
		SetHeaders(headers).
		SetResult(result).
		Get(url)
	if err != nil {
		return err
	}
	if !response.IsSuccess() {
		return &responseError{
			Host:   response.Request.RawRequest.URL.Host,
			Status: response.Status(),
			Code:   response.StatusCode(),
			Body:   response.String(),
		}
	}
	if contentType := response.Header().Get("Content-Type"); !resty.IsJSONType(contentType) {
		return fmt.Errorf("%s answered with %q instead of JSON", response.Request.RawRequest.URL.Host, contentType)
	}
	return nil
}

// slackTimestamp formats t for an attachment, which leaves out an empty one.
func slackTimestamp(t time.Time) json.Number {
	if utc(t) == nil {
		return ""
	}
	return json.Number(strconv.FormatInt(t.Unix(), 10))
}

func htmlToMarkdown(html string) string {
	markdown, err := md.NewConverter("", true, nil).ConvertString(html)
	if err != nil {
		return html
	}
	return strings.ReplaceAll(markdown, "\\*", "*")
}
