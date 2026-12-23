# Design

## Context

`immich-stack.py` is one file: name parsing, grouping, planning, the API client, the
journal and the report. The behaviour to keep is in `./specs/`. The Go module has a command
stub and empty `internal/domain`, `internal/ports` and `internal/adapters` packages.

## Goals / Non-Goals

**Goals:**

- Prove that both versions behave the same by comparing them, not by reading the code.
- Keep the grouping rules free of network and file access, so later changes can test them
  in isolation.

**Non-Goals:**

- Better report formatting, faster runs, or a configuration file.
- Extension points for features that do not exist yet.

## Decisions

### Packages

| Package | Holds | May import |
|---|---|---|
| `internal/domain` | assets, file kinds, grouping, cover choice, planning | nothing internal |
| `internal/ports` | interfaces for reading assets, the stack store and the journal | `domain` |
| `internal/adapters/immich` | HTTP client | `domain`, `ports` |
| `internal/adapters/journal` | JSON Lines reader and writer | `domain`, `ports` |
| `internal/app` | dry run, apply, undo, report | `domain`, `ports` |
| `internal/immichtest` | simulated Immich server and library, for tests and the image check | nothing internal |
| `cmd/immich-stacker` | options and wiring | all |

`internal/app` is new. Without it, apply and undo would sit in `domain`, which must not do
input or output, or in `cmd`, where they are hard to test.

### Standard library only

`flag`, `net/http` and `encoding/json` cover the whole tool. A command-line library was
considered; eleven options do not justify a dependency. `flag` ignores nothing silently but
accepts extra arguments, so the command rejects those itself.

### Report text

The report keeps the lines and order of the Python version, so both can be compared. Two
things differ. Counts and lists are plain, such as `create: 3, ok: 138`, instead of printed
dictionaries and lists. A `cover-differs` line says "this tool" instead of "the script". The
comparison applies both to the Python text first. Printing dictionaries from Go was
considered, but the format would outlive the script it came from.

This makes order part of the behaviour. Go maps have no stable order, so groups and counts
are kept in slices in the order they first appear, and sorting is stable.

### JSON logs

The container's output goes to a central log store, where a report of many lines is hard to
search. `--log-format json` logs events with `log/slog` instead. This is the one addition to
the port, made at the owner's request. Text stays the default, so the comparison with the
Python version still holds. The image sets the option in its entry point, and a later
`--log-format text` overrides it. A run logs a few lines, because log shippers limit the rate.

### Comparison test

A Go test starts a simulated Immich server with an invented library and runs both versions
against it: dry run, `--apply`, a second `--apply`, and `--undo`, including each version
undoing the other's journal. It compares reports, exit codes, the requests that change data
and the parsed journals. Journal names contain the time, so the test replaces them before
comparing. The test may skip when `python3` is missing locally, but fails in CI.

### Removing Python

Before the script is deleted, the test stores the results that both versions agreed on in
`testdata/`: reports, requests and a journal. The comparison then becomes a test against
these files, so the behaviour stays covered without Python.

The script goes only after the trial album gives the same result with both versions, because
that comparison cannot be repeated later without going back in the Git history.

This change folder describes the script, so archiving it would keep the references. After the
specs are merged into `openspec/specs/`, the archived folder is deleted. Git keeps it.

### Translation details

- **Pattern:** Go regular expressions have no lookahead. The one in the shot pattern can be
  dropped, because the counter match already takes every digit.
- **Times:** accept ISO 8601 with or without a zone, and treat a missing zone as UTC. Keep
  "no capture date" separate from "date taken from the file".
- **Exposure:** `exposureTime` can be a fraction in text, a number in text, or a number.
  Unknown values stay unknown and never become zero.
- **Equal candidates:** Python's `max` and `min` keep the first of equals. The Go code does
  the same.

### Redirects are refused

Go would send the custom API key header along to a redirect target, even on another host.
The client reports a redirect as an error instead. Following redirects within one host was
considered, but a redirected POST can turn into a GET, so the first request would fail anyway.

### Image

The build stage uses the official `golang` Alpine image and compiles with `CGO_ENABLED=0`, so
the binary is static. The final stage is `gcr.io/distroless/static-debian`, which has CA
certificates and time zone data but no shell or package manager. Both images use the latest
stable release at the time of the task, pinned by digest.

The container keeps user 1000, `HOME=/state` and the `/state` volume, so existing volumes stay
writable. Distroless has no `adduser` or `mkdir`, so the user is given by number and an empty
`/state` directory with the right owner is copied from the build stage.

- `scratch` is about as small, but certificates and time zone data would have to be copied in.
- `alpine` was the first choice, because ExifTool needs Perl. `docs/adr/0002-embed-exiftool.md`
  removes that need. If ExifTool ever has to be installed as a package, only the final stage
  changes.

### Dependabot

Pinned images and actions get no security fixes until someone changes the pin. Dependabot
checks `docker`, `github-actions` and `gomod` weekly and opens pull requests, which CI tests
before the owner merges them. Nothing merges by itself. Renovate was considered; it can also
update versions written in `Taskfile.yml`, but it needs an extra app on the repository. Those
tool versions, and the ones written in CI commands, are updated by hand.

## Risks / Trade-offs

- [Python and Go may round `log2` differently in the last digit, which can decide between
  two equally near bracket frames] → The simulated library includes brackets with an even
  number of frames, and the trial album is compared in full. If a difference appears, stop
  and decide on a rule with the owner instead of adjusting the test.
- [The simulated library misses something real files do] → The image switches only after the
  trial album gives identical reports.
- [A crash between deleting a stack and writing its journal line loses that record] → The
  Python version has the same weakness. This change keeps the behaviour. Writing the intent
  before the change is a follow-up to do before scheduled mode.
- [Go makes its first real `--apply` after the script is gone] → The comparison covers `--apply`
  and `--undo` on the simulated server, and the first live run is one small scope with its
  journal kept.
- [Two versions exist for a while] → No new behaviour goes into either until the port is done.

## Migration Plan

1. Merge the Go version. The image still runs Python.
2. Compare both versions on the trial album with a dry run.
3. Switch the image and check it in CI.
4. Remove the script and every mention of Python.
5. To go back, use an image published before the switch. Journals and stacks work with both
   versions.
