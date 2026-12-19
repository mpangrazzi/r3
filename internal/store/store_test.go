package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAndReadJSONRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "state.json")
	type payload struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	want := payload{Name: "alpha", Count: 42}
	if err := WriteJSON(path, want); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var got payload
	if err := ReadJSON(path, &got); err != nil {
		t.Fatalf("ReadJSON: %v", err)
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Errorf("leftover temp files after atomic rename: %v", entries)
	}
}

func TestReadJSONMissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	var v map[string]any
	if err := ReadJSON(filepath.Join(dir, "missing.json"), &v); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file error = %v, want os.ErrNotExist", err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ReadJSON(bad, &v); err == nil {
		t.Error("expected error on corrupt JSON")
	}
}

func TestWriteAndReadGobRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	path, err := Cache("reviews", "acme", "widgets", "v1-a-b.gob")
	if err != nil {
		t.Fatal(err)
	}
	type payload struct {
		Name  string
		Items []int
	}
	want := payload{Name: "review", Items: []int{1, 2, 3}}
	if err := WriteGob(path, want); err != nil {
		t.Fatalf("WriteGob: %v", err)
	}
	if !isCachePath(path) {
		t.Errorf("isCachePath(%q) = false, want true", path)
	}
	if isCachePath(filepath.Join(t.TempDir(), "state.json")) {
		t.Errorf("temp dir outside cache reported as cache path")
	}
	var got payload
	if err := ReadGob(path, &got); err != nil {
		t.Fatalf("ReadGob: %v", err)
	}
	if got.Name != want.Name || len(got.Items) != len(want.Items) || got.Items[2] != 3 {
		t.Errorf("got %+v, want %+v", got, want)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "v1-a-b.gob" {
		t.Errorf("leftover temp files after atomic rename: %v", entries)
	}
}
