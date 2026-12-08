package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Invite is a single-use code that lets one friend join.
type Invite struct {
	Code      string    `json:"code"`
	Used      bool      `json:"used"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// InviteStore keeps invites in memory and persists them as JSON.
type InviteStore struct {
	mu      sync.Mutex
	path    string
	invites map[string]*Invite
}

// OpenInvites loads (or starts) the invite file.
func OpenInvites(path string) (*InviteStore, error) {
	s := &InviteStore{path: path}
	if err := s.reloadLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

// Create makes a new invite valid for ttl.
func (s *InviteStore) Create(ttl time.Duration) (*Invite, error) {
	code, err := newCode()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	inv := &Invite{Code: code, CreatedAt: now, ExpiresAt: now.Add(ttl)}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.invites[code] = inv
	return inv, s.saveLocked()
}

// Take redeems an invite exactly once. It returns ErrInvalidInvite when the
// code is unknown, already used, or expired.
//
// It re-reads the file first: invites are created by a separate CLI process,
// so the running server cannot trust its in-memory copy.
func (s *InviteStore) Take(code string) (*Invite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadLocked(); err != nil {
		return nil, err
	}
	inv, ok := s.invites[code]
	if !ok || inv.Used || (!inv.ExpiresAt.IsZero() && time.Now().After(inv.ExpiresAt)) {
		return nil, ErrInvalidInvite
	}
	inv.Used = true
	return inv, s.saveLocked()
}

// Release gives an invite back after a failed join.
func (s *InviteStore) Release(code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inv, ok := s.invites[code]; ok {
		inv.Used = false
		_ = s.saveLocked()
	}
}

func (s *InviteStore) reloadLocked() error {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.invites = map[string]*Invite{}
		return nil
	}
	if err != nil {
		return err
	}
	var data struct {
		Invites map[string]*Invite `json:"invites"`
	}
	if err := json.Unmarshal(b, &data); err != nil {
		return err
	}
	if data.Invites == nil {
		data.Invites = map[string]*Invite{}
	}
	s.invites = data.Invites
	return nil
}

func (s *InviteStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(struct {
		Invites map[string]*Invite `json:"invites"`
	}{s.invites}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func newCode() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
