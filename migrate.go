package main

import (
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// legacyTable is a table that held the items already seen on one service.
// The columns are SQL expressions.
type legacyTable struct {
	table   string
	service string
	id      string
	title   string
	url     string
}

func legacyTables(config *Config) []legacyTable {
	questionURL := "''"
	if config.Site == "" || config.Site == "stackoverflow" {
		questionURL = "'https://stackoverflow.com/questions/' || id"
	}

	return []legacyTable{
		{"devto_articles", "devto", "article_id", "title", "''"},
		{"github_repositories", "github", "repository_id", "title", "'https://github.com/' || title"},
		{"hacker_news_comments", "hackernews_comment", "object_id", "''", "'https://news.ycombinator.com/item?id=' || object_id"},
		{"hacker_news_stories", "hackernews_story", "object_id", "title", "'https://news.ycombinator.com/item?id=' || object_id"},
		{"mastodon_toots", "mastodon", "toot_id", "''", "''"},
		{"medium_articles", "medium", "article_id", "title", "'https://medium.com/p/' || article_id"},
		{"questions", "stackoverflow", "id", "title", questionURL},
		{"reddit_posts", "reddit", "post_id", "title", "'https://www.reddit.com/comments/' || post_id"},
		{"twitter_tweets", "twitter", "tweet_id", "''", "'https://twitter.com/i/status/' || tweet_id"},
	}
}

// migrateData applies each one-time data change that hasn't been applied.
func migrateData(db *gorm.DB, config *Config) error {
	steps := []struct {
		name string
		run  func(*gorm.DB) error
	}{
		{"import-legacy-tables", func(tx *gorm.DB) error { return importLegacyTables(tx, config) }},
		{"seed-twitter-rules", seedTwitterRules},
	}

	for _, step := range steps {
		err := db.Transaction(func(tx *gorm.DB) error {
			var count int64
			if err := tx.Model(&DataMigration{}).Where("name = ?", step.name).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return nil
			}
			if err := step.run(tx); err != nil {
				return err
			}
			return tx.Create(&DataMigration{Name: step.name, AppliedAt: time.Now().UTC()}).Error
		})
		if err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
	}

	return nil
}

// importLegacyTables copies the items seen before, so they aren't notified
// again. The old tables are left as they are.
func importLegacyTables(tx *gorm.DB, config *Config) error {
	for _, legacy := range legacyTables(config) {
		if !tx.Migrator().HasTable(legacy.table) {
			continue
		}

		// A failed request could save a row with an empty ID, several times.
		query := fmt.Sprintf(`INSERT OR IGNORE INTO mentions
			(service, external_id, title, url, author, body, language, status, notify_state, notify_error, imported)
			SELECT ?, CAST(%[1]s AS TEXT), %[2]s, %[3]s, '', '', '', ?, ?, '', 1
			FROM %[4]s WHERE CAST(%[1]s AS TEXT) NOT IN ('', '0')`,
			legacy.id, legacy.title, legacy.url, legacy.table)
		if err := tx.Exec(query, legacy.service, StatusAccepted, NotifySkipped).Error; err != nil {
			return fmt.Errorf("error importing %s: %w", legacy.table, err)
		}
	}

	return nil
}

// seedTwitterRules adds the rules that used to be part of the code.
func seedTwitterRules(tx *gorm.DB) error {
	seeds := []struct {
		action string
		kind   string
		values []string
	}{
		// this is rough but many tweets should be ignored in these languages because they refer to either:
		// - some pop artist's dog (kpop I think)
		// - count dooku (a mispelling from star wars)
		// - something crappy (telegu I believe)
		{ActionIgnore, KindLanguage, []string{"es", "et", "ja", "in", "it"}},
		{ActionIgnore, KindWord, []string{
			"caliphate", "chennai", "chatta", "chettha", "comte", "conde", "disney", "dokkan", "hera", "imarat",
			"isis", "luke", "kadyrov", "movie", "shiseru", "sushi", "tamil", "theatre", "theater", "umarov",
		}},
		{ActionIgnore, KindAuthor, []string{"dokku"}},
		{ActionAllow, KindWord, []string{"caprover", "coolify", "heroku"}},
	}

	var rules []Rule
	for _, seed := range seeds {
		for _, value := range seed.values {
			rules = append(rules, Rule{Service: "twitter", Action: seed.action, Kind: seed.kind, Value: value, Enabled: true})
		}
	}

	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rules).Error
}
