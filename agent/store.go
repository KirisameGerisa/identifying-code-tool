package agent

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Artifact is immutable outside the Store: JSON round-trips isolate caller
// owned maps/slices on both reads and writes. Programs are stored, never run.
type Artifact struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind"`
	Name      string            `json:"name"`
	Content   any               `json:"content"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

type Store struct {
	mu        sync.RWMutex
	path      string
	artifacts map[string]Artifact
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, artifacts: map[string]Artifact{}}
	if path == "" || path == ":memory:" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	// An empty or corrupt existing file is an error, never silently reset.
	if err = json.Unmarshal(data, &s.artifacts); err != nil {
		return nil, fmt.Errorf("读取存储器失败（原文件已保留）：%w", err)
	}
	if s.artifacts == nil {
		s.artifacts = map[string]Artifact{}
	}
	return s, nil
}

func (s *Store) Save(kind, name string, content any, metadata map[string]string) (Artifact, error) {
	id, err := randomID()
	if err != nil {
		return Artifact{}, err
	}
	return s.SaveWithID(id, kind, name, content, metadata)
}
func (s *Store) SaveWithID(id, kind, name string, content any, metadata map[string]string) (Artifact, error) {
	a := Artifact{ID: id, Kind: kind, Name: name, Content: content, Metadata: metadata}
	if err := s.SaveBatch([]Artifact{a}); err != nil {
		return Artifact{}, err
	}
	result, _ := s.Get(id)
	return result, nil
}

func (s *Store) SaveBatch(items []Artifact) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]Artifact, len(s.artifacts)+len(items))
	for k, v := range s.artifacts {
		next[k] = v
	}
	now := time.Now().UTC()
	for _, item := range items {
		if strings.TrimSpace(item.ID) == "" || len(item.ID) > 120 || strings.ContainsAny(item.ID, "/\\") || strings.TrimSpace(item.Kind) == "" || len(item.Kind) > 80 {
			return fmt.Errorf("id/kind 为空、过长或格式无效")
		}
		copy, err := copyArtifact(item)
		if err != nil {
			return err
		}
		copy.CreatedAt = now
		copy.UpdatedAt = now
		if old, ok := next[copy.ID]; ok {
			copy.CreatedAt = old.CreatedAt
		}
		next[copy.ID] = copy
	}
	if err := s.persist(next); err != nil {
		return err
	}
	s.artifacts = next
	return nil
}

func (s *Store) Get(id string) (Artifact, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.artifacts[id]
	if !ok {
		return Artifact{}, false
	}
	copy, _ := copyArtifact(a)
	return copy, true
}
func (s *Store) List(kind string) []Artifact {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Artifact, 0)
	for _, a := range s.artifacts {
		if kind == "" || a.Kind == kind {
			copy, _ := copyArtifact(a)
			result = append(result, copy)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].UpdatedAt.Equal(result[j].UpdatedAt) {
			return result[i].ID > result[j].ID
		}
		return result[i].UpdatedAt.After(result[j].UpdatedAt)
	})
	return result
}
func (s *Store) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.artifacts[id]; !ok {
		return false, nil
	}
	next := make(map[string]Artifact, len(s.artifacts))
	for k, v := range s.artifacts {
		if k != id {
			next[k] = v
		}
	}
	if err := s.persist(next); err != nil {
		return false, err
	}
	s.artifacts = next
	return true, nil
}

func (s *Store) persist(next map[string]Artifact) error {
	if s.path == "" || s.path == ":memory:" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".store-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// Rename replaces an existing file on Windows as well as Unix. On failure
	// the previous file and the in-memory map both remain unchanged.
	return os.Rename(name, s.path)
}
func copyArtifact(a Artifact) (Artifact, error) {
	data, err := json.Marshal(a)
	if err != nil {
		return Artifact{}, err
	}
	var copy Artifact
	err = json.Unmarshal(data, &copy)
	return copy, err
}
func randomID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
