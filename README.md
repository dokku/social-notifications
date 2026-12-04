# social-notifications

A simple project that listens to specific words across the web and sends notifications about them to slack.

## Config

| Variable | Description |
| --- | --- |
| `DATABASE_FILE` | Path to the SQLite database. |
| `LITESTREAM_ACCESS_KEY_ID` | Access key for the Litestream replica. |
| `LITESTREAM_REPLICA_URL` | Where Litestream replicates the database. |
| `LITESTREAM_SECRET_ACCESS_KEY` | Secret key for the Litestream replica. |
| `LOG_FORMAT` | Set to `json` for JSON logs. |
| `NOTIFY_SLACK` | Set to `true` to notify Slack. |
| `PORT` | Port of the web UI. Defaults to `8080`. |
| `RAPID_API_KEY` | Required for Medium. |
| `SITE` | Stack Exchange site to search. Defaults to Stack Overflow. |
| `SLACK_CHANNEL_ID` | Required. |
| `SLACK_TOKEN` | Required. |
| `TAG` | Required. The word to look for. |
| `TWITTER_BEARER_TOKEN` | Required for Twitter. |
| `TZ` | Time zone of the schedules and of the times in the web UI. |
| `WEB_PASSWORD` | Required for the web UI. |
| `WEB_URL` | Address of the web UI. When set, Slack messages link to it. |
| `WEB_USERNAME` | Required for the web UI. |

## Usage

```shell
# serve the web UI and check every service on its schedule
social-notifications web

# check all configured services once
social-notifications

# check a single service once
social-notifications --services github

# disable notifications (useful when building the database for the first time)
social-notifications --notify-slack=false
```

Only one process can use the database at a time, so the one-off commands don't work while the web UI is running. Use "Run now" in the web UI instead.

## Web UI

The web UI is protected by basic auth. `/healthz` is the only page that doesn't need it.

- Mentions shows everything that was found, along with the result of each filter check. Accepted mentions can be marked as false positives, and rejected ones can be accepted, which notifies Slack.
- Rules lists the words, authors and languages to ignore or allow, for one service or all of them. An allow rule wins over every ignore rule and over a service's own checks. Changes apply to mentions found afterwards.
- Services shows the schedule and last run of each service, and can run one right away.

## Deployment

The `web` process runs the schedules and is the only one using the database. Zero downtime deploys must be disabled so that the old container stops before the new one starts:

```shell
dokku config:set --no-restart social-notifications WEB_USERNAME=username WEB_PASSWORD=password WEB_URL=https://social-notifications.example.com
dokku checks:disable social-notifications web
dokku letsencrypt:enable social-notifications
```

Dokku doesn't check whether the container started when checks are disabled, so request `/healthz` after a deploy.

## Services

## Devto

Shows posts where the post has the tag.

![devto preview](/images/devto.png)

## Github

Shows results where the repository name contains the tag in the name.

![github preview](/images/github.png)

## Hacker News

Shows results where the story or comment has the tag in the contents, title, or url.

![hackernews preview](/images/hackernews-comment.png)

## Medium

Shows articles where the content has the tag.

![medium preview](/images/medium.png)

## Mastodon

Shows results from mastodon.social where the mastodon content has the tag.

![mastodon preview](/images/mastodon.png)

## Reddit

Shows results where the post is in a particular subreddit.

![reddit preview](/images/reddit.png)

## Stackoverflow

Shows questions where the question has the tag.

![stackoverflow preview](/images/stackoverflow.png)

## Twitter

Shows results where the tweet content has the tag. Retweets, and tweets whose author or mentioned users have the tag in their name, are rejected. The default rules also ignore certain words, authors and languages.

![twitter preview](/images/twitter.png)
