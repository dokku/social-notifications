package main

import (
	"context"
	"strconv"
	"time"

	"github.com/slack-go/slack"
)

var githubIconURL = "https://emoji.slack-edge.com/T085AJH3L/github/eeab46c8e8ba02f7.png"

// githubMaxPages is how many pages of 100 a search can return.
const githubMaxPages = 10

type GithubResponse struct {
	TotalCount        int                    `json:"total_count"`
	IncompleteResults bool                   `json:"incomplete_results"`
	Items             []GithubRepositoryItem `json:"items"`
}

type GithubRepositoryItem struct {
	ID                       int            `json:"id"`
	NodeID                   string         `json:"node_id"`
	Name                     string         `json:"name"`
	FullName                 string         `json:"full_name"`
	Private                  bool           `json:"private"`
	Owner                    GithubUserItem `json:"owner"`
	HTMLURL                  string         `json:"html_url"`
	Description              interface{}    `json:"description"`
	Fork                     bool           `json:"fork"`
	URL                      string         `json:"url"`
	ForksURL                 string         `json:"forks_url"`
	KeysURL                  string         `json:"keys_url"`
	CollaboratorsURL         string         `json:"collaborators_url"`
	TeamsURL                 string         `json:"teams_url"`
	HooksURL                 string         `json:"hooks_url"`
	IssueEventsURL           string         `json:"issue_events_url"`
	EventsURL                string         `json:"events_url"`
	AssigneesURL             string         `json:"assignees_url"`
	BranchesURL              string         `json:"branches_url"`
	TagsURL                  string         `json:"tags_url"`
	BlobsURL                 string         `json:"blobs_url"`
	GitTagsURL               string         `json:"git_tags_url"`
	GitRefsURL               string         `json:"git_refs_url"`
	TreesURL                 string         `json:"trees_url"`
	StatusesURL              string         `json:"statuses_url"`
	LanguagesURL             string         `json:"languages_url"`
	StargazersURL            string         `json:"stargazers_url"`
	ContributorsURL          string         `json:"contributors_url"`
	SubscribersURL           string         `json:"subscribers_url"`
	SubscriptionURL          string         `json:"subscription_url"`
	CommitsURL               string         `json:"commits_url"`
	GitCommitsURL            string         `json:"git_commits_url"`
	CommentsURL              string         `json:"comments_url"`
	IssueCommentURL          string         `json:"issue_comment_url"`
	ContentsURL              string         `json:"contents_url"`
	CompareURL               string         `json:"compare_url"`
	MergesURL                string         `json:"merges_url"`
	ArchiveURL               string         `json:"archive_url"`
	DownloadsURL             string         `json:"downloads_url"`
	IssuesURL                string         `json:"issues_url"`
	PullsURL                 string         `json:"pulls_url"`
	MilestonesURL            string         `json:"milestones_url"`
	NotificationsURL         string         `json:"notifications_url"`
	LabelsURL                string         `json:"labels_url"`
	ReleasesURL              string         `json:"releases_url"`
	DeploymentsURL           string         `json:"deployments_url"`
	CreatedAt                time.Time      `json:"created_at"`
	UpdatedAt                time.Time      `json:"updated_at"`
	PushedAt                 time.Time      `json:"pushed_at"`
	GitURL                   string         `json:"git_url"`
	SSHURL                   string         `json:"ssh_url"`
	CloneURL                 string         `json:"clone_url"`
	SvnURL                   string         `json:"svn_url"`
	Homepage                 interface{}    `json:"homepage"`
	Size                     int            `json:"size"`
	StargazersCount          int            `json:"stargazers_count"`
	WatchersCount            int            `json:"watchers_count"`
	Language                 string         `json:"language"`
	HasIssues                bool           `json:"has_issues"`
	HasProjects              bool           `json:"has_projects"`
	HasDownloads             bool           `json:"has_downloads"`
	HasWiki                  bool           `json:"has_wiki"`
	HasPages                 bool           `json:"has_pages"`
	HasDiscussions           bool           `json:"has_discussions"`
	ForksCount               int            `json:"forks_count"`
	MirrorURL                interface{}    `json:"mirror_url"`
	Archived                 bool           `json:"archived"`
	Disabled                 bool           `json:"disabled"`
	OpenIssuesCount          int            `json:"open_issues_count"`
	License                  interface{}    `json:"license"`
	AllowForking             bool           `json:"allow_forking"`
	IsTemplate               bool           `json:"is_template"`
	WebCommitSignoffRequired bool           `json:"web_commit_signoff_required"`
	Topics                   []interface{}  `json:"topics"`
	Visibility               string         `json:"visibility"`
	Forks                    int            `json:"forks"`
	OpenIssues               int            `json:"open_issues"`
	Watchers                 int            `json:"watchers"`
	DefaultBranch            string         `json:"default_branch"`
	Score                    float64        `json:"score"`
}

type GithubUserItem struct {
	Login             string `json:"login"`
	ID                int    `json:"id"`
	NodeID            string `json:"node_id"`
	AvatarURL         string `json:"avatar_url"`
	GravatarID        string `json:"gravatar_id"`
	URL               string `json:"url"`
	HTMLURL           string `json:"html_url"`
	FollowersURL      string `json:"followers_url"`
	FollowingURL      string `json:"following_url"`
	GistsURL          string `json:"gists_url"`
	StarredURL        string `json:"starred_url"`
	SubscriptionsURL  string `json:"subscriptions_url"`
	OrganizationsURL  string `json:"organizations_url"`
	ReposURL          string `json:"repos_url"`
	EventsURL         string `json:"events_url"`
	ReceivedEventsURL string `json:"received_events_url"`
	Type              string `json:"type"`
	SiteAdmin         bool   `json:"site_admin"`
}

func fetchGithubRepositories(ctx context.Context, f *Fetcher) ([]Candidate, error) {
	var candidates []Candidate
	for page := 1; page <= githubMaxPages; page++ {
		var response GithubResponse
		err := f.getJSON(ctx, "https://api.github.com/search/repositories", map[string]string{
			"q":        f.Config.Tag,
			"per_page": "100",
			"page":     strconv.Itoa(page),
			"sort":     "updated",
		}, nil, &response)
		if err != nil {
			return candidates, err
		}
		if len(response.Items) == 0 {
			break
		}

		for _, result := range response.Items {
			candidates = append(candidates, githubCandidate(result))
		}
	}
	return candidates, nil
}

func githubCandidate(result GithubRepositoryItem) Candidate {
	description, _ := result.Description.(string)
	return Candidate{
		ExternalID:  strconv.Itoa(result.ID),
		Title:       result.FullName,
		URL:         result.HTMLURL,
		Author:      result.Owner.Login,
		Body:        description,
		PublishedAt: result.CreatedAt,
		Message: SlackMessage{
			Text:      "New repository on <" + result.HTMLURL + "|Github>",
			Username:  "Github Repository Notifications",
			IconEmoji: ":github:",
			Attachment: slack.Attachment{
				Color:      "#36a64f",
				Fallback:   "New repository on Github!",
				AuthorName: result.Owner.Login,
				AuthorIcon: result.Owner.AvatarURL,
				AuthorLink: result.Owner.HTMLURL,
				Title:      result.FullName,
				TitleLink:  result.HTMLURL,
				Footer:     "Github Repository Notification",
				FooterIcon: githubIconURL,
				Ts:         slackTimestamp(result.CreatedAt),
				Fields: []slack.AttachmentField{
					{Title: "Language", Value: result.Language, Short: true},
				},
			},
		},
	}
}
