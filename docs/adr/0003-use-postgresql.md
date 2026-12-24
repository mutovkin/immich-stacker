# 0003: Keep file metadata in a PostgreSQL database

- Status: accepted
- Date: 2026-12-22

## Context

Reading the tags of a large archive takes hours, and later features need more of them than the
grouping rules do. The tool therefore keeps all tags, with a checksum of each file to see what
changed. A test archive has 125,000 files with about 11 KB of tags per RAW file.

## Decision

Use PostgreSQL 14 or later, in a database of its own. Write the queries in SQL and let
[sqlc](https://sqlc.dev) generate the Go code for [pgx](https://github.com/jackc/pgx). Apply the
migrations with [goose](https://github.com/pressly/goose) when a command opens the database.

SQLite could hold this many rows and needs no server. PostgreSQL was chosen because every Immich
installation already has one, and other programs can query it at the same time.

## Consequences

- Without a database the tool still works, with what Immich knows about the files.
- The tool never uses the database of Immich, whose tables can change with every release. It
  refuses to create its tables next to those of another program.
- Tests need the PostgreSQL programs. CI tests the oldest and the newest supported version.
- The database holds private data, such as places and serial numbers. It needs the same care as
  the photos.
