# immich-stacker

Immich has no automatic stacking. A photo archive that keeps several files per shot
(camera RAW, a processed DNG, exports) plus exposure brackets and bursts shows the same
picture two or three times in the timeline. `immich-stacker` groups those files into
Immich stacks through the API and picks the cover.

It creates and regroups **stacks only**. It never deletes, moves or edits a photo.

## What it groups

- **Versions:** files in one album whose names share the shot prefix
  `YYYYMMDD-HHMMSS-<counter>`, whatever subfolder they sit in.
- **Sequences:** brackets and bursts — shots from one camera with consecutive counters,
  taken moments apart. A bracket repeated back to back becomes one stack per bracket.

Cover, best first: export marked `final`, other export (JXL/JPEG/TIFF/HEIC/PNG), merged
DNG (HDR/pano), DxO DNG, camera DNG, in-camera JPEG, camera RAW. In a bracket the frame
nearest the middle exposure wins.

The file-naming scheme is currently fixed in the code; files that do not follow it are
left alone. See the docstring in `immich-stack.py` for the exact rules and known limits.

## Run

Create an Immich API key with `asset.read` and `stack.read/create/update/delete`, and
store it in a file. The run is a dry run unless `--apply` is given.

```sh
docker run --rm \
  -v /path/to/api-key:/run/secrets/immich-key:ro \
  -v immich-stacker-state:/state \
  ghcr.io/mutovkin/immich-stacker:edge \
  --url http://immich-server:2283 --key-file /run/secrets/immich-key \
  --path-prefix "/mnt/photos/2021"
```

Or without Docker (Python 3.10+, standard library only):

```sh
./immich-stack.py --url https://immich.example.com --key-file ~/.config/immich/api-key
```

Every `--apply` writes a journal under `~/.local/state/immich-stack/` (`/state` in the
image); `--undo <journal>` reverses that run.

**Run a new scope as a dry run first and read the largest stacks it prints.** A stack
that came out too small heals on the next run; one that came out too large is treated as
foreign from then on, so the journal is the way back.

## Test

```sh
python3 test-immich-stack.py
go test ./...
```

`task` formats, checks, tests and builds everything. It needs [Task](https://taskfile.dev),
[golangci-lint](https://golangci-lint.run) v2, [OpenSpec](https://openspec.dev) and Node.js
(for the spell check).

## Status

Tested against Immich v4.0.0. Planned: read bracket, burst and focus-stack metadata from
the original files instead of inferring it, use XMP ratings for cover choice, and a scheduled
mode for running beside Immich.

A port to Go is in progress under `cmd/`. Until it matches the Python version, use
`immich-stack.py`; the container image still runs it.
