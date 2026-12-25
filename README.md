# immich-stacker

Immich has no automatic stacking. A photo archive that keeps several files per shot
(camera RAW, a processed DNG, exports) plus exposure brackets and bursts shows the same
picture two or three times in the timeline. `immich-stacker` groups those files into
Immich stacks through the API and picks the cover.

It changes **stacks only**, and albums if you ask for them. It never deletes, moves or edits a photo.

## What it groups

- **Versions:** files in one album whose names share the shot prefix
  `YYYYMMDD-HHMMSS-<counter>`, whatever subfolder they sit in.
- **Sequences:** brackets and bursts, which are shots from one camera with consecutive counters,
  taken moments apart. A bracket repeated back to back becomes one stack per bracket.
- **Panoramas:** if you turn it on, the frames of a merged panorama, and series whose pictures show
  that the camera turned step by step. This needs a database.

Cover, best first: export marked `final`, other export (JXL/JPEG/TIFF/HEIC/PNG), merged
DNG (HDR/pano), DxO DNG, camera DNG, in-camera JPEG, camera RAW. In a bracket, the frame with the
best rating wins, or else the one nearest the middle exposure. Rejected photos are avoided. Ratings
need a [scan](#scan-the-photo-files).

Files whose names follow none of the patterns are left alone. You can set your own patterns. [docs/grouping.md](docs/grouping.md) has the exact rules and known limits.

It can also fill three [albums](docs/albums.md): edited photos, merged HDR photos and panoramas.

## Run

Create an Immich API key with `asset.read` and `stack.read/create/update/delete`, and
store it in a file. Albums need `album.read/create` and `albumAsset.create/delete` too. A run is a
dry run unless `--apply` is given.

```sh
docker run --rm \
  -v /path/to/api-key:/run/secrets/immich-key:ro \
  -v immich-stacker-state:/state \
  ghcr.io/mutovkin/immich-stacker:0.1.0 run \
  --url http://immich-server:2283 --key-file /run/secrets/immich-key \
  --path-prefix "/mnt/photos/2021" --log-format text
```

The image logs one JSON event per line by default, for log collectors. `--log-format text`
prints the report with the planned stacks instead. Use it to review a dry run.

Or without Docker, with Go 1.27 or later:

```sh
go build -o bin/immich-stacker ./cmd/immich-stacker
bin/immich-stacker run --url https://immich.example.com --key-file ~/.config/immich/api-key
```

The commands are `run`, `serve`, `healthcheck`, `undo`, `scan` and `outdated`; `immich-stacker run --help` lists the options.

Every `--apply` writes a journal under `~/.local/state/immich-stack/` (`/state` in the
image); `immich-stacker undo <journal>` reverses that run. To go back over several runs, undo the
latest one first. The undo writes a journal too, and leaves alone what you changed since. Only one
run or undo at a time can change stacks. They share the file `lock` in the journal folder for that, so the
folder must be on a drive that supports locks.

**Run a new scope as a dry run first and read the largest stacks it prints.** A stack
that came out too small heals on the next run. One that came out too large stays until you undo the
run or use `--restack`.

`run --restack` replaces stacks that no longer match, after a change of the rules or a bug. It splits
them, joins them or moves files between them, but only stacks that this tool made and nobody changed
since. [docs/grouping.md](docs/grouping.md#replace-stacks-that-no-longer-match) explains the steps.

## Run beside Immich

`serve --apply` runs as a container next to Immich and stacks new photos within the hour. If nothing is
new, it costs almost nothing. It does not make a stack again that you took apart.
[docs/service.md](docs/service.md) has a compose file and explains the first start, the log, the health
check and updates.

## Scan the photo files

`scan` stores the tags of every photo and XMP sidecar in a PostgreSQL database, together with a
checksum. With the same options, `run` reads new files first and then takes brackets and bursts
from the camera's own tags instead of guessing them from times and exposures. The first scan of a
large library takes hours, so start it with `scan`. [docs/metadata.md](docs/metadata.md) explains
what is stored and how to look at it, and [docs/grouping.md](docs/grouping.md) how it is used.

```sh
docker run --rm \
  -v /path/to/photos:/mnt/photos:ro \
  -v /path/to/db-password:/run/secrets/db-password:ro \
  ghcr.io/mutovkin/immich-stacker:0.1.0 scan \
  --database-url postgres://stacker@database/stacker \
  --database-password-file /run/secrets/db-password
```

The scan only reads the photo folder. The database must be one of its own, never the one of
Immich.

## Settings

Copy [config.example.yaml](config.example.yaml) to `~/.config/immich-stacker/config.yaml`
(`/state/.config/immich-stacker/config.yaml` in the image), or name another file with `--config`
or `IMMICH_STACKER_CONFIG`. A setting comes from the first of these that has it:

1. a flag, such as `--gap 3s`
2. an environment variable, such as `IMMICH_STACKER_GROUPING_GAP=3s`
3. the config file, such as `gap: 3s` under `grouping:`
4. the default

Unknown settings, empty variables and settings without a value stop the command, so a mistake in
`path-prefix` cannot widen a run to the whole library. To choose the whole library, leave the
setting out or write `path-prefix: ""` in the config file. `--apply` and `--fix-covers` are flags only. The image sets
`IMMICH_STACKER_OUTPUT_LOG_FORMAT=json`, which wins over the config file.

## Test

```sh
go test ./...
```

`task` formats, checks, tests and builds everything. It needs [Task](https://taskfile.dev),
[golangci-lint](https://golangci-lint.run) v2, Node.js (for the spell check and
[OpenSpec](https://openspec.dev)) and the PostgreSQL programs, from which it starts a temporary
server. Plain `go test ./...` leaves out the tests that need a database.

## Status

Tested against Immich v4.0.1. `serve` needs Immich 4. The image is for `linux/amd64`. The tag `edge` is the
newest state of `master`.
