package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// State persists ONLY the last processed Telegram message ID per source bot
// (e.g. {"humocardbot": 45123}). It never stores message text, amounts, or cards.
type State struct {
	mu      sync.Mutex
	path    string
	LastIDs map[string]int `json:"lastMessageIds"`
}

func loadState(path string) (*State, error) {
	st := &State{path: path, LastIDs: map[string]int{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, st); err != nil {
			return nil, err
		}
		if st.LastIDs == nil {
			st.LastIDs = map[string]int{}
		}
	}
	return st, nil
}

func (s *State) LastID(bot string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.LastIDs[bot]
}

// Mark advances bot's cursor monotonically and writes the file atomically.
func (s *State) Mark(bot string, msgID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if msgID <= s.LastIDs[bot] {
		return nil
	}
	s.LastIDs[bot] = msgID
	return s.saveLocked()
}

func (s *State) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if dir := filepath.Dir(s.path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
