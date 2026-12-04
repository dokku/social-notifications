package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/antihax/optional"
	stackoverflow "github.com/grokify/go-stackoverflow/client"
	"github.com/grokify/go-stackoverflow/util"
	"github.com/slack-go/slack"
)

var stackoverflowIconURL = "https://emoji.slack-edge.com/T085AJH3L/stackoverflow/35cab7f857fa4681.png"

func fetchQuestions(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	site := f.Config.Site
	if site == "" {
		site = util.SiteStackOverflow
	}

	configuration := stackoverflow.NewConfiguration()
	configuration.HTTPClient = f.HTTP
	client := stackoverflow.NewAPIClient(configuration)

	// util.GetQuestionsAll does the same, but panics when a request fails
	var candidates []Candidate
	for page := int32(1); ; page++ {
		response, _, err := client.QuestionsApi.GetQuestions(ctx, site, &stackoverflow.GetQuestionsOpts{
			Tagged:   optional.NewString(f.Config.Tag),
			Page:     optional.NewInt32(page),
			Pagesize: optional.NewInt32(int32(util.PerPageMax)),
			Sort:     optional.NewString("creation"),
			Order:    optional.NewString("asc"),
		})
		if err != nil {
			return candidates, fmt.Errorf("error fetching questions from stackoverflow: %w", err)
		}

		for _, question := range response.Items {
			candidates = append(candidates, questionCandidate(question))
		}
		if !response.HasMore {
			return candidates, nil
		}
	}
}

func questionCandidate(question stackoverflow.Question) Candidate {
	answered := "✅"
	if !question.IsAnswered {
		answered = "🚫"
	}

	publishedAt := time.Unix(int64(question.CreationDate), 0)
	return Candidate{
		ExternalID:  strconv.Itoa(int(question.QuestionId)),
		Title:       question.Title,
		URL:         question.Link,
		Author:      question.Owner.DisplayName,
		PublishedAt: publishedAt,
		Message: SlackMessage{
			Text:      "New question on <" + question.Link + "|StackOverflow>",
			Username:  "Stackoverflow Notification",
			IconEmoji: ":stackoverflow:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New question on StackOverflow!",
				AuthorName: question.Owner.DisplayName,
				AuthorLink: question.Owner.Link,
				AuthorIcon: question.Owner.ProfileImage,
				Title:      question.Title,
				TitleLink:  question.Link,
				Footer:     "Stackoverflow Notification",
				FooterIcon: stackoverflowIconURL,
				Ts:         slackTimestamp(publishedAt),
				Fields: []slack.AttachmentField{
					{Title: "# Views", Value: strconv.Itoa(int(question.ViewCount)), Short: true},
					{Title: "# Answers", Value: strconv.Itoa(int(question.AnswerCount)), Short: true},
					{Title: "Answered", Value: answered, Short: true},
					{Title: "Tags", Value: strings.Join(question.Tags, ", "), Short: true},
				},
			},
		},
	}
}
