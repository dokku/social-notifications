package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/slack-go/slack"
)

func fetchHackernewsComments(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	return fetchHackernews(ctx, f, "comment", hackernewsCommentCandidate)
}

func hackernewsCommentCandidate(result HackerNewsResult, tag string) Candidate {
	link := fmt.Sprintf("https://news.ycombinator.com/item?id=%s", result.ObjectID)
	fields := []slack.AttachmentField{
		{Title: "Type", Value: "✍️", Short: true},
	}
	if len(result.HighlightResult.URL.Value) > 0 {
		fields = append(fields, slack.AttachmentField{Title: "Original Link", Value: result.HighlightResult.URL.Value, Short: true})
	}

	title := "Comment"
	if result.StoryTitle != "" {
		title = fmt.Sprintf("Comment on %q", result.StoryTitle)
	}

	highlight := result.HighlightResult
	return Candidate{
		ExternalID:  result.ObjectID,
		Title:       title,
		URL:         link,
		Author:      result.Author,
		Body:        htmlToMarkdown(result.CommentText),
		PublishedAt: result.CreatedAt,
		Checks: slices.Concat(
			exactMatchCheck("author", highlight.Author.MatchedWords, highlight.Author.Value, tag),
			exactMatchCheck("comment", highlight.CommentText.MatchedWords, highlight.CommentText.Value, tag),
			exactMatchCheck("story title", highlight.StoryTitle.MatchedWords, highlight.StoryTitle.Value, tag),
			exactMatchCheck("story link", highlight.StoryURL.MatchedWords, highlight.StoryURL.Value, tag),
		),
		Message: SlackMessage{
			Text:      "New comment on <" + link + "|Hacker News>",
			Username:  "Hacker News Comment Notifications",
			IconEmoji: ":hacker-news:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New comment on Hacker News!",
				AuthorName: result.Author,
				AuthorLink: fmt.Sprintf("https://news.ycombinator.com/user?id=%s", result.Author),
				TitleLink:  link,
				Footer:     "Hacker News Comment Notification",
				FooterIcon: hackernewsIconURL,
				Ts:         slackTimestamp(result.CreatedAt),
				Fields:     fields,
			},
		},
	}
}
