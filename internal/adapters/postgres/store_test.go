package postgres

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
	"github.com/mutovkin/immich-stacker/internal/postgrestest"
)

var _ ports.MetadataStore = (*Store)(nil)

func open(t *testing.T, url string) *Store {
	t.Helper()
	store, err := Open(t.Context(), url, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

// newStore returns a store in an empty database, and its connection string.
func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	url := postgrestest.Database(t)
	return open(t, url), url
}

func execute(t *testing.T, url, statement string) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if _, err := conn.Exec(t.Context(), statement); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, url, query string) (n int) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if err := conn.QueryRow(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var taken = time.Date(2021, 6, 6, 8, 0, 0, 123456000, time.UTC)

func file(path, content string) ports.File {
	return ports.File{Path: path, Size: int64(len(content)), Modified: taken, SHA256: sha256.Sum256([]byte(content))}
}

func tags(text string) ports.Tags {
	return ports.Tags{Reader: "test 1", JSON: jsontext.Value(text)}
}

func save(t *testing.T, store *Store, f ports.File, text string) {
	t.Helper()
	if err := store.Save(t.Context(), f, tags(text)); err != nil {
		t.Fatal(err)
	}
}

func wantFiles(t *testing.T, store *Store, prefix string, want ...ports.File) {
	t.Helper()
	got, err := store.Files(t.Context(), prefix)
	if err != nil {
		t.Fatal(err)
	}
	same := func(a, b ports.File) bool {
		return a.Path == b.Path && a.Size == b.Size && a.SHA256 == b.SHA256 && a.Modified.Equal(b.Modified) &&
			a.Missing == b.Missing
	}
	if !slices.EqualFunc(got, want, same) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func history(t *testing.T, store *Store, path string) []ports.Version {
	t.Helper()
	versions, err := store.History(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return versions
}

func TestFilesInScope(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	a, b, c := file("2021/A_1/x.rw2", "a"), file("2021/A_1/x.xmp", "b"), file("2021/AB1/y.rw2", "c")
	for _, f := range []ports.File{c, b, a} {
		save(t, store, f, `{}`)
	}
	wantFiles(t, store, "", c, a, b)       // by byte, whatever the language of the server
	wantFiles(t, store, "2021/A_1/", a, b) // the underscore is no wildcard
	wantFiles(t, store, "2022/")
}

func TestModificationTimeIsKeptInMicroseconds(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	f := file("x", "a")
	f.Modified = taken.Add(999 * time.Nanosecond)
	save(t, store, f, `{}`)
	wantFiles(t, store, "", file("x", "a"))
	if err := store.Touch(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, store, "", file("x", "a"))
}

func TestChangedRating(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	save(t, store, file("x.xmp", "old"), `{"Rating": 0, "Label": "Red", "Subject": ["a", "b"]}`)
	changed := file("x.xmp", "newer")
	save(t, store, changed, `{"Subject": ["a", "b"], "Rating": 5, "Creator": "me"}`)

	wantFiles(t, store, "", changed)
	versions := history(t, store, "x.xmp")
	if len(versions) != 2 || versions[0].Current || !versions[1].Current || versions[1].SHA256 != changed.SHA256 ||
		versions[0].Reader != "test 1" || versions[1].FirstSeen.Before(versions[0].FirstSeen) {
		t.Fatalf("versions = %+v", versions)
	}
	got, err := domain.DiffTags(versions[0].JSON, versions[1].JSON)
	want := []domain.TagChange{
		{Name: "Creator", Old: "", New: `"me"`}, {Name: "Label", Old: `"Red"`, New: ""}, {Name: "Rating", Old: "0", New: "5"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("changes = %+v, %v, want %+v", got, err, want)
	}
}

func TestContentThatComesBack(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	for _, content := range []string{"a", "b", "a"} {
		save(t, store, file("x", content), `{"Content": "`+content+`"}`)
	}
	versions := history(t, store, "x")
	if len(versions) != 2 || !versions[0].Current || versions[1].Current {
		t.Errorf("versions = %+v, want the first of two to be current", versions)
	}
}

func TestTouchedFile(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	f := file("x", "a")
	save(t, store, f, `{}`)
	f.Modified = taken.Add(time.Hour)
	if err := store.Touch(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, store, "", f)
	if n := len(history(t, store, "x")); n != 1 {
		t.Errorf("%d versions, want 1", n)
	}
	for name, other := range map[string]ports.File{"other content": file("x", "b"), "unknown file": file("y", "a")} {
		if err := store.Touch(t.Context(), other); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestMissingFile(t *testing.T) {
	t.Parallel()
	store, url := newStore(t)
	a, b := file("a", "a"), file("b", "b")
	save(t, store, a, `{}`)
	save(t, store, b, `{}`)
	if err := store.MarkMissing(t.Context(), []string{"a", "unknown"}); err != nil {
		t.Fatal(err)
	}
	gone := a
	gone.Missing = true
	wantFiles(t, store, "", gone, b)
	if n := len(history(t, store, "a")); n != 1 {
		t.Errorf("%d versions of the missing file, want 1", n)
	}
	if n := count(t, url, "SELECT count(*) FROM file WHERE missing_since IS NOT NULL"); n != 1 {
		t.Errorf("%d missing files, want 1", n)
	}
	if err := store.Touch(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, store, "", a, b)
	if err := store.MarkMissing(t.Context(), []string{"a"}); err != nil {
		t.Fatal(err)
	}
	save(t, store, a, `{}`)
	wantFiles(t, store, "", a, b)
}

func TestTagsOfPresentFiles(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	save(t, store, file("a/x.rw2", "old"), `{"A": 1, "B": "old"}`)
	save(t, store, file("a/x.rw2", "new"), `{"A": 2, "B": "012", "C": {"d": [1]}, "D": 4}`)
	save(t, store, file("a/y.jpg", "y"), `{"D": 1}`)
	save(t, store, file("a/gone.jpg", "gone"), `{"A": 1}`)
	save(t, store, file("b/z.jpg", "z"), `{"A": 1}`)
	if err := store.MarkMissing(t.Context(), []string{"a/gone.jpg"}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Tags(t.Context(), "a/", []string{"A", "B", "C", "E"})
	if err != nil {
		t.Fatal(err)
	}
	const want = `map[a/x.rw2:map[A:2 B:"012" C:{"d": [1]}] a/y.jpg:map[]]`
	if text := fmt.Sprint(got); text != want {
		t.Errorf("tags = %s, want %s", text, want)
	}
}

func TestUnusualTags(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	for name, tt := range map[string]struct{ tags, want string }{
		"zero byte":         {`{"A\u0000": "x\u0000y\u0000"}`, `{"A": "xy"}`},
		"escaped backslash": {`{"A": "\\u0000"}`, `{"A": "\\u0000"}`},
		"half a character":  {`{"A": "\ud800"}`, "{\"A\": \"\ufffd\"}"},
		"not UTF-8":         {"{\"A\": \"\xff\"}", "{\"A\": \"\ufffd\"}"},
		"long number":       {`{"A": 12345678901234567890.12}`, `{"A": 12345678901234567890.12}`},
		"nested":            {`{"A": [{"B": "\u0000"}, null, true]}`, `{"A": [{"B": ""}, null, true]}`},
		"repeated name":     {`{"A": 1, "A": 2}`, `{"A": 2}`},
	} {
		save(t, store, file(name, name), tt.tags)
		if got := string(history(t, store, name)[0].JSON); got != tt.want {
			t.Errorf("%s: tags = %s, want %s", name, got, tt.want)
		}
	}
}

func TestRefusedFiles(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	for name, tt := range map[string]struct {
		file ports.File
		tags string
	}{
		"no JSON":                {file("x", "a"), `{`},
		"list":                   {file("x", "a"), `[]`},
		"path that is not UTF-8": {file("x\xff", "a"), `{}`},
	} {
		if err := store.Save(t.Context(), tt.file, tags(tt.tags)); !errors.Is(err, ports.ErrRejected) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	wantFiles(t, store, "") // nothing is half stored
	save(t, store, file("x", "a"), `{}`)
	store.Close()
	if err := store.Save(t.Context(), file("x", "b"), tags(`{}`)); err == nil || errors.Is(err, ports.ErrRejected) {
		t.Errorf("closed store: error = %v", err)
	}
}

func TestFirstStartsAtTheSameTime(t *testing.T) {
	t.Parallel()
	url := postgrestest.Database(t)
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			store, err := Open(t.Context(), url, "")
			if err != nil {
				t.Error(err)
				return
			}
			store.Close()
		})
	}
	group.Wait()
	if n := count(t, url, "SELECT count(*) FROM "+versionTable+" WHERE version_id = 1"); n != 1 {
		t.Errorf("the first migration ran %d times", n)
	}
}

func TestMigrationsWaitForTheLock(t *testing.T) {
	t.Parallel()
	url := postgrestest.Database(t)
	other, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close(t.Context()) }()
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_lock($1)", lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		store, err := Open(t.Context(), url, "")
		if err == nil {
			store.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("Open did not wait for the other start: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if n := count(t, url, "SELECT count(*) FROM pg_class WHERE relname = 'file'"); n != 0 {
		t.Error("the migration ran without the lock")
	}
	if err := other.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestReopenKeepsTheFiles(t *testing.T) {
	t.Parallel()
	store, url := newStore(t)
	save(t, store, file("x", "a"), `{}`)
	wantFiles(t, open(t, url), "", file("x", "a"))
}

func TestDatabaseOfAnotherProgram(t *testing.T) {
	t.Parallel()
	for name, statement := range map[string]string{
		"table":              "CREATE TABLE asset (id int)",
		"table in a schema":  "CREATE SCHEMA other CREATE TABLE asset (id int)",
		"another goose user": "CREATE TABLE goose_db_version (id int)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			url := postgrestest.Database(t)
			execute(t, url, statement)
			if _, err := Open(t.Context(), url, ""); err == nil || !strings.Contains(err.Error(), "of its own") {
				t.Errorf("error = %v", err)
			}
			if n := count(t, url, "SELECT count(*) FROM pg_class WHERE relname IN ('file', '"+versionTable+"')"); n != 0 {
				t.Errorf("%d tables were created", n)
			}
		})
	}
}

func TestNewerDatabase(t *testing.T) {
	t.Parallel()
	store, url := newStore(t)
	store.Close()
	execute(t, url, fmt.Sprintf("INSERT INTO %s (version_id, is_applied) VALUES (9999, true)", versionTable))
	if _, err := Open(t.Context(), url, ""); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("error = %v", err)
	}
}

func TestErrorsNameTheHostOnly(t *testing.T) {
	t.Parallel()
	const secret = "s3cr3t"
	for _, tt := range []struct{ url, password string }{
		{"postgres://me@127.0.0.1:1/db", secret},
		{"postgres://me:" + secret + "@127.0.0.1:1/db", ""},
		{"host=127.0.0.1 port=1 user=me password=" + secret, ""},
	} {
		_, err := Open(t.Context(), tt.url, tt.password)
		if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("error = %v", err)
		}
	}
	for _, url := range []string{
		"postgres://me:" + secret + "@host:port/db",
		"password=" + secret + " port=x",
		"postgres://me:a@" + secret + "@127.0.0.1:1/db", // a password with signs that need escaping
		"postgres://me:12/" + secret + "@127.0.0.1:1/db",
	} {
		if _, err := Open(t.Context(), url, ""); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("error = %v", err)
		}
	}
}

func TestUnsuitableDatabase(t *testing.T) {
	t.Parallel()
	latin := postgrestest.DatabaseWith(t, "ENCODING 'LATIN1' LOCALE 'C' TEMPLATE template0")
	if _, err := Open(t.Context(), latin, ""); err == nil || !strings.Contains(err.Error(), "UTF8") {
		t.Errorf("Open of a database in LATIN1: %v", err)
	}
	// Such an address would open the database, but could not save any tags.
	for _, mode := range []string{"exec", "simple_protocol"} {
		_, err := Open(t.Context(), "host=127.0.0.1 port=1 default_query_exec_mode="+mode, "")
		if err == nil || !strings.Contains(err.Error(), "default_query_exec_mode") {
			t.Errorf("Open with the mode %s: %v", mode, err)
		}
	}
}

func TestShifts(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	a, b, c := sha256.Sum256([]byte("a")), sha256.Sum256([]byte("b")), sha256.Sum256([]byte("c"))
	ab, ac, bc := ports.Contents{From: a, To: b}, ports.Contents{From: a, To: c}, ports.Contents{From: b, To: c}
	shift := domain.Shift{Right: -0.25, Down: 0.01, Match: 12.5}
	for _, shifts := range []map[ports.Contents]domain.Shift{{ab: shift, ac: {}}, {ab: shift, bc: {Match: 2}}, {}} {
		if err := store.SaveShifts(t.Context(), 1, shifts); err != nil {
			t.Fatal(err)
		}
	}
	for name, tt := range map[string]struct {
		method int
		pairs  []ports.Contents
		want   map[ports.Contents]domain.Shift
	}{
		"some":           {1, []ports.Contents{ab, bc}, map[ports.Contents]domain.Shift{ab: shift, bc: {Match: 2}}},
		"unknown pair":   {1, []ports.Contents{{From: b, To: a}}, map[ports.Contents]domain.Shift{}},
		"another method": {2, []ports.Contents{ab}, map[ports.Contents]domain.Shift{}},
		"none":           {1, nil, map[ports.Contents]domain.Shift{}},
	} {
		got, err := store.Shifts(t.Context(), tt.method, tt.pairs)
		if err != nil || !maps.Equal(got, tt.want) {
			t.Errorf("%s: shifts = %v, %v, want %v", name, got, err, tt.want)
		}
	}
}

// The first version had no table for comparisons.
func TestUpdateOfTheFirstVersion(t *testing.T) {
	t.Parallel()
	url := postgrestest.Database(t)
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithTableName(versionTable))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	execute(t, url, `INSERT INTO file (path, size, modified_at, sha256) VALUES ('x', 1, '2026-01-01Z', sha256('a'))`)
	execute(t, url, `INSERT INTO file_tags (file_id, sha256, reader, tags) SELECT id, sha256, 'reader', '{"A": 1}' FROM file`)
	store := open(t, url)
	got, err := store.Tags(t.Context(), "", []string{"A"})
	if err != nil || string(got["x"]["A"]) != "1" {
		t.Errorf("tags = %v, %v", got, err)
	}
	pair := ports.Contents{From: sha256.Sum256([]byte("a")), To: sha256.Sum256([]byte("b"))}
	if err := store.SaveShifts(t.Context(), 1, map[ports.Contents]domain.Shift{pair: {Match: 5}}); err != nil {
		t.Error(err)
	}
}
