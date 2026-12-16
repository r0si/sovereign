package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// SecretProtector encrypts/decrypts operator passwords at rest (DPAPI on Windows).
type SecretProtector interface {
	Protect(plaintext []byte) ([]byte, error)
	Unprotect(ciphertext []byte) ([]byte, error)
}

// ServerProfile persists a saved remote or local Teamserver connection entry.
type ServerProfile struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	URL               string  `json:"url"`
	TLSMode           TLSMode `json:"tlsMode"`
	CertFingerprint   string  `json:"certFingerprint,omitempty"`
	RememberPassword  bool    `json:"rememberPassword"`
	EncryptedPassword string  `json:"encryptedPassword,omitempty"`
	LastConnectedAt   string  `json:"lastConnectedAt,omitempty"`
}

// ProfileStore manages saved Teamserver profiles on disk.
type ProfileStore struct {
	mu        sync.Mutex
	path      string
	protector SecretProtector
	profiles  []ServerProfile
}

// DefaultConfigDir returns %AppData%\Sovereign (or os.UserConfigDir fallback).
func DefaultConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(base, "Sovereign"), nil
}

// NewProfileStore opens or initializes a profile store at path.
func NewProfileStore(path string, protector SecretProtector) (*ProfileStore, error) {
	if protector == nil {
		protector = defaultProtector()
	}
	s := &ProfileStore{
		path:      path,
		protector: protector,
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *ProfileStore) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.profiles = []ServerProfile{}
			return nil
		}
		return fmt.Errorf("read profiles: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		s.profiles = []ServerProfile{}
		return nil
	}
	var list []ServerProfile
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("parse profiles: %w", err)
	}
	s.profiles = list
	return nil
}

func (s *ProfileStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	raw, err := json.MarshalIndent(s.profiles, "", "  ")
	if err != nil {
		return fmt.Errorf("encode profiles: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write temp profiles: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace profiles: %w", err)
	}
	return nil
}

// List returns a copy of all saved profiles (without plaintext secrets).
func (s *ProfileStore) List() []ServerProfile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ServerProfile, len(s.profiles))
	copy(out, s.profiles)
	return out
}

// Get returns a single profile by ID.
func (s *ProfileStore) Get(id string) (ServerProfile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.profiles {
		if p.ID == id {
			return p, true
		}
	}
	return ServerProfile{}, false
}

// Upsert validates and persists a profile. If plainPassword is non-empty and
// RememberPassword is true, it encrypts and stores the password; if RememberPassword
// is false, any stored ciphertext is cleared.
func (s *ProfileStore) Upsert(p ServerProfile, plainPassword string) (ServerProfile, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.URL = strings.TrimRight(strings.TrimSpace(p.URL), "/")
	u, err := url.Parse(p.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ServerProfile{}, errors.New("server url must be a valid http:// or https:// address")
	}
	if p.TLSMode == "" {
		p.TLSMode = TLSModePin
	}
	if p.CertFingerprint != "" {
		p.CertFingerprint = NormalizeFingerprint(p.CertFingerprint)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	if p.ID != "" {
		for i := range s.profiles {
			if s.profiles[i].ID == p.ID {
				idx = i
				break
			}
		}
	} else {
		p.ID = uuid.NewString()
	}

	// A profile name is optional: when left blank, keep the existing entry's
	// name on edit, otherwise derive one from the server URL so saved profiles
	// remain identifiable.
	if p.Name == "" {
		if idx >= 0 && s.profiles[idx].Name != "" {
			p.Name = s.profiles[idx].Name
		} else {
			p.Name = defaultProfileName(u)
		}
	}

	if !p.RememberPassword {
		p.EncryptedPassword = ""
	} else if plainPassword != "" {
		enc, encErr := s.protector.Protect([]byte(plainPassword))
		if encErr != nil {
			return ServerProfile{}, fmt.Errorf("encrypt password: %w", encErr)
		}
		p.EncryptedPassword = base64.StdEncoding.EncodeToString(enc)
	} else if idx >= 0 {
		// Preserve previously stored ciphertext when editing non-password fields.
		p.EncryptedPassword = s.profiles[idx].EncryptedPassword
	}

	if idx >= 0 {
		if p.LastConnectedAt == "" {
			p.LastConnectedAt = s.profiles[idx].LastConnectedAt
		}
		s.profiles[idx] = p
	} else {
		s.profiles = append(s.profiles, p)
	}

	if err := s.saveLocked(); err != nil {
		return ServerProfile{}, err
	}
	return p, nil
}

// defaultProfileName derives a display name for a profile created without one:
// the server host, with the port when it is non-default, or "Teamserver".
func defaultProfileName(u *url.URL) string {
	if u == nil {
		return "Teamserver"
	}
	host := u.Hostname()
	if host == "" {
		return "Teamserver"
	}
	if port := u.Port(); port != "" {
		if (u.Scheme == "http" && port != "80") || (u.Scheme == "https" && port != "443") {
			return net.JoinHostPort(host, port)
		}
	}
	return host
}

// TouchLastConnected updates LastConnectedAt for a profile and persists it.
func (s *ProfileStore) TouchLastConnected(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.profiles {
		if s.profiles[i].ID == id {
			s.profiles[i].LastConnectedAt = time.Now().UTC().Format(time.RFC3339)
			return s.saveLocked()
		}
	}
	return fmt.Errorf("profile %q not found", id)
}

// Delete removes a profile by ID.
func (s *ProfileStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := s.profiles[:0]
	for _, p := range s.profiles {
		if p.ID != id {
			filtered = append(filtered, p)
		}
	}
	s.profiles = filtered
	return s.saveLocked()
}

// ResolvePassword decrypts the saved password for id. If decryption fails (for
// example after copying profiles.json across Windows users), it degrades safely
// by returning ("", true, nil) so the UI can prompt the operator to re-enter it.
func (s *ProfileStore) ResolvePassword(id string) (password string, decryptErr bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.profiles {
		if p.ID != id {
			continue
		}
		if !p.RememberPassword || p.EncryptedPassword == "" {
			return "", false, nil
		}
		raw, decErr := base64.StdEncoding.DecodeString(p.EncryptedPassword)
		if decErr != nil {
			return "", true, nil
		}
		plain, unprotectErr := s.protector.Unprotect(raw)
		if unprotectErr != nil {
			return "", true, nil
		}
		return string(plain), false, nil
	}
	return "", false, fmt.Errorf("profile %q not found", id)
}
