package main

import (
	"database/sql"

	_ "modernc.org/sqlite"
)

// The backend owns users and the user library. Manga data lives only in the
// catalog service, so user_library stores just the manga id (no foreign key).
var schemas = []string{
	`CREATE TABLE IF NOT EXISTS users (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		username      TEXT NOT NULL UNIQUE,
		password_hash TEXT NOT NULL,
		created_at    TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`,
	// The primary key (user_id, manga_id) prevents duplicate library entries.
	// version grows by 1 on every progress update, so events can be ordered.
	`CREATE TABLE IF NOT EXISTS user_library (
		user_id         INTEGER NOT NULL REFERENCES users(id),
		manga_id        TEXT    NOT NULL,
		status          TEXT    NOT NULL DEFAULT 'plan-to-read'
		                CHECK (status IN ('plan-to-read', 'reading', 'completed')),
		current_chapter INTEGER NOT NULL DEFAULT 0 CHECK (current_chapter >= 0),
		updated_at      TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP,
		version         INTEGER NOT NULL DEFAULT 1,
		PRIMARY KEY (user_id, manga_id)
	)`,
}

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // single connection: simple and avoids "database is locked"
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return nil, err
	}
	for _, s := range schemas {
		if _, err := db.Exec(s); err != nil {
			return nil, err
		}
	}
	return db, nil
}
