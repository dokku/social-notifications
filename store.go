package main

import (
	"fmt"
	"time"

	"github.com/slack-go/slack"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	StatusAccepted = "accepted"
	StatusRejected = "rejected"

	// NotifyPending is an accepted mention that Slack hasn't received yet.
	NotifyPending = "pending"
	NotifySent    = "sent"
	// NotifySkipped is a mention that isn't sent: rejected, imported, or
	// found while Slack notifications were off.
	NotifySkipped = "skipped"

	RunOK          = "ok"
	RunFailed      = "failed"
	RunSkipped     = "skipped"
	RunInterrupted = "interrupted"
)

// Mention is one item found on a service, whether or not it passed the
// filters.
type Mention struct {
	ID              uint   `gorm:"primaryKey"`
	Service         string `gorm:"not null;uniqueIndex:idx_mentions_service_external_id"`
	ExternalID      string `gorm:"not null;uniqueIndex:idx_mentions_service_external_id"`
	Title           string
	URL             string
	Author          string
	Body            string
	Language        string
	PublishedAt     *time.Time
	FoundAt         *time.Time `gorm:"index"`
	Status          string     `gorm:"not null;index"`
	FalsePositiveAt *time.Time
	Trace           []CheckResult `gorm:"serializer:json"`
	SlackMessage    *SlackMessage `gorm:"serializer:json"`
	NotifyState     string        `gorm:"not null;index"`
	NotifyError     string
	// Imported is set for rows copied from the tables used before mentions
	// were stored with their details. They have no trace.
	Imported bool `gorm:"not null;default:false"`
}

// SlackMessage is everything needed to post a mention to Slack later.
type SlackMessage struct {
	Text       string           `json:"text"`
	Username   string           `json:"username"`
	IconEmoji  string           `json:"icon_emoji"`
	Attachment slack.Attachment `json:"attachment"`
}

// Rule accepts or rejects mentions. An empty service applies to all of them.
type Rule struct {
	ID        uint   `gorm:"primaryKey"`
	Service   string `gorm:"not null;uniqueIndex:idx_rules_unique"`
	Action    string `gorm:"not null;uniqueIndex:idx_rules_unique"`
	Kind      string `gorm:"not null;uniqueIndex:idx_rules_unique"`
	Value     string `gorm:"not null;uniqueIndex:idx_rules_unique"`
	Enabled   bool   `gorm:"not null"`
	MentionID *uint  `gorm:"index"`
	CreatedAt time.Time
}

// ServiceRun records one attempt to check a service.
type ServiceRun struct {
	ID         uint   `gorm:"primaryKey"`
	Service    string `gorm:"not null;index"`
	Trigger    string `gorm:"not null"`
	StartedAt  time.Time
	FinishedAt *time.Time
	Result     string
	Fetched    int
	Accepted   int
	Rejected   int
	Error      string
}

// DataMigration marks a one-time data change as applied.
type DataMigration struct {
	Name      string `gorm:"primaryKey"`
	AppliedAt time.Time
}

func databasePath(databaseFile string) string {
	if databaseFile == "" {
		return "stackoverflow-notifications.db"
	}
	return databaseFile
}

// CreateDB opens the database and brings its schema and data up to date.
func CreateDB(config *Config) (*gorm.DB, error) {
	dsn := databasePath(config.DatabaseFile) + "?_busy_timeout=5000&_journal_mode=WAL&_synchronous=NORMAL&_txlock=immediate"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
		// Times are compared as text, so they must all be in one zone.
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(&Mention{}, &Rule{}, &ServiceRun{}, &DataMigration{}); err != nil {
		return nil, fmt.Errorf("error migrating schema: %w", err)
	}
	if err := migrateData(db, config); err != nil {
		return nil, fmt.Errorf("error migrating data: %w", err)
	}

	return db, nil
}

// utc returns t for storage, or nil when it isn't set.
func utc(t time.Time) *time.Time {
	if t.IsZero() || t.Unix() <= 0 {
		return nil
	}
	t = t.UTC().Truncate(time.Second)
	return &t
}
