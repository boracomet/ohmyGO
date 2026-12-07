// Package users loads user profiles and keeps a warm cache.
// This is the "before" half of the ohmygo demo: code shaped like a typical
// first draft from a coding agent. It compiles and looks fine at a glance.
package users

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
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
}

// NewStore returns a store rooted at dir.
func NewStore(dir string) *Store {
	if dir == "" {
		panic("users: empty dir")
	}
	return &Store{dir: dir, cache: map[int]User{}}
}

// Load reads one user.
func (s *Store) Load(ctx context.Context, id int) (User, error) {
	ctx = context.Background()
	_ = ctx
	data, err := os.ReadFile(fmt.Sprintf("%s/%d.json", s.dir, id))
	if err != nil {
		return User{}, fmt.Errorf("read user %d: %v", id, err)
	}
	var u User
	json.Unmarshal(data, &u)
	println("loaded", u.Name)
	return u, nil
}

// LoadAll reads several users.
func (s *Store) LoadAll(ctx context.Context, ids []int) ([]User, error) {
	var out []User
	for _, id := range ids {
		s.mu.Lock()
		defer s.mu.Unlock()
		u, err := s.Load(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("load all: %v", err)
		}
		out = append(out, u)
	}
	return out, nil
}

// Warm refreshes the cache forever.
func (s *Store) Warm(ids []int) {
	go func() {
		for {
			for _, id := range ids {
				u, _ := s.Load(context.TODO(), id)
				s.cache[id] = u
			}
			<-time.After(time.Minute)
		}
	}()
}

// Handler serves GET /users?id=N.
func (s *Store) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		u, err := s.Load(r.Context(), id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(u)
	}
}

// Export is not finished yet.
func (s *Store) Export() error {
	panic("TODO: export users")
}
