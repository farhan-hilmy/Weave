// Package store persists the Weave database as a single JSON file
// (.weave-data/db.json), seeding it with demo data on first use.
package store

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"weave/internal/model"
)

// Store reads and writes the database file. The file is re-read on every
// operation (as the TypeScript server did), so hand edits to db.json are
// picked up without a restart.
//
// Node handled each request to completion on one thread, so a
// read-modify-write never interleaved with another. Go serves requests
// concurrently: callers must hold the lock (Lock/Unlock) around every
// Read ... Write sequence.
type Store struct {
	mu   sync.Mutex
	dir  string
	file string
}

func New(dataDir string) *Store {
	return &Store{dir: dataDir, file: filepath.Join(dataDir, "db.json")}
}

func (s *Store) Lock()   { s.mu.Lock() }
func (s *Store) Unlock() { s.mu.Unlock() }

// Read loads the database, seeding demo data if the file does not exist yet.
// The caller must hold the lock.
func (s *Store) Read() (*model.Database, error) {
	raw, err := os.ReadFile(s.file)
	if errors.Is(err, fs.ErrNotExist) {
		db := Seed()
		if err := s.Write(db); err != nil {
			return nil, err
		}
		return db, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read database: %w", err)
	}
	var db model.Database
	if err := json.Unmarshal(raw, &db); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.file, err)
	}
	db.Normalize()
	return &db, nil
}

// Write saves the database atomically (temp file + rename). The caller must
// hold the lock.
func (s *Store) Write(db *model.Database) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	db.Normalize()
	data, err := MarshalIndent(db)
	if err != nil {
		return fmt.Errorf("encode database: %w", err)
	}
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write database: %w", err)
	}
	if err := renameWithRetry(tmp, s.file); err != nil {
		return fmt.Errorf("replace database: %w", err)
	}
	return nil
}

// renameWithRetry retries os.Rename briefly. On Windows, replacing a file
// fails with "Access is denied" while another process (antivirus, an
// indexer, an editor) has it open for a moment.
func renameWithRetry(from, to string) error {
	var err error
	for attempt := range 10 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
	}
	return err
}

// Reset overwrites the database with fresh demo data.
func (s *Store) Reset() (*model.Database, error) {
	s.Lock()
	defer s.Unlock()
	db := Seed()
	if err := s.Write(db); err != nil {
		return nil, err
	}
	return db, nil
}

// MarshalIndent encodes like JSON.stringify(v, null, 2): two-space indent,
// no HTML escaping, no trailing newline.
func MarshalIndent(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// GenerateID returns "<prefix>_<8 hex chars>".
func GenerateID(prefix string) string {
	return prefix + "_" + randomHex(4)
}

// GenerateAPIToken returns a new "wv_live_..." token and its display prefix.
func GenerateAPIToken() (tokenValue, tokenPrefix string) {
	tokenValue = "wv_live_" + randomHex(20)
	tokenPrefix = tokenValue[:12] + "..." + tokenValue[len(tokenValue)-4:]
	return tokenValue, tokenPrefix
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(b)
}

// FormatTime formats t like JavaScript's Date.prototype.toISOString.
func FormatTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// Now returns the current time in toISOString format.
func Now() string { return FormatTime(time.Now()) }
