# 0001: Use Go

- Status: accepted
- Date: 2026-12-21

## Context

The tool started as a single script. Planned work (a scheduled mode, configurable file naming,
reading metadata from the original files) will make it considerably larger, and it should run
for a long time beside Immich.

## Decision

Write it in Go, for a single binary, a small image and static types. Speed is not a reason:
most of the time goes to file and network I/O.

## Consequences

- The image needs no language runtime and uses a distroless base.
- The results of the first version are stored in `cmd/immich-stacker/testdata/`. The tests
  compare every run with them, so a change of behaviour is always visible.
- Reading maker-specific metadata needs ExifTool. `0002-embed-exiftool.md` decides how to
  do that without installing Perl.
