package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// detailsBatch is how many items of a service are looked up at a time.
const detailsBatch = 50

// detailSource looks up items that were stored with nothing but their ID.
type detailSource struct {
	service string
	// unavailable is the title of an item that was deleted or made private.
	unavailable string
	// publishedAt reads the time from an ID, for services that keep it there.
	publishedAt func(id int64) time.Time
	// lookup passes each item to found, with nil for an unavailable one.
	lookup func(ctx context.Context, f *Fetcher, ids []string, found func(id string, candidate *Candidate) error) error
}

var detailSources = []detailSource{
	{service: "hackernews_comment", unavailable: "Unavailable comment", lookup: lookupHackernewsComments},
	{service: "mastodon", unavailable: "Unavailable toot", lookup: eachID(lookupToot), publishedAt: func(id int64) time.Time {
		return time.UnixMilli(id >> 16)
	}},
	{service: "twitter", unavailable: "Unavailable tweet", lookup: eachID(lookupTweet), publishedAt: tweetTime},
}

// FillDetails looks up the next imported items without a title. It reports
// whether there may be more of them to look up right away.
func (a *App) FillDetails(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	more := false
	var errs []error
	for _, source := range detailSources {
		var ids []string
		err := a.DB.Model(&Mention{}).Where("imported AND title = '' AND service = ?", source.service).
			Order("id DESC").Limit(detailsBatch).Pluck("external_id", &ids).Error
		if err == nil && len(ids) > 0 {
			err = source.lookup(ctx, &Fetcher{Config: a.Config, HTTP: a.HTTP}, ids, func(id string, candidate *Candidate) error {
				return a.saveDetails(source, id, candidate)
			})
			more = more || err == nil
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", source.service, err))
		}
	}
	return more && ctx.Err() == nil, errors.Join(errs...)
}

func (a *App) saveDetails(source detailSource, id string, candidate *Candidate) error {
	if candidate == nil {
		candidate = &Candidate{Title: source.unavailable}
		if number, err := strconv.ParseInt(id, 10, 64); err == nil && source.publishedAt != nil {
			candidate.PublishedAt = source.publishedAt(number)
		}
	}

	// empty fields are left as they are
	return a.DB.Model(&Mention{}).
		Where("imported AND title = '' AND service = ? AND external_id = ?", source.service, id).
		Updates(Mention{
			Title:       candidate.Title,
			URL:         candidate.URL,
			Author:      candidate.Author,
			Body:        candidate.Body,
			Language:    candidate.Language,
			PublishedAt: utc(candidate.PublishedAt),
		}).Error
}

// eachID makes a lookup of single items into one of several.
func eachID(lookup func(context.Context, *Fetcher, string) (*Candidate, error)) func(context.Context, *Fetcher, []string, func(string, *Candidate) error) error {
	return func(ctx context.Context, f *Fetcher, ids []string, found func(string, *Candidate) error) error {
		for _, id := range ids {
			candidate, err := lookup(ctx, f, id)
			if err != nil {
				return err
			}
			if err := found(id, candidate); err != nil {
				return err
			}
		}
		return nil
	}
}

func lookupHackernewsComments(ctx context.Context, f *Fetcher, ids []string, found func(string, *Candidate) error) error {
	var response HackerNewsResponse
	err := f.getJSON(ctx, "https://hn.algolia.com/api/v1/search", map[string]string{
		"tags":        "comment",
		"filters":     "objectID:" + strings.Join(ids, " OR objectID:"),
		"hitsPerPage": strconv.Itoa(len(ids)),
	}, nil, &response)
	if err != nil {
		return err
	}

	candidates := map[string]*Candidate{}
	for _, result := range response.Hits {
		candidate := hackernewsCommentCandidate(result, f.Config.Tag)
		candidates[result.ObjectID] = &candidate
	}
	for _, id := range ids {
		if err := found(id, candidates[id]); err != nil {
			return err
		}
	}
	return nil
}

func lookupToot(ctx context.Context, f *Fetcher, id string) (*Candidate, error) {
	var result MastodonTootResult
	err := f.getJSON(ctx, "https://mastodon.social/api/v1/statuses/"+id, nil, nil, &result)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	candidate := mastodonCandidate(result)
	return &candidate, nil
}

// tweetEmbed is what Twitter returns for showing a tweet on another site. It
// needs no token and doesn't count towards the API's limits.
type tweetEmbed struct {
	AuthorURL string `json:"author_url"`
	HTML      string `json:"html"`
}

var (
	tweetText = regexp.MustCompile(`(?s)<p(?: lang="([^"]*)")?[^>]*>(.*?)</p>`)
	lineBreak = regexp.MustCompile(`<br\s*/?>`)
	htmlTag   = regexp.MustCompile(`<[^>]*>`)
)

func lookupTweet(ctx context.Context, f *Fetcher, id string) (*Candidate, error) {
	var embed tweetEmbed
	err := f.getJSON(ctx, "https://publish.twitter.com/oembed", map[string]string{
		"url":         "https://twitter.com/i/status/" + id,
		"omit_script": "1",
	}, nil, &embed)
	// any other 403 could mean that the requests are blocked
	var answer *responseError
	private := errors.As(err, &answer) && answer.Code == http.StatusForbidden && strings.Contains(answer.Body, "not authorized to see this status")
	if private || isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	username := path.Base(embed.AuthorURL)
	candidate := &Candidate{
		URL:    fmt.Sprintf("https://twitter.com/%s/status/%s", username, id),
		Author: username,
	}
	if match := tweetText.FindStringSubmatch(embed.HTML); match != nil {
		text := htmlTag.ReplaceAllString(lineBreak.ReplaceAllString(match[2], "\n"), "")
		candidate.Language = match[1]
		candidate.Title = strings.TrimSpace(html.UnescapeString(text))
	}
	if candidate.Title == "" {
		candidate.Title = "Tweet by " + username
	}
	if number, err := strconv.ParseInt(id, 10, 64); err == nil {
		candidate.PublishedAt = tweetTime(number)
	}
	return candidate, nil
}

// tweetTime reads the time a tweet was posted from its ID.
func tweetTime(id int64) time.Time {
	return time.UnixMilli(id>>22 + 1288834974657)
}

func isStatus(err error, code int) bool {
	var answer *responseError
	return errors.As(err, &answer) && answer.Code == code
}
