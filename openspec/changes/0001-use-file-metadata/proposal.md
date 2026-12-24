# Proposal

## Why

Immich knows the name, date and exposure of a file, so the tool has to guess which frames
belong together. The files themselves say it. A survey of an archive with 39,791 Panasonic RAW
files compared the camera's own bracket tags with today's rules:

- 325 of 5,680 complete brackets (6 %) were grouped wrongly. About half of these had
  exposures in an order the rules do not expect.
- 1,476 of 7,940 groups were quick single shots that the camera did not mark as a bracket or
  burst.
- In a sample of 4,000 DNG files, 12 % of those made by DxO PureRAW do not have "DxO" in their name, so
  they rank as camera files when a cover is chosen.

Older files named `YYYYMMDD-HHMMSS` plus fractions of a second, without a counter, are not
grouped at all.

## What Changes

- **Scan:** a new `scan` command reads all tags from the original files and their XMP sidecars,
  and keeps them with a checksum in a PostgreSQL database of its own. Later scans read only new
  or changed files, and record what changed.
- **Brackets and bursts:** the camera's tags decide, in any exposure order. Today's rules stay
  for files without such tags.
- **Single shots:** frames that the camera marked as single are stacked only when they are at
  most 500 milliseconds apart, instead of 2 seconds. The limit is a setting.
- **Panoramas:** the frames of a panorama merged in Lightroom form one stack with it, also when
  every position is a bracket. This is off by default, because 87.5 % of the results match stacks
  made by hand, and the limit was 95 %.
- **Covers:** the final export stays first. In a sequence, the highest-rated frame then beats
  the middle exposure. A rejected file is never a cover while another file can be.
- **DxO versions:** the software tag identifies PureRAW files and their version. A new
  `outdated` command lists shots whose best PureRAW file is older than a given version.
- **File names:** patterns are configurable, and the default also accepts names without a
  counter.
- **Configuration:** every rule above is an option in a config file, an environment variable or
  a flag.
- **BREAKING:** the command gets subcommands. `immich-stacker --apply` becomes
  `immich-stacker run --apply`, and `--undo <journal>` becomes `immich-stacker undo <journal>`.
  No release has used the old form.

The database is optional. Without one, the tool works as it does now.

### Out of scope

- A schedule and a health check for running as a service. They come next and build on the
  configuration.
- Writing to photos, sidecars or Immich tags. Only stacks change.
- Reading the Lightroom catalog. It serves as test evidence only.
- Recognising panoramas that were never merged. Nothing in the files tells them from other pictures
  taken in a row.
- Databases other than PostgreSQL.

### Effect on existing stacks

Stacks change only with `--apply`. Expect these differences in the first dry run:

- Brackets that were split become one stack (`regroup`).
- A stack that now holds more files than intended is a `conflict` and is left alone. This
  includes stacks of single shots taken seconds apart.
- Covers can differ because of ratings and PureRAW detection. They stay as they are unless
  `--fix-covers` is given.

## Capabilities

### New Capabilities

- `configuration`: where settings come from and how they are checked
- `file-metadata`: scanning files, storing tags and checksums, finding outdated conversions

### Modified Capabilities

- `shot-grouping`: camera tags, merged panoramas and configurable names
- `cover-selection`: ratings, rejected files and detection of converted files by tag
- `command-line`: subcommands and new options

## Impact

- **Code:** new adapters for PostgreSQL, for reading files and for configuration. The domain
  gets the new rules and still imports none of them.
- **Dependencies:** cobra, viper, pgx, goose and go-exiftool-wasm. sqlc is used at build time.
- **Image:** grows by about 18 MB compressed. It needs read access to the photo folder and a
  database address.
- **CI:** tests run against a PostgreSQL service.
- **Privacy:** the database holds all tags, including GPS positions and names in keywords.
