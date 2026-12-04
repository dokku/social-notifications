package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/g8rswimmer/go-twitter/v2"
	"github.com/slack-go/slack"
)

var twitterIconURL = "https://emoji.slack-edge.com/T085AJH3L/twitter/290f7fdbde70c82d.png"

type authorize struct {
	Token string
}

func (a authorize) Add(req *http.Request) {
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", a.Token))
}

func fetchTweets(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	client := &twitter.Client{
		Authorizer: authorize{
			Token: f.Config.TwitterBearerToken,
		},
		Client: f.HTTP,
		Host:   "https://api.twitter.com",
	}

	// search for all tweets in the last day, with a max of 100
	// we'll ignore pagination for now since its unlikely to be needed for dokku...
	opts := twitter.TweetRecentSearchOpts{
		MaxResults: 100,
		Expansions: []twitter.Expansion{
			twitter.ExpansionEntitiesMentionsUserName,
			twitter.ExpansionAuthorID,
			twitter.ExpansionReferencedTweetsID,
		},
		StartTime: time.Now().AddDate(0, 0, -1),
		TweetFields: []twitter.TweetField{
			twitter.TweetFieldCreatedAt,
			twitter.TweetFieldConversationID,
			twitter.TweetFieldAttachments,
			twitter.TweetFieldLanguage,
		},
	}

	response, err := client.TweetRecentSearch(ctx, f.Config.Tag, opts)
	if err != nil {
		return nil, fmt.Errorf("tweet lookup error: %w", err)
	}

	var candidates []Candidate
	for _, tweet := range response.Raw.TweetDictionaries() {
		candidates = append(candidates, tweetCandidate(tweet, f.Config.Tag))
	}
	return candidates, nil
}

func tweetCandidate(tweet *twitter.TweetDictionary, tag string) Candidate {
	// the author is missing when the api doesn't return the user
	var username, name string
	if tweet.Author != nil {
		username, name = tweet.Author.UserName, tweet.Author.Name
	}

	// a tweet without a valid time is still worth a notification
	publishedAt, _ := time.Parse(time.RFC3339, tweet.Tweet.CreatedAt)
	link := fmt.Sprintf("https://twitter.com/%s/status/%s", username, tweet.Tweet.ID)
	if username == "" {
		link = fmt.Sprintf("https://twitter.com/i/status/%s", tweet.Tweet.ID)
	}

	return Candidate{
		ExternalID:  tweet.Tweet.ID,
		Title:       tweet.Tweet.Text,
		URL:         link,
		Author:      username,
		Language:    tweet.Tweet.Language,
		PublishedAt: publishedAt,
		Checks:      tweetChecks(tweet, username, name, tag),
		Message: SlackMessage{
			Text:      "New tweet on <" + link + "|Twitter>",
			Username:  "Twitter Tweet Notifications",
			IconEmoji: ":twitter:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New tweet on Twitter!",
				AuthorName: username,
				AuthorLink: fmt.Sprintf("https://twitter.com/%s", username),
				Title:      tweet.Tweet.Text,
				TitleLink:  link,
				Footer:     "Twitter Tweet Notification",
				FooterIcon: twitterIconURL,
				Ts:         slackTimestamp(publishedAt),
			},
		},
	}
}

func tweetChecks(tweet *twitter.TweetDictionary, username string, name string, tag string) []CheckResult {
	hasTag := func(values ...string) bool {
		for _, value := range values {
			if strings.Contains(strings.ToLower(value), tag) {
				return true
			}
		}
		return false
	}
	check := func(label string, rejected bool, found string, notFound string) CheckResult {
		if rejected {
			return CheckResult{Check: label, Outcome: OutcomeReject, Detail: found}
		}
		return CheckResult{Check: label, Outcome: OutcomePass, Detail: notFound}
	}

	mentioned := false
	for _, mention := range tweet.Mentions {
		if mention.User != nil && hasTag(mention.User.UserName, mention.User.Name) {
			mentioned = true
		}
	}

	retweet := false
	for _, reference := range tweet.ReferencedTweets {
		if reference.Reference != nil && reference.Reference.Type == "retweeted" {
			retweet = true
		}
	}

	return []CheckResult{
		check("Tag in the author's name", hasTag(username, name), "Found", "Not found"),
		check("Tag in a mentioned user's name", mentioned, "Found", "Not found"),
		check("Retweet", retweet, "Yes", "No"),
	}
}
