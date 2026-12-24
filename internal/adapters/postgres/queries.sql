-- name: Files :many
SELECT path, size, modified_at, sha256, (missing_since IS NOT NULL)::bool AS missing
FROM file
WHERE starts_with(path, sqlc.arg(prefix))
ORDER BY path COLLATE "C";

-- name: SaveFile :one
INSERT INTO file (path, size, modified_at, sha256)
VALUES (sqlc.arg(path), sqlc.arg(size), sqlc.arg(modified_at), sqlc.arg(sha256))
ON CONFLICT (path) DO UPDATE
SET size = excluded.size,
    modified_at = excluded.modified_at,
    sha256 = excluded.sha256,
    scanned_at = now(),
    missing_since = NULL
RETURNING id;

-- name: SaveTags :exec
INSERT INTO file_tags (file_id, sha256, reader, tags)
VALUES (sqlc.arg(file_id), sqlc.arg(sha256), sqlc.arg(reader), sqlc.arg(tags))
ON CONFLICT (file_id, sha256) DO UPDATE
SET reader = excluded.reader,
    tags = excluded.tags;

-- name: TouchFile :execrows
UPDATE file
SET modified_at = sqlc.arg(modified_at),
    scanned_at = now(),
    missing_since = NULL
WHERE path = sqlc.arg(path) AND size = sqlc.arg(size) AND sha256 = sqlc.arg(sha256);

-- name: MarkMissing :execrows
UPDATE file
SET missing_since = now()
WHERE path = ANY(sqlc.arg(paths)::text[]) AND missing_since IS NULL;

-- name: History :many
SELECT t.sha256, t.first_seen_at, t.reader, t.tags, t.sha256 = f.sha256 AS is_current
FROM file_tags AS t
JOIN file AS f ON f.id = t.file_id
WHERE f.path = sqlc.arg(path)
ORDER BY t.first_seen_at, t.sha256;

-- name: CurrentTags :many
SELECT f.path, coalesce((
    SELECT jsonb_object_agg(e.key, e.value)
    FROM jsonb_each(t.tags) AS e
    WHERE e.key = ANY(sqlc.arg(names)::text[])
), '{}')::jsonb AS tags
FROM file AS f
JOIN file_tags AS t ON t.file_id = f.id AND t.sha256 = f.sha256
WHERE starts_with(f.path, sqlc.arg(prefix)) AND f.missing_since IS NULL;

-- name: ForeignTables :one
SELECT count(*)
FROM pg_catalog.pg_class AS c
JOIN pg_catalog.pg_namespace AS n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
    AND n.nspname <> 'information_schema'
    AND NOT starts_with(n.nspname::text, 'pg_')
    AND NOT EXISTS (
        SELECT 1
        FROM pg_catalog.pg_class AS g
        JOIN pg_catalog.pg_namespace AS s ON s.oid = g.relnamespace
        WHERE g.relname = sqlc.arg(version_table)::text AND s.nspname = current_schema()
    );

-- name: Encoding :one
SELECT current_setting('server_encoding')::text AS encoding;

-- name: Shifts :many
SELECT from_sha256, to_sha256, moved_right, moved_down, match
FROM picture_shift
WHERE method = sqlc.arg(method) AND from_sha256 = ANY(sqlc.arg(contents)::bytea[]);

-- name: SaveShifts :exec
INSERT INTO picture_shift (method, from_sha256, to_sha256, moved_right, moved_down, match)
SELECT
    sqlc.arg(method)::integer,
    unnest(sqlc.arg(from_contents)::bytea[]),
    unnest(sqlc.arg(to_contents)::bytea[]),
    unnest(sqlc.arg(moved_right)::double precision[]),
    unnest(sqlc.arg(moved_down)::double precision[]),
    unnest(sqlc.arg(matches)::double precision[])
ON CONFLICT DO NOTHING;
