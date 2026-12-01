package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// DB wraps the PostgreSQL connection used for player stats and leaderboards.
type DB struct {
	sql *sql.DB
}

// UserStats represents a player's persisted profile and stats.
type UserStats struct {
	ID               int64  `json:"id"`
	Username         string `json:"username"`
	FurColor         string `json:"furColor"`
	CarrotsCollected int    `json:"carrotsCollected"`
	FirstPlaces      int    `json:"firstPlaces"`
	ShamanSaves      int    `json:"shamanSaves"`
}

// LeaderboardEntry represents a single ranked row on the leaderboard.
type LeaderboardEntry struct {
	Rank        int    `json:"rank"`
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	FurColor    string `json:"furColor"`
	FirstPlaces int    `json:"firstPlaces"`
}

// Open connects to PostgreSQL using databaseURL and ensures the users table exists.
// If databaseURL is empty, it returns (nil, nil) so callers can run without persistence.
func Open(databaseURL string) (*DB, error) {
	if databaseURL == "" {
		return nil, nil
	}

	sqlDB, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	_, err = sqlDB.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id BIGSERIAL PRIMARY KEY,
			username VARCHAR(20) UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			fur_color VARCHAR(7) NOT NULL,
			carrots_collected INTEGER NOT NULL DEFAULT 0,
			first_places INTEGER NOT NULL DEFAULT 0,
			shaman_saves INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ensure users table: %w", err)
	}

	return &DB{sql: sqlDB}, nil
}

// Close closes the underlying database pool.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

// GetUserStats fetches a user's persisted profile and stats by ID.
func (d *DB) GetUserStats(ctx context.Context, userID int64) (*UserStats, error) {
	if d == nil || d.sql == nil {
		return nil, sql.ErrNoRows
	}

	var u UserStats
	err := d.sql.QueryRowContext(ctx, `
		SELECT id, username, fur_color, carrots_collected, first_places, shaman_saves
		FROM users
		WHERE id = $1
	`, userID).Scan(
		&u.ID,
		&u.Username,
		&u.FurColor,
		&u.CarrotsCollected,
		&u.FirstPlaces,
		&u.ShamanSaves,
	)
	if err != nil {
		return nil, err
	}

	return &u, nil
}

// RecordFinish increments carrots_collected and, when isFirstPlace is true, first_places (wins).
func (d *DB) RecordFinish(ctx context.Context, userID int64, isFirstPlace bool) error {
	if d == nil || d.sql == nil || userID <= 0 {
		return nil
	}

	_, err := d.sql.ExecContext(ctx, `
		UPDATE users
		SET carrots_collected = carrots_collected + 1,
		    first_places = first_places + CASE WHEN $2 THEN 1 ELSE 0 END
		WHERE id = $1
	`, userID, isFirstPlace)
	return err
}

// GetLeaderboard returns players ranked by first_places (wins).
func (d *DB) GetLeaderboard(ctx context.Context, limit int) ([]LeaderboardEntry, error) {
	if d == nil || d.sql == nil {
		return []LeaderboardEntry{}, nil
	}
	if limit <= 0 {
		limit = 100
	}

	rows, err := d.sql.QueryContext(ctx, `
		SELECT id, username, fur_color, first_places
		FROM users
		ORDER BY first_places DESC, id ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]LeaderboardEntry, 0)
	rank := 1
	for rows.Next() {
		var entry LeaderboardEntry
		if err := rows.Scan(
			&entry.ID,
			&entry.Username,
			&entry.FurColor,
			&entry.FirstPlaces,
		); err != nil {
			return nil, err
		}
		entry.Rank = rank
		rank++
		entries = append(entries, entry)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return entries, nil
}

// GetUserRank returns the 1-based leaderboard rank for the given user ID.
func (d *DB) GetUserRank(ctx context.Context, userID int64) (*LeaderboardEntry, error) {
	stats, err := d.GetUserStats(ctx, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	var ahead int
	err = d.sql.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM users
		WHERE (first_places > $1)
		   OR (first_places = $1 AND id < $2)
	`, stats.FirstPlaces, stats.ID).Scan(&ahead)
	if err != nil {
		return nil, err
	}

	return &LeaderboardEntry{
		Rank:        ahead + 1,
		ID:          stats.ID,
		Username:    stats.Username,
		FurColor:    stats.FurColor,
		FirstPlaces: stats.FirstPlaces,
	}, nil
}
