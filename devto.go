package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/slack-go/slack"
)

var devtoIconURL = "https://emoji.slack-edge.com/T085AJH3L/devto-rainbow/387781e03f7a17fe.png"

type DevtoResponse []DevtoArticleResult

type DevtoArticleResult struct {
	TypeOf                 string     `json:"type_of"`
	ID                     int        `json:"id"`
	Title                  string     `json:"title"`
	Description            string     `json:"description"`
	ReadablePublishDate    string     `json:"readable_publish_date"`
	Slug                   string     `json:"slug"`
	Path                   string     `json:"path"`
	URL                    string     `json:"url"`
	CommentsCount          int        `json:"comments_count"`
	PublicReactionsCount   int        `json:"public_reactions_count"`
	CollectionID           int        `json:"collection_id"`
	PublishedTimestamp     time.Time  `json:"published_timestamp"`
	PositiveReactionsCount int        `json:"positive_reactions_count"`
	CoverImage             string     `json:"cover_image"`
	SocialImage            string     `json:"social_image"`
	CanonicalURL           string     `json:"canonical_url"`
	CreatedAt              time.Time  `json:"created_at"`
	EditedAt               *time.Time `json:"edited_at"`
	CrosspostedAt          *time.Time `json:"crossposted_at"`
	PublishedAt            time.Time  `json:"published_at"`
	LastCommentAt          time.Time  `json:"last_comment_at"`
	ReadingTimeMinutes     int        `json:"reading_time_minutes"`
	TagList                []string   `json:"tag_list"`
	Tags                   string     `json:"tags"`
	User                   struct {
		Name            string `json:"name"`
		Username        string `json:"username"`
		TwitterUsername string `json:"twitter_username"`
		GithubUsername  string `json:"github_username"`
		UserID          int    `json:"user_id"`
		WebsiteURL      string `json:"website_url"`
		ProfileImage    string `json:"profile_image"`
		ProfileImage90  string `json:"profile_image_90"`
	} `json:"user"`
	Organization struct {
		Name           string `json:"name"`
		Username       string `json:"username"`
		Slug           string `json:"slug"`
		ProfileImage   string `json:"profile_image"`
		ProfileImage90 string `json:"profile_image_90"`
	} `json:"organization"`
	FlareTag struct {
		Name         string `json:"name"`
		BgColorHex   string `json:"bg_color_hex"`
		TextColorHex string `json:"text_color_hex"`
	} `json:"flare_tag"`
}

func fetchDevtoArticles(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	var candidates []Candidate
	for page := 1; ; page++ {
		var response DevtoResponse
		err := f.getJSON(ctx, "https://dev.to/api/articles", map[string]string{
			"per_page": "100",
			"page":     strconv.Itoa(page),
			"tag":      f.Config.Tag,
		}, nil, &response)
		if err != nil {
			return candidates, err
		}
		if len(response) == 0 {
			return candidates, nil
		}

		for _, result := range response {
			candidates = append(candidates, devtoCandidate(result))
		}
	}
}

func devtoCandidate(result DevtoArticleResult) Candidate {
	return Candidate{
		ExternalID:  strconv.Itoa(result.ID),
		Title:       result.Title,
		URL:         result.URL,
		Author:      result.User.Username,
		Body:        result.Description,
		PublishedAt: result.CreatedAt,
		Message: SlackMessage{
			Text:      "New article on <" + result.URL + "|Dev.to>",
			Username:  "Dev.to Article Notifications",
			IconEmoji: ":devto-rainbow:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New article on Dev.to!",
				AuthorName: result.User.Username,
				AuthorLink: fmt.Sprintf("https://dev.to/%s", result.User.Username),
				Title:      result.Title,
				TitleLink:  result.URL,
				Footer:     "Dev.to Article Notification",
				FooterIcon: devtoIconURL,
				Ts:         slackTimestamp(result.CreatedAt),
			},
		},
	}
}
