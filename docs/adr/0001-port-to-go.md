# 0001: Port to Go

- Status: accepted
- Date: 2026-12-21

## Context

The tool started as one Python file that uses only the standard library. Planned work
(a scheduled mode, configurable file naming, reading metadata from the original files)
will make it considerably larger.

## Decision

Port it to Go, for a single binary, a small image and static types. Speed is not a
reason: most of the time goes to file and network I/O.

The port must match the Python version before it gains new behaviour. The baseline is
the Python test suite and the result of a trial album: 730 files in 141 stacks.

## Consequences

- Both versions live in the repository until the port matches. The container image runs
  the Python version until then.
- Reading maker-specific metadata needs ExifTool. `0002-embed-exiftool.md` decides how to
  do that without installing Perl.
