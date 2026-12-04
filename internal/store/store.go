package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// User is a stored user. Its id and creation time come from the create-user-command.
// Its JSON tags must match the User schema in api/openapi.yaml.
type User struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
}

// CreateUser inserts a user with the id and creation time the command carried.
func (s *Store) CreateUser(ctx context.Context, id string, createdAt time.Time) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO users (id, created_at) VALUES ($1, $2)", id, createdAt)
	if err != nil {
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

// ListUsers returns every user, oldest first.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, created_at FROM users ORDER BY created_at")
	if err != nil {
		return nil, fmt.Errorf("query users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	users := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate users: %w", err)
	}
	return users, nil
}

// CountUsers returns the number of persisted users.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return n, nil
}

// DeleteOldestUser deletes and returns the oldest user, or an error wrapping sql.ErrNoRows on an empty table.
func (s *Store) DeleteOldestUser(ctx context.Context) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx,
		"DELETE FROM users WHERE id = (SELECT id FROM users ORDER BY created_at ASC LIMIT 1) RETURNING id, created_at",
	).Scan(&u.ID, &u.CreatedAt)
	if err != nil {
		return User{}, fmt.Errorf("delete oldest user: %w", err)
	}
	return u, nil
}
