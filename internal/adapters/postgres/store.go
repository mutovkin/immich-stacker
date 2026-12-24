// Package postgres keeps the tags and checksums of photo files in a PostgreSQL database.
package postgres

import (
	"bytes"
	"cmp"
	"context"
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/mutovkin/immich-stacker/internal/adapters/postgres/postgresdb"
	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	// versionTable tells which migrations ran. Its name also marks the database as ours.
	versionTable   = "immich_stacker_version"
	connectTimeout = 10 * time.Second
	lockSeconds    = 1  // pause between two attempts to get the lock for the migrations
	lockAttempts   = 60 // then another start is stuck
)

// Store keeps files and tags. Use Open to create one.
type Store struct {
	pool    *pgxpool.Pool
	queries *postgresdb.Queries
}

// Open connects to the database and creates or updates its tables. The password is optional
// and wins over one in the address.
func Open(ctx context.Context, address, password string) (*Store, error) {
	config, err := pgxpool.ParseConfig(address)
	if err != nil || misread(config.ConnConfig) {
		// The error can quote the address, and with it a password.
		return nil, errors.New("the address of the database is not valid")
	}
	switch config.ConnConfig.DefaultQueryExecMode {
	case pgx.QueryExecModeExec, pgx.QueryExecModeSimpleProtocol:
		// These send values without their type, and tags would arrive as bytes.
		return nil, errors.New("the address of the database must not set default_query_exec_mode to exec or simple_protocol")
	default:
	}
	if password != "" {
		config.ConnConfig.Password = password
	}
	if config.ConnConfig.ConnectTimeout == 0 {
		config.ConnConfig.ConnectTimeout = connectTimeout
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("connect to the database: %w", err)
	}
	store := &Store{pool: pool, queries: postgresdb.New(pool)}
	if err := store.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return store, nil
}

// misread reports whether a part of the password was taken for the host or the name of the
// database. That happens if the password holds signs such as @ or / that are not escaped. Errors
// name the host and the database, and would show it.
func misread(config *pgx.ConnConfig) bool {
	return strings.Contains(config.Host, "@") || strings.Contains(config.Database, "@") ||
		slices.ContainsFunc(config.Fallbacks, func(f *pgconn.FallbackConfig) bool { return strings.Contains(f.Host, "@") })
}

// Close ends all connections.
func (s *Store) Close() { s.pool.Close() }

// migrate creates or updates the tables. It refuses a database that another program uses, such
// as the one of Immich.
func (s *Store) migrate(ctx context.Context) error {
	encoding, err := s.queries.Encoding(ctx)
	if err != nil {
		return fmt.Errorf("connect to the database: %w", err)
	}
	if encoding != "UTF8" {
		return fmt.Errorf("the database has the encoding %s; immich-stacker needs UTF8", encoding)
	}
	foreign, err := s.queries.ForeignTables(ctx, versionTable)
	if err != nil {
		return fmt.Errorf("connect to the database: %w", err)
	}
	if foreign > 0 {
		return errors.New("the database holds tables of another program; immich-stacker needs a database of its own")
	}
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(lockSeconds, lockAttempts))
	if err != nil {
		return err
	}
	db := stdlib.OpenDBFromPool(s.pool)
	defer func() { _ = db.Close() }() // the pool stays open
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files,
		goose.WithSessionLocker(locker), goose.WithTableName(versionTable), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("update the tables of the database: %w", err)
	}
	current, target, err := provider.GetVersions(ctx)
	if err != nil {
		return fmt.Errorf("read the version of the database: %w", err)
	}
	if current > target {
		return fmt.Errorf("a newer version of immich-stacker wrote the database (version %d, known is %d)", current, target)
	}
	return nil
}

// Files returns the files whose path starts with the prefix, with missing ones.
func (s *Store) Files(ctx context.Context, prefix string) ([]ports.File, error) {
	rows, err := s.queries.Files(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("read files from the database: %w", err)
	}
	files := make([]ports.File, len(rows))
	for i, row := range rows {
		files[i] = ports.File{
			Path: row.Path, Size: row.Size, Modified: row.ModifiedAt, SHA256: [32]byte(row.Sha256), Missing: row.Missing,
		}
	}
	return files, nil
}

// Tags returns the chosen tags of the files that are present, by path.
func (s *Store) Tags(ctx context.Context, prefix string, names []string) (map[string]map[string]jsontext.Value, error) {
	rows, err := s.queries.CurrentTags(ctx, postgresdb.CurrentTagsParams{Prefix: prefix, Names: names})
	if err != nil {
		return nil, fmt.Errorf("read tags from the database: %w", err)
	}
	files := make(map[string]map[string]jsontext.Value, len(rows))
	for _, row := range rows {
		var tags map[string]jsontext.Value
		if err := json.Unmarshal(row.Tags, &tags); err != nil {
			return nil, fmt.Errorf("read tags of %s from the database: %w", row.Path, err)
		}
		files[row.Path] = tags
	}
	return files, nil
}

// rejected are the classes of errors that come from the data of one file: data exception,
// broken constraint and exceeded limit.
var rejected = map[string]bool{"22": true, "23": true, "54": true}

// Save stores a new or changed file with its tags.
func (s *Store) Save(ctx context.Context, file ports.File, tags ports.Tags) error {
	text, err := storable(tags.JSON)
	if err != nil {
		return fmt.Errorf("save tags of %s: %w: %w", file.Path, ports.ErrRejected, err)
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		id, err := queries.SaveFile(ctx, postgresdb.SaveFileParams{
			Path: file.Path, Size: file.Size, ModifiedAt: stored(file.Modified), Sha256: file.SHA256[:],
		})
		if err != nil {
			return err
		}
		return queries.SaveTags(ctx, postgresdb.SaveTagsParams{
			FileID: id, Sha256: file.SHA256[:], Reader: tags.Reader, Tags: text,
		})
	})
	if problem, ok := errors.AsType[*pgconn.PgError](err); ok && rejected[problem.Code[:2]] {
		return fmt.Errorf("save %s: %w: %w", file.Path, ports.ErrRejected, err)
	}
	if err != nil {
		return fmt.Errorf("save %s: %w", file.Path, err)
	}
	return nil
}

// Touch stores the modification time of a file whose content is the same.
func (s *Store) Touch(ctx context.Context, file ports.File) error {
	n, err := s.queries.TouchFile(ctx, postgresdb.TouchFileParams{
		Path: file.Path, Size: file.Size, ModifiedAt: stored(file.Modified), Sha256: file.SHA256[:],
	})
	if err == nil && n == 0 {
		err = errors.New("the database holds other content")
	}
	if err != nil {
		return fmt.Errorf("save the time of %s: %w", file.Path, err)
	}
	return nil
}

// MarkMissing notes that files are gone. A file that is already missing keeps its first time.
func (s *Store) MarkMissing(ctx context.Context, paths []string) error {
	if _, err := s.queries.MarkMissing(ctx, paths); err != nil {
		return fmt.Errorf("mark missing files: %w", err)
	}
	return nil
}

// History returns the contents of a file, oldest first.
func (s *Store) History(ctx context.Context, path string) ([]ports.Version, error) {
	rows, err := s.queries.History(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("read the history of %s: %w", path, err)
	}
	versions := make([]ports.Version, len(rows))
	for i, row := range rows {
		versions[i] = ports.Version{
			Tags:      ports.Tags{Reader: row.Reader, JSON: row.Tags},
			SHA256:    [32]byte(row.Sha256),
			FirstSeen: row.FirstSeenAt,
			Current:   row.IsCurrent,
		}
	}
	return versions, nil
}

// Shifts returns the results of earlier comparisons.
func (s *Store) Shifts(ctx context.Context, method int, pairs []ports.Contents) (map[ports.Contents]domain.Shift, error) {
	wanted := make(map[ports.Contents]bool, len(pairs))
	first := make([][]byte, len(pairs))
	for i, pair := range pairs {
		wanted[pair], first[i] = true, pair.From[:]
	}
	rows, err := s.queries.Shifts(ctx, postgresdb.ShiftsParams{Method: int32(method), Contents: first}) //nolint:gosec // a small version number
	if err != nil {
		return nil, fmt.Errorf("read comparisons from the database: %w", err)
	}
	shifts := make(map[ports.Contents]domain.Shift, len(rows))
	for _, row := range rows {
		pair := ports.Contents{From: [32]byte(row.FromSha256), To: [32]byte(row.ToSha256)}
		if wanted[pair] {
			shifts[pair] = domain.Shift{Right: row.MovedRight, Down: row.MovedDown, Match: row.Match}
		}
	}
	return shifts, nil
}

// SaveShifts stores results of comparisons, always in the same order, so that two runs at the same time
// do not block each other.
func (s *Store) SaveShifts(ctx context.Context, method int, shifts map[ports.Contents]domain.Shift) error {
	params := postgresdb.SaveShiftsParams{Method: int32(method)} //nolint:gosec // a small version number
	pairs := slices.SortedFunc(maps.Keys(shifts), func(a, b ports.Contents) int {
		return cmp.Or(bytes.Compare(a.From[:], b.From[:]), bytes.Compare(a.To[:], b.To[:]))
	})
	for _, pair := range pairs {
		params.FromContents = append(params.FromContents, pair.From[:])
		params.ToContents = append(params.ToContents, pair.To[:])
		params.MovedRight = append(params.MovedRight, shifts[pair].Right)
		params.MovedDown = append(params.MovedDown, shifts[pair].Down)
		params.Matches = append(params.Matches, shifts[pair].Match)
	}
	if err := s.queries.SaveShifts(ctx, params); err != nil {
		return fmt.Errorf("save comparisons: %w", err)
	}
	return nil
}

// stored returns the time as the database keeps it.
func stored(t time.Time) time.Time { return t.Truncate(time.Microsecond) }

// storable removes what PostgreSQL does not accept in JSON. Cameras pad text with zero bytes,
// and old programs wrote text that is not UTF-8. Numbers keep all their digits.
func storable(tags jsontext.Value) ([]byte, error) {
	options := []jsontext.Options{jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)}
	decoder := jsontext.NewDecoder(bytes.NewReader(tags), options...)
	var out bytes.Buffer
	encoder := jsontext.NewEncoder(&out, options...)
	for {
		token, err := decoder.ReadToken()
		if errors.Is(err, io.EOF) {
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, err
		}
		if token.Kind() == '"' {
			token = jsontext.String(strings.ReplaceAll(token.String(), "\x00", ""))
		}
		if err := encoder.WriteToken(token); err != nil {
			return nil, err
		}
	}
}
