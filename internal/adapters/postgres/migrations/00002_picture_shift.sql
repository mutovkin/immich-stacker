-- +goose Up
CREATE TABLE picture_shift (
    from_sha256 bytea NOT NULL CHECK (length(from_sha256) = 32),
    to_sha256 bytea NOT NULL CHECK (length(to_sha256) = 32),
    method integer NOT NULL,
    moved_right double precision NOT NULL,
    moved_down double precision NOT NULL,
    match double precision NOT NULL,
    compared_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (from_sha256, to_sha256, method)
);
COMMENT ON TABLE picture_shift IS 'How the view moved between two photos, to find panoramas';
COMMENT ON COLUMN picture_shift.from_sha256 IS 'Checksum of the content of the first file, as in table file';
COMMENT ON COLUMN picture_shift.method IS 'Version of the comparison; another version compares again';
COMMENT ON COLUMN picture_shift.moved_right IS 'In widths of the picture, as the camera stored it';
COMMENT ON COLUMN picture_shift.moved_down IS 'In heights of the picture, as the camera stored it';
COMMENT ON COLUMN picture_shift.match IS 'How well the pictures match; different scenes seldom reach 5';

-- +goose Down
DROP TABLE picture_shift;
