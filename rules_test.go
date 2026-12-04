package main

import (
	"strings"
	"testing"

	"github.com/g8rswimmer/go-twitter/v2"
)

// legacyAccepts is the filter tweets went through before rules were stored in
// the database.
func legacyAccepts(tweet *twitter.TweetDictionary, tag string) bool {
	text := strings.ToLower(tweet.Tweet.Text)
	for _, word := range []string{"caprover", "coolify", "heroku"} {
		if strings.Contains(text, word) {
			return true
		}
	}
	if map[string]bool{"es": true, "et": true, "ja": true, "in": true, "it": true}[tweet.Tweet.Language] {
		return false
	}
	for _, word := range []string{
		"caliphate", "chennai", "chatta", "chettha", "comte", "conde", "disney", "dokkan", "hera", "imarat",
		"isis", "luke", "kadyrov", "movie", "shiseru", "sushi", "tamil", "theatre", "theater", "umarov",
	} {
		if strings.Contains(text, word) {
			return false
		}
	}
	if tweet.Author.UserName == "dokku" ||
		strings.Contains(strings.ToLower(tweet.Author.UserName), tag) ||
		strings.Contains(strings.ToLower(tweet.Author.Name), tag) {
		return false
	}
	for _, mention := range tweet.Mentions {
		if strings.Contains(strings.ToLower(mention.User.UserName), tag) || strings.Contains(strings.ToLower(mention.User.Name), tag) {
			return false
		}
	}
	for _, reference := range tweet.ReferencedTweets {
		if reference.Reference.Type == "retweeted" {
			return false
		}
	}
	return true
}

func TestTwitterDecisionsAreUnchanged(t *testing.T) {
	app, _ := newTestApp(t)
	var rules []Rule
	if err := app.DB.Find(&rules).Error; err != nil {
		t.Fatal(err)
	}

	user := func(username string, name string) *twitter.UserObj {
		return &twitter.UserObj{UserName: username, Name: name}
	}
	texts := []string{"I like dokku", "dokku and HEROKU", "dokku at the movie", "heroku movie", "Tamil dokku", "theory", "there", "coolify"}
	languages := []string{"en", "fr", "ja", "in", ""}
	authors := []*twitter.UserObj{user("someone", "Some One"), user("dokku", "Dokku"), user("DokkuFan", "Fan"), user("fan", "Dokku Fan")}
	mentions := [][]*twitter.TweetMention{nil, {{User: user("dokku", "")}}, {{User: user("x", "Mr Dokku")}}, {{User: user("x", "y")}}}
	references := [][]*twitter.TweetReference{
		nil,
		{{Reference: &twitter.TweetReferencedTweetObj{Type: "retweeted"}}},
		{{Reference: &twitter.TweetReferencedTweetObj{Type: "quoted"}}},
	}

	accepted, rejected := 0, 0
	for _, text := range texts {
		for _, language := range languages {
			for _, author := range authors {
				for _, mention := range mentions {
					for _, reference := range references {
						tweet := &twitter.TweetDictionary{
							Tweet:  twitter.TweetObj{ID: "1", Text: text, Language: language},
							Author: author, Mentions: mention, ReferencedTweets: reference,
						}
						status, trace := evaluate(tweetCandidate(tweet, "dokku"), rules)
						want := legacyAccepts(tweet, "dokku")
						if (status == StatusAccepted) != want {
							t.Fatalf("%q in %q by %s: got %s, want accepted = %v, trace %+v", text, language, author.UserName, status, want, trace)
						}
						if want {
							accepted++
						} else {
							rejected++
						}
					}
				}
			}
		}
	}
	if accepted == 0 || rejected == 0 {
		t.Fatalf("the cases don't cover both decisions: %d accepted, %d rejected", accepted, rejected)
	}
}

func TestEvaluateRecordsEveryCheck(t *testing.T) {
	c := Candidate{Title: "A movie about heroku", Author: "Someone", Checks: []CheckResult{{Check: "built in", Outcome: OutcomePass}}}
	rules := []Rule{
		{ID: 1, Action: ActionIgnore, Kind: KindWord, Value: "movie"},
		{ID: 2, Action: ActionIgnore, Kind: KindWord, Value: "sushi"},
		{ID: 3, Action: ActionIgnore, Kind: KindAuthor, Value: "someone"},
	}

	status, trace := evaluate(c, rules)
	if status != StatusRejected || len(trace) != 3 {
		t.Fatalf("got %s with %+v", status, trace)
	}
	if words := trace[0]; words.Detail != "Matched movie" || len(words.Checked) != 2 || len(words.RuleIDs) != 1 || words.RuleIDs[0] != 1 {
		t.Errorf("unexpected word result %+v", words)
	}

	status, trace = evaluate(c, append(rules, Rule{ID: 4, Action: ActionAllow, Kind: KindWord, Value: "Heroku"}))
	if status != StatusAccepted || len(trace) != 4 {
		t.Errorf("an allow rule should win and keep the full trace, got %s with %+v", status, trace)
	}

	status, trace = evaluate(Candidate{Title: "x"}, nil)
	if status != StatusAccepted || len(trace) != 0 {
		t.Errorf("without rules got %s with %+v", status, trace)
	}
}
