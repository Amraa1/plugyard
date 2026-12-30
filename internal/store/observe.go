package store

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type ReadIssue string

const (
	UpgradeRequired ReadIssue = "upgrade"
	NewerRequired   ReadIssue = "newer"
	Unreadable      ReadIssue = "unreadable"
)

// fileURI names a database the way SQLite needs it to obey a mode.
func fileURI(path, query string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	file := filepath.ToSlash(abs)
	if !strings.HasPrefix(file, "/") {
		file = "/" + file
	}
	u := url.URL{Scheme: "file", Path: file, RawQuery: query}
	return u.String(), nil
}

// Observe reads without opening a writer or running migrations. A closed WAL
// database must not acquire new -wal and -shm files just because it was listed.
func Observe(ctx context.Context, path string) (Site, ReadIssue) {
	query := "mode=ro"
	if _, err := os.Stat(path + "-wal"); os.IsNotExist(err) {
		query += "&immutable=1"
	} else if _, err := os.Stat(path + "-shm"); err != nil {
		return Site{}, Unreadable
	}
	dsn, err := fileURI(path, query)
	if err != nil {
		return Site{}, Unreadable
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return Site{}, Unreadable
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Site{}, Unreadable
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return Site{}, Unreadable
	}
	if version > schemaVersion {
		return Site{}, NewerRequired
	}
	if version < schemaVersion {
		if version == 0 {
			return Site{}, Unreadable
		}
		return Site{}, UpgradeRequired
	}
	site, err := readSite(tx)
	if err != nil {
		return Site{Meta: site.Meta}, Unreadable
	}
	return site, ""
}
