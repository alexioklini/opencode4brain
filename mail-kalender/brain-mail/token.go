package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// fileStore keeps the sign-in in <config>/mail-kalender/anmeldung (readable by the user alone),
// sealed by seal/unseal: DPAPI of the Windows user (token_windows.go); on the Mac and elsewhere
// unchanged for now – the Keychain is the step before a release (docs/plan-mail-kalender.md).
type fileStore struct {
	path string
}

func newTokenStore(c Config) tokenStore {
	return &fileStore{path: filepath.Join(c.Dir, "mail-kalender", "anmeldung")}
}

func (s *fileStore) Load() (token, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return token{}, err
	}
	plain, err := unseal(data)
	if err != nil {
		return token{}, err
	}
	var t token
	if err := json.Unmarshal(plain, &t); err != nil {
		return token{}, err
	}
	return t, nil
}

func (s *fileStore) Save(t token) error {
	plain, _ := json.Marshal(t)
	data, err := seal(plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".neu"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *fileStore) Delete() error {
	err := os.Remove(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// memStore: for tests.
type memStore struct {
	t     token
	saved int
}

func (m *memStore) Load() (token, error) {
	if m.t.Refresh == "" {
		return token{}, os.ErrNotExist
	}
	return m.t, nil
}
func (m *memStore) Save(t token) error { m.t = t; m.saved++; return nil }
func (m *memStore) Delete() error      { m.t = token{}; return nil }
