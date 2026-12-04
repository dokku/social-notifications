package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

var errDatabaseInUse = errors.New("the database is in use by another social-notifications process")

// lockDatabase makes this the only social-notifications process using the
// database, waiting up to wait for another one to finish. The system releases
// the lock when the process exits.
func lockDatabase(databaseFile string, wait time.Duration) (*os.File, error) {
	path := databasePath(databaseFile) + ".lock"
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("error opening lock file: %w", err)
	}

	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, fmt.Errorf("error locking %s: %w", path, err)
		}
		if !time.Now().Before(deadline) {
			f.Close()
			return nil, errDatabaseInUse
		}
		time.Sleep(100 * time.Millisecond)
	}
}
