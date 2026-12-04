package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/slack-go/slack"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	requestTimeout = 30 * time.Second
	fetchTimeout   = 10 * time.Minute
	notifyTimeout  = 5 * time.Minute
)

// App looks for mentions and notifies Slack about them.
type App struct {
	Config  *Config
	DB      *gorm.DB
	Sources []Source
	HTTP    *http.Client
	// SlackURL replaces the Slack API's address in tests.
	SlackURL string
}

func NewApp(config *Config, db *gorm.DB) *App {
	return &App{
		Config:  config,
		DB:      db,
		Sources: sources,
		HTTP:    &http.Client{Timeout: requestTimeout},
	}
}

func (a *App) source(name string) (Source, bool) {
	for _, source := range a.Sources {
		if source.Name == name {
			return source, true
		}
	}
	return Source{}, false
}

// Run looks for new mentions on one service, notifies Slack and records how it
// went. A cancelled run is recorded as interrupted.
func (a *App) Run(ctx context.Context, source Source, trigger string) (ServiceRun, error) {
	logger := log.WithField("service", source.Name)
	run := ServiceRun{Service: source.Name, Trigger: trigger, StartedAt: time.Now().UTC()}
	if err := a.DB.Create(&run).Error; err != nil {
		return run, fmt.Errorf("error recording run: %w", err)
	}

	logger.Info("Processing service")
	var err error
	if missing := a.missing(source); missing != "" {
		logger.Warnf("No %s specified, skipping", missing)
		run.Result = RunSkipped
		run.Error = missing + " is not set"
	} else {
		err = errors.Join(a.collect(ctx, source, &run), a.SendPending(ctx))
		switch {
		case ctx.Err() != nil:
			run.Result = RunInterrupted
		case err != nil:
			run.Result = RunFailed
			run.Error = err.Error()
		default:
			run.Result = RunOK
		}
	}

	finishedAt := time.Now().UTC()
	run.FinishedAt = &finishedAt
	if saveErr := a.DB.Save(&run).Error; saveErr != nil {
		return run, errors.Join(err, fmt.Errorf("error recording run: %w", saveErr))
	}

	logger.WithFields(log.Fields{
		"result":   run.Result,
		"fetched":  run.Fetched,
		"accepted": run.Accepted,
		"rejected": run.Rejected,
	}).Info("Done with service")
	return run, err
}

func (a *App) missing(source Source) string {
	if source.Missing == nil {
		return ""
	}
	return source.Missing(a.Config)
}

// collect stores every candidate that isn't known yet.
func (a *App) collect(ctx context.Context, source Source, run *ServiceRun) error {
	candidates, fetchErr := a.fetch(ctx, source)
	run.Fetched = len(candidates)

	var rules []Rule
	if err := a.DB.Where("enabled AND service IN ?", []string{"", source.Name}).Order("id").Find(&rules).Error; err != nil {
		return errors.Join(fetchErr, fmt.Errorf("error loading rules: %w", err))
	}

	for _, candidate := range candidates {
		if candidate.ExternalID == "" {
			continue
		}

		status, trace := evaluate(candidate, rules)
		mention := Mention{
			Service:      source.Name,
			ExternalID:   candidate.ExternalID,
			Title:        candidate.Title,
			URL:          candidate.URL,
			Author:       candidate.Author,
			Body:         candidate.Body,
			Language:     candidate.Language,
			PublishedAt:  utc(candidate.PublishedAt),
			FoundAt:      utc(run.StartedAt),
			Status:       status,
			Trace:        trace,
			SlackMessage: &candidate.Message,
			NotifyState:  NotifySkipped,
		}
		if status == StatusAccepted && a.Config.NotifySlack {
			mention.NotifyState = NotifyPending
		}

		result := a.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&mention)
		if result.Error != nil {
			return errors.Join(fetchErr, fmt.Errorf("error storing mention %s: %w", candidate.ExternalID, result.Error))
		}
		if result.RowsAffected == 0 {
			continue
		}
		if status == StatusAccepted {
			run.Accepted++
		} else {
			run.Rejected++
		}
	}

	return fetchErr
}

// fetch asks a source for candidates. A panic there is returned as an error,
// since it would otherwise end the web process.
func (a *App) fetch(ctx context.Context, source Source) (candidates []Candidate, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.WithField("service", source.Name).Errorf("panic: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("panic while fetching: %v", r)
		}
	}()

	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	return source.Fetch(ctx, &Fetcher{
		Config: a.Config,
		HTTP:   a.HTTP,
		Seen: func(externalID string) (bool, error) {
			var count int64
			err := a.DB.Model(&Mention{}).Where("service = ? AND external_id = ?", source.Name, externalID).Count(&count).Error
			return count > 0, err
		},
	})
}

// SendPending posts every accepted mention Slack hasn't received, including
// those an earlier attempt failed to send.
func (a *App) SendPending(ctx context.Context) error {
	if !a.Config.NotifySlack {
		return nil
	}

	var mentions []Mention
	err := a.DB.Where("notify_state = ? AND status = ? AND false_positive_at IS NULL", NotifyPending, StatusAccepted).
		Order("id").Find(&mentions).Error
	if err != nil {
		return fmt.Errorf("error loading pending notifications: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()

	var errs []error
	for _, mention := range mentions {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}

		updates := map[string]any{"notify_state": NotifySent, "notify_error": ""}
		if err := a.notify(ctx, mention); err != nil {
			log.WithError(err).WithField("mention", mention.ID).Error("error notifying slack")
			errs = append(errs, fmt.Errorf("error notifying slack about mention %d: %w", mention.ID, err))
			updates = map[string]any{"notify_error": err.Error()}
		}
		if err := a.DB.Model(&Mention{}).Where("id = ?", mention.ID).Updates(updates).Error; err != nil {
			// without this record the mention would be sent again
			return errors.Join(append(errs, fmt.Errorf("error recording notification: %w", err))...)
		}
	}
	return errors.Join(errs...)
}

func (a *App) notify(ctx context.Context, mention Mention) error {
	if mention.SlackMessage == nil {
		return errors.New("the mention has no slack message")
	}

	message := *mention.SlackMessage
	if a.Config.WebURL != "" {
		message.Attachment.Fields = append(message.Attachment.Fields, slack.AttachmentField{
			Title: "Review",
			Value: fmt.Sprintf("<%s/mentions/%d|Open in the web UI>", strings.TrimRight(a.Config.WebURL, "/"), mention.ID),
			Short: true,
		})
	}

	options := []slack.Option{slack.OptionHTTPClient(a.HTTP)}
	if a.SlackURL != "" {
		options = append(options, slack.OptionAPIURL(a.SlackURL))
	}
	api := slack.New(a.Config.SlackToken, options...)
	post := func() error {
		_, _, err := api.PostMessageContext(ctx, a.Config.SlackChannelID,
			slack.MsgOptionAsUser(false),
			slack.MsgOptionAttachments(message.Attachment),
			slack.MsgOptionIconEmoji(message.IconEmoji),
			slack.MsgOptionText(message.Text, false),
			slack.MsgOptionUsername(message.Username),
			slack.MsgOptionDisableLinkUnfurl(),
		)
		return err
	}

	err := post()
	var limited *slack.RateLimitedError
	if errors.As(err, &limited) {
		select {
		case <-ctx.Done():
			return err
		case <-time.After(limited.RetryAfter):
			return post()
		}
	}
	return err
}
