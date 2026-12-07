// Package users loads user profiles and keeps a warm cache.
// This is the "after" half of the ohmygo demo: the same features once the
// agent has gone through ohmygo audit and ohmygo gate.
package users

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// User is a profile.
type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Store reads users from disk.
type Store struct {
	mu    sync.Mutex
	dir   string
	cache map[int]User
	log   *slog.Logger
}

// ErrEmptyDir is returned by NewStore for an empty directory.
var ErrEmptyDir = errors.New("users: empty dir")

// ErrNotImplemented is returned by features that are not built yet.
var ErrNotImplemented = errors.New("users: not implemented")

// NewStore returns a store rooted at dir.
func NewStore(dir string, log *slog.Logger) (*Store, error) {
	if dir == "" {
		return nil, ErrEmptyDir
	}
	return &Store{dir: dir, cache: map[int]User{}, log: log}, nil
}

// Load reads one user.
func (s *Store) Load(ctx context.Context, id int) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, fmt.Errorf("load user %d: %w", id, err)
	}
	data, err := os.ReadFile(filepath.Join(s.dir, strconv.Itoa(id)+".json"))
	if err != nil {
		return User{}, fmt.Errorf("read user %d: %w", id, err)
	}
	var u User
	if err := json.Unmarshal(data, &u); err != nil {
		return User{}, fmt.Errorf("decode user %d: %w", id, err)
	}
	s.log.DebugContext(ctx, "loaded user", "id", id)
	return u, nil
}

// LoadAll reads several users.
func (s *Store) LoadAll(ctx context.Context, ids []int) ([]User, error) {
	out := make([]User, 0, len(ids))
	for _, id := range ids {
		u, err := s.Load(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("load all: %w", err)
		}
		out = append(out, u)
	}
	return out, nil
}

// Warm refreshes the cache until ctx is canceled.
func (s *Store) Warm(ctx context.Context, ids []int) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			for _, id := range ids {
				u, err := s.Load(ctx, id)
				if err != nil {
					s.log.WarnContext(ctx, "warm cache", "id", id, "err", err)
					continue
				}
				s.mu.Lock()
				s.cache[id] = u
				s.mu.Unlock()
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Handler serves GET /users?id=N.
func (s *Store) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.URL.Query().Get("id"))
		if err != nil {
			http.Error(w, "id must be a number", http.StatusBadRequest)
			return
		}
		u, err := s.Load(r.Context(), id)
		if err != nil {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(u); err != nil {
			s.log.ErrorContext(r.Context(), "encode user", "err", err)
		}
	}
}

// Export is not built yet.
func (s *Store) Export() error {
	return ErrNotImplemented
}
