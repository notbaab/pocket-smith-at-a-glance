package store

import (
	"path/filepath"
	"testing"
)

func TestOpenMigrates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")

	s1, err := Open(path)
	if err != nil {
		t.Fatalf("first Open() error = %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open() error = %v", err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
}
