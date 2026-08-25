package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return store, root
}

func TestSaveOpenRemove(t *testing.T) {
	store, _ := newStore(t)
	key := store.Key("family-1", "sync-device.sqlite")

	written, err := store.Save(key, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if written != 5 {
		t.Fatalf("wrote %d bytes, want 5", written)
	}

	body, size, err := store.Open(key)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer body.Close()

	// Размер берётся с диска: именно он уходит в заголовок ответа, и разойдись
	// он с настоящим — скачивание оборвалось бы на середине.
	if size != 5 {
		t.Fatalf("Open вернул размер %d, want 5", size)
	}

	content := make([]byte, 5)
	if _, err := body.Read(content); err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(content) != "hello" {
		t.Fatalf("read %q, want %q", content, "hello")
	}

	if err := store.Remove(key); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, _, err := store.Open(key); err == nil {
		t.Fatal("file opened after it was removed")
	}
	// Повторное удаление уже удалённого файла — обычное дело при повторе
	// запроса, ошибкой это быть не должно.
	if err := store.Remove(key); err != nil {
		t.Fatalf("removing a missing file: %v", err)
	}
}

func TestKeyKeepsFilesInsideTheRoot(t *testing.T) {
	store, root := newStore(t)

	names := []string{
		"../../etc/passwd",
		"..\\..\\windows",
		"/absolute/path",
		strings.Repeat("a", 300),
		"обычное имя.sqlite",
	}

	for _, name := range names {
		key := store.Key("family-1", name)
		path := filepath.Join(root, key)
		if !strings.HasPrefix(filepath.Clean(path), filepath.Clean(root)+string(filepath.Separator)) {
			t.Fatalf("name %q escapes the root: %q", name, path)
		}
		if strings.Contains(key, "..") {
			t.Fatalf("name %q left %q in the key", name, "..")
		}
	}
}

func TestKeySeparatesFamilies(t *testing.T) {
	store, _ := newStore(t)

	const name = "sync-device.sqlite"
	first := store.Key("family-1", name)
	second := store.Key("family-2", name)

	if first == second {
		t.Fatal("two families share one key for the same file name")
	}
	if store.Key("family-1", name) != first {
		t.Fatal("the same family and name gave two different keys")
	}
}

func TestSaveKeepsThePreviousVersionWhenTheUploadFails(t *testing.T) {
	store, root := newStore(t)
	key := store.Key("family-1", "sync-device.sqlite")

	if _, err := store.Save(key, strings.NewReader("original")); err != nil {
		t.Fatalf("first save: %v", err)
	}
	if _, err := store.Save(key, failingReader{}); err == nil {
		t.Fatal("a broken upload reported success")
	}

	content, err := os.ReadFile(filepath.Join(root, key))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(content) != "original" {
		t.Fatalf("file holds %q, so the broken upload damaged it", content)
	}

	entries, err := os.ReadDir(filepath.Dir(filepath.Join(root, key)))
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".upload-") {
			t.Fatalf("temporary file %q was left behind", entry.Name())
		}
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errBroken }

var errBroken = &brokenError{}

type brokenError struct{}

func (*brokenError) Error() string { return "connection lost" }
