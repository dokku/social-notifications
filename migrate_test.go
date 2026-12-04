package main

import (
	"errors"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// The models that created the legacy tables, whose names gorm derives.
type (
	DevtoArticle struct {
		ID        int32
		ArticleID int64
		Title     string
	}
	GithubRepository struct {
		ID           int32
		RepositoryID int64
		Title        string
	}
	HackerNewsComment struct {
		ID       int32
		ObjectID string
	}
	HackerNewsStory struct {
		ID       int32
		ObjectID string
		Title    string
	}
	MastodonToot struct {
		ID     int32
		TootID string
	}
	MediumArticle struct {
		ID        int32
		ArticleID string
		Title     string
	}
	Question struct {
		ID    int32
		Title string
	}
	RedditPost struct {
		ID     int32
		PostID string
		Title  string
	}
	TwitterTweet struct {
		ID      int32
		TweetID string
	}
)

func TestLegacyTablesAreImported(t *testing.T) {
	config := testConfig(t)
	old, err := gorm.Open(sqlite.Open(config.DatabaseFile), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rows := []any{
		&DevtoArticle{ArticleID: 1, Title: "T"},
		&GithubRepository{RepositoryID: 2, Title: "a/b"},
		&HackerNewsComment{ObjectID: "3"},
		&HackerNewsStory{ObjectID: "4", Title: "T"},
		&MastodonToot{TootID: "5"},
		&MediumArticle{ArticleID: "6", Title: "T"},
		&MediumArticle{ID: 10}, &MediumArticle{ID: 11}, // saved by failed requests
		&MediumArticle{ArticleID: "6", Title: "again"},
		&Question{ID: 7, Title: "T"},
		&RedditPost{PostID: "8", Title: "T"},
		&TwitterTweet{TweetID: "9"},
	}
	for _, row := range rows {
		if err := old.AutoMigrate(row); err != nil {
			t.Fatal(err)
		}
		if err := old.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	sqlDB, _ := old.DB()
	sqlDB.Close()

	db, err := CreateDB(config)
	if err != nil {
		t.Fatal(err)
	}
	var mentions []Mention
	if err := db.Order("external_id").Find(&mentions).Error; err != nil {
		t.Fatal(err)
	}
	if len(mentions) != len(sources) {
		t.Fatalf("got %d mentions, want one for each of the %d services", len(mentions), len(sources))
	}
	for _, mention := range mentions {
		if !mention.Imported || mention.Status != StatusAccepted || mention.NotifyState != NotifySkipped || mention.FoundAt != nil {
			t.Errorf("unexpected mention %+v", mention)
		}
	}
	if mentions[1].URL != "https://github.com/a/b" || mentions[6].URL != "https://stackoverflow.com/questions/7" {
		t.Errorf("unexpected links %s and %s", mentions[1].URL, mentions[6].URL)
	}
}

func TestDeletedSeedRulesStayDeleted(t *testing.T) {
	app, _ := newTestApp(t)
	var before int64
	app.DB.Model(&Rule{}).Count(&before)
	app.DB.Where("value = ?", "sushi").Delete(&Rule{})

	db, err := CreateDB(app.Config)
	if err != nil {
		t.Fatal(err)
	}
	var after int64
	db.Model(&Rule{}).Count(&after)
	if before != 29 || after != before-1 {
		t.Errorf("got %d rules, then %d", before, after)
	}
}

func TestLockRefusesASecondProcess(t *testing.T) {
	path := testConfig(t).DatabaseFile
	first, err := lockDatabase(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockDatabase(path, 0); !errors.Is(err, errDatabaseInUse) {
		t.Errorf("got %v", err)
	}

	time.AfterFunc(200*time.Millisecond, func() { first.Close() })
	second, err := lockDatabase(path, 5*time.Second)
	if err != nil {
		t.Fatalf("the lock wasn't taken after its release: %v", err)
	}
	second.Close()
}
