package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/slack-go/slack"
)

func fetchHackernewsStories(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	return fetchHackernews(ctx, f, "story", hackernewsStoryCandidate)
}

func hackernewsStoryCandidate(result HackerNewsResult, tag string) Candidate {
	link := fmt.Sprintf("https://news.ycombinator.com/item?id=%s", result.ObjectID)
	fields := []slack.AttachmentField{
		{Title: "# Points", Value: strconv.Itoa(result.Points), Short: true},
		{Title: "# Comments", Value: strconv.Itoa(result.NumComments), Short: true},
		{Title: "Type", Value: "📚", Short: true},
	}
	if len(result.HighlightResult.URL.Value) > 0 {
		fields = append(fields, slack.AttachmentField{Title: "Original Link", Value: result.HighlightResult.URL.Value, Short: true})
	}

	highlight := result.HighlightResult
	return Candidate{
		ExternalID:  result.ObjectID,
		Title:       result.Title,
		URL:         link,
		Author:      result.Author,
		Body:        htmlToMarkdown(result.StoryText),
		PublishedAt: result.CreatedAt,
		Checks: slices.Concat(
			exactMatchCheck("link", highlight.URL.MatchedWords, highlight.URL.Value, tag),
			exactMatchCheck("author", highlight.Author.MatchedWords, highlight.Author.Value, tag),
		),
		Message: SlackMessage{
			Text:      "New story on <" + link + "|Hacker News>",
			Username:  "Hacker News Story Notifications",
			IconEmoji: ":hacker-news:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New story on Hacker News!",
				AuthorName: result.Author,
				AuthorLink: fmt.Sprintf("https://news.ycombinator.com/user?id=%s", result.Author),
				Title:      result.Title,
				TitleLink:  link,
				Footer:     "Hacker News Story Notification",
				FooterIcon: hackernewsIconURL,
				Ts:         slackTimestamp(result.CreatedAt),
				Fields:     fields,
			},
		},
	}
}
