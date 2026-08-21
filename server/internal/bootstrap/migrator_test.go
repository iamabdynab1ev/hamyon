package bootstrap

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestVersionFromName(t *testing.T) {
	good := map[string]int64{
		"00001_init_schema.sql": 1,
		"00002_attachments.sql": 2,
		"10_later.sql":          10,
	}
	for name, want := range good {
		got, err := versionFromName(name)
		if err != nil {
			t.Fatalf("versionFromName(%q): %v", name, err)
		}
		if got != want {
			t.Fatalf("versionFromName(%q) = %d, want %d", name, got, want)
		}
	}

	bad := []string{"init.sql", "abc_init.sql", "_init.sql", ""}
	for _, name := range bad {
		if _, err := versionFromName(name); err == nil {
			t.Fatalf("versionFromName(%q) accepted a name without a number", name)
		}
	}
}

func TestUpSectionTakesOnlyTheUpPart(t *testing.T) {
	content := `-- +goose Up
-- +goose StatementBegin
CREATE TABLE families (id UUID PRIMARY KEY);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE families;
-- +goose StatementEnd
`

	statements := upSection(content)

	if !strings.Contains(statements, "CREATE TABLE families") {
		t.Fatal("the Up part was lost")
	}
	// Попади сюда DROP из секции Down — миграция снесла бы таблицу сразу после
	// того, как её создала.
	if strings.Contains(statements, "DROP TABLE") {
		t.Fatalf("the Down part leaked into what will be run: %q", statements)
	}
	if strings.Contains(statements, "+goose") {
		t.Fatalf("goose markers were left in the sql: %q", statements)
	}
}

func TestUpSectionWithoutMarkers(t *testing.T) {
	const plain = "CREATE TABLE families (id UUID PRIMARY KEY);"
	if got := upSection(plain); got != plain {
		t.Fatalf("a file without markers became %q", got)
	}
}

// Миграции применяются по возрастанию номера. Если сортировка имён разойдётся с
// порядком номеров, вторая миграция может лечь раньше первой и не найти таблицу.
func TestRealMigrationsAreOrdered(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("..", "..", "migrations"))
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}

	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		t.Fatal("no migrations found")
	}
	sort.Strings(names)

	var previous int64
	for _, name := range names {
		version, err := versionFromName(name)
		if err != nil {
			t.Fatalf("migration %q: %v", name, err)
		}
		if version <= previous {
			t.Fatalf("migration %q has version %d, which does not follow %d",
				name, version, previous)
		}
		previous = version

		raw, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if err != nil {
			t.Fatalf("read %q: %v", name, err)
		}
		if strings.TrimSpace(upSection(string(raw))) == "" {
			t.Fatalf("migration %q has an empty Up section", name)
		}
	}
}
