package main

import (
	"context"
	"fmt"
	"time"

	"github.com/slack-go/slack"
)

var mastodonIconURL = "https://emoji.slack-edge.com/T085AJH3L/mastodon/18ff0c46d671d904.png"

type MastodonTootResult struct {
	ID                 string      `json:"id"`
	CreatedAt          time.Time   `json:"created_at"`
	InReplyToID        interface{} `json:"in_reply_to_id"`
	InReplyToAccountID interface{} `json:"in_reply_to_account_id"`
	Sensitive          bool        `json:"sensitive"`
	SpoilerText        string      `json:"spoiler_text"`
	Visibility         string      `json:"visibility"`
	Language           string      `json:"language"`
	URI                string      `json:"uri"`
	URL                string      `json:"url"`
	RepliesCount       int         `json:"replies_count"`
	ReblogsCount       int         `json:"reblogs_count"`
	FavouritesCount    int         `json:"favourites_count"`
	EditedAt           interface{} `json:"edited_at"`
	Content            string      `json:"content"`
	Reblog             interface{} `json:"reblog"`
	Account            struct {
		ID             string        `json:"id"`
		Username       string        `json:"username"`
		Acct           string        `json:"acct"`
		DisplayName    string        `json:"display_name"`
		Locked         bool          `json:"locked"`
		Bot            bool          `json:"bot"`
		Discoverable   bool          `json:"discoverable"`
		Group          bool          `json:"group"`
		CreatedAt      time.Time     `json:"created_at"`
		Note           string        `json:"note"`
		URL            string        `json:"url"`
		Avatar         string        `json:"avatar"`
		AvatarStatic   string        `json:"avatar_static"`
		Header         string        `json:"header"`
		HeaderStatic   string        `json:"header_static"`
		FollowersCount int           `json:"followers_count"`
		FollowingCount int           `json:"following_count"`
		StatusesCount  int           `json:"statuses_count"`
		LastStatusAt   string        `json:"last_status_at"`
		Emojis         []interface{} `json:"emojis"`
		Fields         []struct {
			Name       string    `json:"name"`
			Value      string    `json:"value"`
			VerifiedAt time.Time `json:"verified_at"`
		} `json:"fields"`
	} `json:"account"`
	MediaAttachments []interface{} `json:"media_attachments"`
	Mentions         []interface{} `json:"mentions"`
	Tags             []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"tags"`
	Emojis []interface{} `json:"emojis"`
	Card   interface{}   `json:"card"`
	Poll   interface{}   `json:"poll"`
}

func fetchToots(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	var response []MastodonTootResult
	if err := f.getJSON(ctx, fmt.Sprintf("http://mastodon.social/api/v1/timelines/tag/%s", f.Config.Tag), nil, nil, &response); err != nil {
		return nil, err
	}

	var candidates []Candidate
	for _, result := range response {
		candidates = append(candidates, mastodonCandidate(result))
	}
	return candidates, nil
}

func mastodonCandidate(result MastodonTootResult) Candidate {
	markdown := htmlToMarkdown(result.Content)
	return Candidate{
		ExternalID:  result.ID,
		Title:       "Toot by " + result.Account.Acct,
		URL:         result.URL,
		Author:      result.Account.Acct,
		Body:        markdown,
		Language:    result.Language,
		PublishedAt: result.CreatedAt,
		Message: SlackMessage{
			Text:      "New toot on <" + result.URL + "|Mastodon>",
			Username:  "Mastodon Toot Notifications",
			IconEmoji: ":mastodon:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New toot on Mastodon!",
				AuthorName: result.Account.Acct,
				AuthorLink: result.Account.URL,
				Title:      "New toot on Mastodon!",
				TitleLink:  result.URL,
				Text:       markdown,
				MarkdownIn: []string{"text"},
				Footer:     "Mastodon Toot Notification",
				FooterIcon: mastodonIconURL,
				Ts:         slackTimestamp(result.CreatedAt),
			},
		},
	}
}
