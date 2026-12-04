package main

import (
	"context"
	"fmt"
	"time"

	"github.com/slack-go/slack"
)

var mediumIconURL = "https://emoji.slack-edge.com/T085AJH3L/medium/ea7124868c6b2c68.png"

type MediumTopFeedsResponse struct {
	Topfeeds []string `json:"topfeeds"`
	Mode     string   `json:"mode"`
	Tag      string   `json:"tag"`
}

type MediumAuthorResult struct {
	TwitterUsername string `json:"twitter_username"`
	Bio             string `json:"bio"`
	TopWriterIn     struct {
	} `json:"top_writer_in"`
	IsSuspended             bool   `json:"is_suspended"`
	Username                string `json:"username"`
	MediumMemberAt          string `json:"medium_member_at"`
	FollowingCount          int    `json:"following_count"`
	FollowersCount          int    `json:"followers_count"`
	IsWriterProgramEnrolled bool   `json:"is_writer_program_enrolled"`
	AllowNotes              bool   `json:"allow_notes"`
	Fullname                string `json:"fullname"`
	ID                      string `json:"id"`
	ImageURL                string `json:"image_url"`
}

type MediumResult struct {
	ID             string   `json:"id"`
	Tags           []string `json:"tags"`
	Claps          int      `json:"claps"`
	LastModifiedAt string   `json:"last_modified_at"`
	PublishedAt    string   `json:"published_at"`
	URL            string   `json:"url"`
	ImageURL       string   `json:"image_url"`
	Lang           string   `json:"lang"`
	PublicationID  string   `json:"publication_id"`
	WordCount      int      `json:"word_count"`
	Title          string   `json:"title"`
	ReadingTime    float64  `json:"reading_time"`
	ResponsesCount int      `json:"responses_count"`
	Voters         int      `json:"voters"`
	Author         string   `json:"author"`
	Subtitle       string   `json:"subtitle"`
}

// getMedium requests a path of the Medium API, which has a small quota.
func getMedium(ctx context.Context, f *Fetcher, path string, result any) error {
	return f.getJSON(ctx, "https://medium2.p.rapidapi.com"+path, nil, map[string]string{
		"X-RapidAPI-Key":  f.Config.RapidApiKey,
		"X-RapidAPI-Host": "medium2.p.rapidapi.com",
	}, result)
}

func fetchMediumArticles(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	var feed MediumTopFeedsResponse
	if err := getMedium(ctx, f, fmt.Sprintf("/topfeeds/%s/new", f.Config.Tag), &feed); err != nil {
		return nil, err
	}

	var candidates []Candidate
	for _, articleID := range feed.Topfeeds {
		seen, err := f.Seen(articleID)
		if err != nil {
			return candidates, err
		}
		if seen {
			continue
		}

		var article MediumResult
		if err := getMedium(ctx, f, "/article/"+articleID, &article); err != nil {
			return candidates, err
		}
		var author MediumAuthorResult
		if err := getMedium(ctx, f, "/user/"+article.Author, &author); err != nil {
			return candidates, err
		}
		candidates = append(candidates, mediumCandidate(articleID, article, author))
	}
	return candidates, nil
}

func mediumCandidate(articleID string, result MediumResult, author MediumAuthorResult) Candidate {
	// an article without a valid time is still worth a notification
	publishedAt, _ := time.Parse("2006-01-02 15:04:05", result.PublishedAt)
	return Candidate{
		ExternalID:  articleID,
		Title:       result.Title,
		URL:         result.URL,
		Author:      author.Username,
		Body:        result.Subtitle,
		Language:    result.Lang,
		PublishedAt: publishedAt,
		Message: SlackMessage{
			Text:      "New article on <" + result.URL + "|Medium>",
			Username:  "Medium Article Notifications",
			IconEmoji: ":medium:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New article on Medium!",
				AuthorName: author.Fullname,
				AuthorLink: fmt.Sprintf("https://medium.com/@%s", author.Username),
				Title:      result.Title,
				TitleLink:  result.URL,
				Footer:     "Medium Article Notification",
				FooterIcon: mediumIconURL,
				Ts:         slackTimestamp(publishedAt),
			},
		},
	}
}
