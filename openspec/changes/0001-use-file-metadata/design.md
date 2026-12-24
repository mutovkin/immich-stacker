# Design

## Context

Immich reads the photos as an external library, so it never copies or changes them. The tool
gets the same folder read-only. Files and sidecars come from Lightroom, DxO PureRAW, Topaz and
Luminar, and the final image is an export in JPEG XL, JPEG or TIFF.

What the survey of 124,931 files showed:

| Topic | Finding |
|---|---|
| Panasonic | `BracketSettings` gives the bracket type, `SequenceNumber` the position, `BurstMode` the drive mode |
| Canon 7D, 40D | `BracketMode` marks every frame and `AEBBracketValue` its offset; there is no position |
| Canon Rebel XT | `AutoExposureBracketing` marks every frame, `BracketMode` stays 0; some files have no file number |
| PureRAW | `Software` is `DxO PureRAW`, `DxO PureRAW 3`, `5` or `6` |
| Merged files | `IsMergedPanorama` and `IsMergedHDR` are set; 54 of 75 panoramas link to a source sidecar |
| Ratings | mostly in DNG files and exports, seldom in RAW sidecars |
| Size | about 290 tags in a RAW file, 11 KB as JSON, 3.5 KB compressed |

Immich's own checksum of an external file is a hash of its path. It does not show changes.

## Goals / Non-Goals

**Goals:**

- Trust what the camera and the editing program recorded before guessing.
- Keep all tags, so later features need no new scan.
- Know for certain whether a file changed, and what changed in it.

**Non-Goals:**

- A general photo database or a search page.
- A choice of databases.

## Decisions

### PostgreSQL in a separate database

The tags go into a database of its own, never into the tables of Immich, whose schema can
change with every release. It can be on the same server under its own user. SQLite was
considered and could hold this many rows. PostgreSQL was chosen because Immich already needs
one, and other programs can query it.

Access goes through an interface in `internal/ports`, so the rules do not know the database.
Queries are written in SQL, `sqlc` turns them into Go for `pgx`, and `goose` applies the
embedded migrations at the start of a command that uses the database, under a lock. The tool
refuses a database that holds tables of another program, so naming the one of Immich by mistake
changes nothing. It also refuses one that a newer version of the tool has written.

### Tables

- `file`: path, size, modification time, SHA-256, time of the last scan, and since when it is
  gone. The few values the rules need become columns together with the rules that use them:
  capture time, camera, serial number, bracket type, position and offset, drive mode, exposure,
  rating, rejected, software, merge type, document and source document IDs.
- `file_tags`: all tags of a file as `jsonb`, one row for every content seen, with its checksum
  and time. The row with the checksum of the file is current, so content that comes back needs no new
  row. The difference between two rows shows what changed.

A sidecar is a file of its own and is linked to its original by path. Large binary tags such
as previews are left out. The columns can be filled again from `file_tags` without reading
the photos.

### Detecting changes

Hashing a whole archive takes hours over a network: 3.5 TB at 1 Gbit/s is about 9 hours. A scan
therefore compares path, size and modification time, and reads and hashes only files that are
new or differ. `scan --verify` hashes everything, for an occasional full check. A file that
was only touched gets the same checksum, and no new tag row. If `--verify` finds other content
behind the same size and date, the scan warns, because no program changes a photo that way.

A network drive that is not mounted looks like an empty folder. The scan therefore stops if it
finds nothing where the last one found files, and marks nothing as missing if a part of the
folder cannot be read. A file that was missing and comes back unchanged is not read again.

A checksum and tags must belong together. A file that changes between the two is reported and read
by the next scan. Size and date alone cannot show every such change, so files up to 8 MB and
files changed within the last minute are hashed again after their tags have been read.

### Files with much edit data

Lightroom stores the pixels of its generative tools in the XMP data of a DNG. Of 30,461 DNG files,
37 have more than 2 MB of it and the largest has 48 MB. The ExifTool interpreter needs about 40
times as much memory and keeps it. Such a file is read by a second process of the same program,
one at a time. Two of 39,223 sidecars are that large too. Among 9,700 JPEG, JPEG XL, PNG and
Photoshop files the maximum is 0.7 MB, so those formats are not checked. If the system ends that process for lack of memory, only this file fails, and
the scan continues.

### Code in the photo folder

ExifTool runs the Perl code of a file `.ExifTool_config` in the working folder, and Perl looks
there for modules it does not have. A scan therefore names a harmless config file and changes its
working folder to `/` after it has opened the photo folder.

### Order of evidence for sequences

1. A merged panorama and its frames.
2. Camera tags: consecutive counters with one bracket type and rising positions, or for Canon,
   frames of one AEB series with distinct offsets close in time.
3. The rules based on time and exposure, for files whose tags say nothing.

Two frames of which the tags say different things are not joined.

A position counts more than the clock. In 133 of 21,448 pairs of the survey, the capture times
of two frames of one series are seven or eight hours apart, because a program has corrected the
time zone of only one of them. The time in the file name was right each time. So one clock
is enough, and for frames without a gap in their positions it only has to agree within a minute
and three exposure times. A camera needs up to 2.3 exposure times for its dark frame, and a full
buffer delayed one frame by 13 seconds.

Single shots of the DC-FZ80 also have a position, which counts on through the day. It is ignored
unless the burst mode is on. Counters go from 1197343 to 1207344 when the camera starts a new
folder, so the folder and the file are compared separately. With these rules, 5,679 of the 5,680
complete brackets of the survey are one group each, against 3,775 with times and exposures. The
last one also holds a copy of one of its frames, which belongs there.

Files named only by time have no counter, but Canon cameras write a file number that takes its
place. Canon bursts have no position, so they follow the rule for single shots.

Frames that the camera marked as single are joined only when the pause between them, from the
end of one exposure to the start of the next, is at most `grouping.quick-shot-pause`. Shots
seconds apart are separate pictures; shots milliseconds apart are one moment. In the survey,
170 pairs were up to 500 ms apart and 599 between 500 ms and one second, where pressing the
button again by hand begins. The default is therefore 500 ms, and 0 turns the rule off.

Drones and exports say nothing about the sequence. In two years of photos, all 27 such groups with
different exposures were real brackets, and 19 of 21 with the same exposure were single shots or
parts of a panorama, one to two seconds apart. So the second kind follows the same rule.

### Panoramas

The merged file records three of its frames: the one it is named after, the last one through its
capture time, and the first one through `OriginalDocumentID` or `PreservedFileName`. The rule takes
everything between them. An earlier draft started at one linked frame and took neighbours with
equal camera, focal length and orientation. Measured against 63 panoramas stacked by hand in
Lightroom, it gave the same stack for at most 36, because pauses within a panorama reach 142 seconds
and some panoramas mix focal lengths or orientations. The rule with three frames gives the same
stack for 56 of 64.

The other eight:

- One stack holds only the merged HDR file of each position. The group has the frames as well.
- Four groups have 1 to 13 more frames, taken during the panorama but not in the stack.
- One group also has an older panorama of the same scene.
- Two groups lack frames, 1 of 23 and 2 of 3.

So 87.5 % match, and fewer than the 95 % that this change set as the limit. The rule ships switched
off, because a stack that is too large does not heal.

Panoramas without a merged file are not counted in the report. Runs of at least three frames with
equal exposure, focal length and orientation were tried as a sign. The survey has 4,233 of them, and
only 60 belong to known panoramas. With at least six portrait frames, 7 of 56 do.

### Missing metadata must not change stacks silently

If a database is configured but cannot be reached, the run fails. Falling back to guessing
would plan other stacks than the run before. `run` scans new files in its scope first, and a
file that cannot be read is reported and left out of sequences.

### Configuration

cobra gives the subcommands, viper combines the sources. The order is flag, environment
variable, config file, default. Unknown keys in the file are an error, so a typing mistake is
noticed. Secrets are read from files named by an option. The database password can also be in
the standard `PGPASSFILE`.

```yaml
immich:
  url: https://immich.example.com
  key-file: /run/secrets/immich-key
library:
  root: /mnt/photos        # as Immich sees it
  mount: ""                # as this program sees it; empty: the same as root
  id: ""
  path-prefix: ""
database:
  url: ""                  # empty: no scan, guess from Immich data
  password-file: ""
scan:
  workers: 2
grouping:
  gap: 2s
  camera-tags: true
  quick-shot-pause: 500ms  # 0: never stack single shots
  panoramas: false
  panorama-gap: 3m
  name-patterns: []        # empty: the built-in patterns
cover:
  rating: true             # the highest-rated frame beats the middle exposure
  skip-rejected: true
  prefer: newest           # or format, for exports of one frame
  formats: [jxl, jpg, heic, tif, png]
output:
  log-format: text
  show: 8
journal-dir: ""            # empty: the same folder as today
```

`--apply` and `--fix-covers` stay flags. A config file must not turn a dry run into a change
unnoticed.

## Risks / Trade-offs

- [The first scan is long, because it reads every byte] → Several workers,
  progress events, and a scan that continues where it stopped.
- [go-exiftool-wasm is young] → It stays behind an interface, and a test compares it with stored
  output of ExifTool for one file per camera and program.
- [Rejected and rating values differ between programs] → Only the XMP fields that Lightroom
  writes are used. The sidecar beats the RAW file, because cameras write a rating of 0.
- [The database holds private data] → Documented. Nothing from it is logged except file names.
- [The change is large] → The task groups are separate pull requests, and each leaves the tool
  working.

## Migration Plan

1. Configuration and subcommands, no change of rules.
2. Database and `scan`, not yet used for stacks.
3. New rules, each with its option. A dry run on the trial album is compared with the one before.
4. A dry run on one album from each camera, read by the owner, before any wider `--apply`.
5. To go back, leave `database.url` empty.
