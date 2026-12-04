package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kelseyhightower/envconfig"
	log "github.com/sirupsen/logrus"
	flag "github.com/spf13/pflag"
)

type Config struct {
	DatabaseFile       string `required:"false" split_words:"true"`
	LogFormat          string `required:"false" split_words:"true"`
	NotifySlack        bool   `required:"false" split_words:"true"`
	Port               int    `required:"false" split_words:"true" default:"8080"`
	RapidApiKey        string `required:"false" split_words:"true"`
	Site               string `required:"false" split_words:"true"`
	SlackChannelID     string `required:"true" split_words:"true"`
	SlackToken         string `required:"true" split_words:"true"`
	Tag                string `required:"true" split_words:"true"`
	TwitterBearerToken string `required:"false" split_words:"true"`
	WebPassword        string `required:"false" split_words:"true"`
	WebURL             string `required:"false" split_words:"true"`
	WebUsername        string `required:"false" split_words:"true"`
}

func LoadConfig() *Config {
	var config Config
	err := envconfig.Process("", &config)
	if err != nil {
		panic(err)
	}

	return &config
}

func main() {
	services := flag.String("services", "", "comma-separated list of services to process")
	notifySlack := flag.Bool("notify-slack", true, "whether to notify slack or not")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage:\n  %[1]s [flags]      check the services once\n  %[1]s web [flags]  serve the web UI and check the services on their schedules\n\nFlags:\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	config := LoadConfig()
	if config.LogFormat == "json" {
		log.SetFormatter(&log.JSONFormatter{})
	}

	if !*notifySlack {
		config.NotifySlack = false
	}

	if config.Tag == "" {
		log.Fatal("No TAG environment variable specified")
	}

	var err error
	switch {
	case flag.NArg() == 0:
		err = runOnce(config, *services)
	case flag.NArg() == 1 && flag.Arg(0) == "web":
		err = runWeb(config)
	default:
		err = fmt.Errorf("unknown command %q", strings.Join(flag.Args(), " "))
	}
	if err != nil {
		log.WithError(err).Fatal("error running")
	}
}

// selectSources returns the sources named in a comma-separated list, or all
// of them when it is empty.
func selectSources(all []Source, services string) ([]Source, error) {
	if services == "" {
		return all, nil
	}

	var selected []Source
	for _, name := range strings.Split(services, ",") {
		found := false
		for _, source := range all {
			if source.Name == name {
				selected = append(selected, source)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown service %q", name)
		}
	}
	return selected, nil
}

func runOnce(config *Config, services string) error {
	selected, err := selectSources(sources, services)
	if err != nil {
		return err
	}

	lock, err := lockDatabase(config.DatabaseFile, 0)
	if err != nil {
		return err
	}
	defer lock.Close()

	db, err := CreateDB(config)
	if err != nil {
		return fmt.Errorf("error creating db: %w", err)
	}

	app := NewApp(config, db)
	var errs []error
	for _, source := range selected {
		if _, err := app.Run(context.Background(), source, TriggerCommand); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", source.Name, err))
		}
	}
	return errors.Join(errs...)
}

func runWeb(config *Config) error {
	if config.WebUsername == "" || config.WebPassword == "" {
		return errors.New("WEB_USERNAME and WEB_PASSWORD must be set")
	}

	// the process being replaced may need a moment to stop
	lock, err := lockDatabase(config.DatabaseFile, time.Minute)
	if err != nil {
		return err
	}
	defer lock.Close()

	db, err := CreateDB(config)
	if err != nil {
		return fmt.Errorf("error creating db: %w", err)
	}

	app := NewApp(config, db)
	worker := NewWorker(app)
	handler, err := NewServer(app, worker)
	if err != nil {
		return err
	}
	schedules, err := startSchedules(app, worker)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Work(ctx)
	}()

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", config.Port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.ListenAndServe() }()
	log.WithField("port", config.Port).Info("Serving the web UI")

	select {
	case err := <-serverErr:
		return fmt.Errorf("error serving: %w", err)
	case <-ctx.Done():
	}

	// exiting without an error lets litestream finish replicating
	log.Info("Shutting down")
	schedules.Stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.WithError(err).Warn("error shutting down the server")
	}
	select {
	case <-workerDone:
	case <-shutdownCtx.Done():
		log.Warn("a run didn't stop in time")
	}
	return nil
}
