package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/slack-go/slack"
)

var redditHeaders = map[string]string{
	"authority":                 "www.reddit.com",
	"pragma":                    "no-cache",
	"cache-control":             "no-cache",
	"sec-ch-ua":                 `"Google Chrome";v="89", "Chromium";v="89", ";Not A Brand";v="99"`,
	"sec-ch-ua-mobile":          "?0",
	"upgrade-insecure-requests": "1",
	"user-agent":                "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/89.0.4389.90 Safari/537.36",
	"accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.9",
	"dnt":                       "1",
	"sec-fetch-site":            "none",
	"sec-fetch-mode":            "navigate",
	"sec-fetch-user":            "?1",
	"sec-fetch-dest":            "document",
	"accept-language":           "en-GB,en;q=0.9",
}

func fetchRedditPosts(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	urls := []string{
		fmt.Sprintf("https://www.reddit.com/r/%s/new.json?limit=100", f.Config.Tag),
		fmt.Sprintf("https://www.reddit.com/search.json?q=%s&type=comment&sort=updated?limit=100", f.Config.Tag),
	}

	var candidates []Candidate
	var errs []error
	for _, url := range urls {
		var response RedditResponse
		if err := f.getJSON(ctx, url, nil, redditHeaders, &response); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, result := range response.Data.Children {
			candidates = append(candidates, redditCandidate(result))
		}
	}
	return candidates, errors.Join(errs...)
}

func redditCandidate(result RedditPostResult) Candidate {
	post := result.Data
	publishedAt := time.Unix(int64(post.CreatedUtc), 0)
	return Candidate{
		ExternalID:  post.ID,
		Title:       post.Title,
		URL:         post.URL,
		Author:      post.Author,
		Body:        post.Selftext,
		PublishedAt: publishedAt,
		Message: SlackMessage{
			Text:      "New post on <" + post.URL + "|Reddit>",
			Username:  "Reddit Post Notifications",
			IconEmoji: ":reddit:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New post on Reddit!",
				AuthorName: post.Author,
				AuthorLink: fmt.Sprintf("https://www.reddit.com/user/%s", post.Author),
				Title:      post.Title,
				TitleLink:  post.URL,
				Text:       post.Selftext,
				Footer:     "Reddit Post Notification",
				FooterIcon: redditIconURL,
				Ts:         slackTimestamp(publishedAt),
			},
		},
	}
}
