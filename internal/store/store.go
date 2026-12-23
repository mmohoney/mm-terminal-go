package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"tc/internal/sysx"
)

var (
	mu     sync.Mutex
	closed string
)

type Session struct {
	Server   string `json:"server"`
	Login    string `json:"login"`
	Token    string `json:"token"`
	Password string `json:"password"`
	Team     string `json:"team"`
	Theme    string `json:"theme"`
	Volatile bool   `json:"volatile"`
}

func dir() string {
	d := os.Getenv("TC_APPDATA")
	if d == "" {
		d = os.Getenv("APPDATA")
	}
	return filepath.Join(d, "tc")
}

func path() string { return filepath.Join(dir(), "session.bin") }

func Load() *Session {
	raw, err := os.ReadFile(path())
	if err != nil {
		return nil
	}
	plain, err := sysx.Unprotect(raw)
	if err != nil {
		return nil
	}
	var s Session
	if json.Unmarshal(plain, &s) != nil {
		return nil
	}
	return &s
}

func Save(s *Session) error {
	mu.Lock()
	defer mu.Unlock()
	if closed != "" && closed == path() {
		return errors.New("signed out")
	}
	c := *s
	if c.Volatile {
		c.Password = ""
	}
	b, err := json.Marshal(&c)
	if err != nil {
		return err
	}
	enc, err := sysx.Protect(b)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path(), enc, 0o600)
}

func Reopen() {
	mu.Lock()
	closed = ""
	mu.Unlock()
}

func Discard() error {
	mu.Lock()
	defer mu.Unlock()
	err := os.Remove(path())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func Forget() error {
	mu.Lock()
	defer mu.Unlock()
	closed = path()
	err := os.Remove(path())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
