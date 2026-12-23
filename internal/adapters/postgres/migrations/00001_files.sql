-- +goose Up
CREATE TABLE file (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    path text NOT NULL UNIQUE,
    size bigint NOT NULL,
    modified_at timestamptz NOT NULL,
    sha256 bytea NOT NULL CHECK (length(sha256) = 32),
    scanned_at timestamptz NOT NULL DEFAULT now(),
    missing_since timestamptz
);
COMMENT ON TABLE file IS 'Every file seen in the photo folder, with its state at the last scan';
COMMENT ON COLUMN file.path IS 'Path inside the photo folder, with forward slashes';
COMMENT ON COLUMN file.sha256 IS 'Checksum of the current content; selects the current row of file_tags';
COMMENT ON COLUMN file.missing_since IS 'When a scan first did not find the file any more';

CREATE TABLE file_tags (
    file_id bigint NOT NULL REFERENCES file ON DELETE CASCADE,
    sha256 bytea NOT NULL CHECK (length(sha256) = 32),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    reader text NOT NULL,
    tags jsonb NOT NULL CHECK (jsonb_typeof(tags) = 'object'),
    PRIMARY KEY (file_id, sha256)
);
COMMENT ON TABLE file_tags IS 'The tags of each content a file has had';
COMMENT ON COLUMN file_tags.reader IS 'Program and version that read the tags';

-- +goose Down
DROP TABLE file_tags;
DROP TABLE file;
