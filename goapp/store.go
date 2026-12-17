package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Event struct {
	ID         string `json:"id"`
	TS         int64  `json:"ts"`
	Agent      string `json:"agent"`
	Distro     string `json:"distro"`
	Project    string `json:"project"`
	Kind       string `json:"kind"`
	State      string `json:"state"`
	SessionID  string `json:"sessionId"`
	TurnID     string `json:"turnId"`
	Message     string `json:"message"`
	UserMessage string `json:"-"`
	Excerpt     string `json:"-"`
	Cwd         string `json:"-"`
	Transcript  string `json:"-"`
	Text        string `json:"text"`
	Speech     string `json:"speech"`
	Reason     string `json:"reason"`
	DurationMs int64  `json:"durationMs"`
}

type Store struct {
	mu       sync.Mutex
	events   []Event
	seen     map[string]int64
	sessions map[string]int64
	counter  int64
}

func NewStore() *Store {
	s := &Store{
		seen:     map[string]int64{},
		sessions: map[string]int64{},
	}
	data, err := os.ReadFile(filepath.Join(dataDir(), "events.jsonl"))
	if err != nil {
		return s
	}
	for _, line := range splitLines(data) {
		if len(line) == 0 {
			continue
		}
		var event Event
		if json.Unmarshal(line, &event) == nil {
			s.events = append(s.events, event)
		}
	}
	if len(s.events) > 200 {
		s.events = s.events[len(s.events)-200:]
	}
	return s
}

func splitLines(data []byte) [][]byte {
	var lines [][]byte
	start := 0
	for i, b := range data {
		if b == '\n' {
			lines = append(lines, data[start:i])
			start = i + 1
		}
	}
	if start < len(data) {
		lines = append(lines, data[start:])
	}
	return lines
}

func (s *Store) Add(event Event) Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counter++
	if event.TS == 0 {
		event.TS = time.Now().UnixMilli()
	}
	event.ID = fmt.Sprintf("%d-%d", event.TS, s.counter)
	s.events = append(s.events, event)
	if len(s.events) > 200 {
		s.events = s.events[len(s.events)-200:]
	}
	if data, err := json.Marshal(event); err == nil {
		_ = ensureDataDir()
		f, err := os.OpenFile(filepath.Join(dataDir(), "events.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.Write(append(data, '\n'))
			_ = f.Close()
		}
	}
	return event
}

func (s *Store) Recent(n int) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n <= 0 || n > len(s.events) {
		n = len(s.events)
	}
	out := make([]Event, n)
	copy(out, s.events[len(s.events)-n:])
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (s *Store) Last() (Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) == 0 {
		return Event{}, false
	}
	return s.events[len(s.events)-1], true
}

func (s *Store) FindByID(id string) (Event, bool) {
	if id == "" {
		return Event{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.events) - 1; i >= 0; i-- {
		if s.events[i].ID == id {
			return s.events[i], true
		}
	}
	return Event{}, false
}

func (s *Store) IsDuplicate(key string, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	for k, ts := range s.seen {
		if now-ts > ttl.Milliseconds() {
			delete(s.seen, k)
		}
	}
	if _, ok := s.seen[key]; ok {
		return true
	}
	s.seen[key] = now
	return false
}

func (s *Store) StartSession(agent, id, project string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := agent + "|" + id
	if _, ok := s.sessions[key]; !ok {
		s.sessions[key] = time.Now().UnixMilli()
	}
}

func (s *Store) DurationFor(agent, id string) int64 {
	if id == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	start, ok := s.sessions[agent+"|"+id]
	if !ok {
		return 0
	}
	return time.Now().UnixMilli() - start
}
