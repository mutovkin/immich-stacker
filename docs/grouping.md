# Grouping rules

How `immich-stacker` decides which files form a stack and which file is the cover.
[tag-findings.md](tag-findings.md) has the evidence from real photos behind these rules.

## File names

Two forms of names are recognised. Anything may follow them. Files with other names are counted as
unmatched and left alone.

- `YYYYMMDD-HHMMSS-<prefix><counter>`. The prefix is optional and holds letters or underscores, such
  as `P` or `IMG_`. The counter has at least three digits.
- `YYYYMMDD-HHMMSS`, with up to nine more digits for the fraction of the second. Everything up to
  the last number that may tell two pictures apart belongs to the shot, such as `_2` in
  `20100123-153505_2.CR2` and `_IMG_1234` in `20210906-120000_IMG_1234-DxO.dng`. A number is part of
  the version if it follows a word for one, as in `-HDR-2`, `-Pano-556` and `-Edit-3`, or gives a
  size, as in `-2048px`. With a zero in front, as in `-HDR_0012`, it is a counter. These shots join
  a sequence only if the camera wrote a file number or marked them as a bracket.

Not every number is a counter. These names follow the second form:

- more than seven digits, which are a date, as in `20210906-120000-IMG_20210906_120000.jpg`
- a folder, year or short date before another number, as in `20210906-120000-100_1234.jpg` and
  `20210906-120000-Paris_2021_0012.jpg`
- the number of a burst after it, as in `20210906-120000-IMAG0049_BURST002.jpg`

A number after the counter of a camera is a version, as in `20210906-120000-IMG_1234-2.jpg`.

`grouping.name-patterns` replaces these forms with your own.

If a name has only a time or only a counter, two RAW files with this name are different pictures,
and so are two DNG files from the camera. All files of that name are left alone.

An album is the first two folders below the library root: `<year>/<album>`.

## Versions

Files of one album whose names share date, time, prefix and counter are versions of one shot,
whatever subfolder they are in. A shot found in several albums is reported, not merged.

## Sequences

Brackets and bursts are shots from one camera with consecutive counters. With a database, the camera
decides which of them belong together. Without one, the times and exposures do.

### With a database

`run` first reads new and changed files, as `scan` does, and then uses what the camera wrote into
them. The converted DNG files of DxO PureRAW still hold these tags. The first rule that fits
applies:

- **Position in a series.** Panasonic cameras number the frames of each bracket and burst. Frames
  belong together if their positions rise with their counters, in any order of exposures and even if
  the clock of one of them is wrong. If a frame between them is missing, the pause must also be
  within `grouping.gap`.
- **Exposure offset.** Canon cameras write the offset of each frame of an automatic bracket. Frames
  within `grouping.gap` belong together until an offset is repeated, or until a frame without an
  offset follows a shorter and a longer exposure. This also works if neither the names nor the tags
  have a number.
- **Single shots.** They are joined only if the pause, from the end of one exposure to the start of
  the next, is at most `grouping.quick-shot-pause`, 500 ms by default. Shots that are milliseconds
  apart show one moment, and shots that are seconds apart are different pictures. With 0 they are
  never joined. If the times of two shots contradict each other, because the second one starts long
  before the first exposure ends, they are not joined either. Two files with the same time are one
  moment, such as the two of a high resolution mode, unless the clock of the camera stands still.
  The bursts of cameras that write no position follow the same rule.
- **Nothing known.** Drones, phones and exports without these tags say nothing about the sequence.
  Frames with different exposures are grouped by time and exposure, as below, because they can be a
  bracket. Frames with the same exposure are single shots, for which the pause above counts. If the
  files do not hold the fraction of the second, they have to be from the same second.

The limits for pauses grow with long exposures, because cameras take a dark frame of the same length
after them. If the name of a file has no counter, the file number that Canon cameras write takes its
place.

A file that is not in the photo folder or cannot be read is reported. If this leaves a shot without
any tags, or only with those of an export that say nothing about the sequence, it does not join one.
If the database or the photo folder cannot be reached, `run` stops, because guessing would plan
other stacks than the run before.

`grouping.camera-tags: false` turns these rules off.

#### Panoramas

`grouping.panoramas: true` joins a panorama merged in Lightroom with the frames it was made from,
and with all their versions. If each position is a bracket, the brackets join as a whole, so an HDR
panorama is one stack.

The merged file records three of its frames. It is named after one of them, it has the capture time
of the last one, and it keeps the document identifier or the file name of the first one. Raw files
have this identifier in their XMP sidecar. All frames of the camera between these three belong to
the panorama. If two of them are more than `grouping.panorama-gap` apart, 3 minutes by default, the
panorama stays with the frame it is named after.

This is off by default, because a frame taken in between and left out of the merge joins too. Of 64
panoramas that had been stacked by hand in Lightroom, 56 gave the same stack. Most of the others got
additional frames, all from between the first and the last one.

#### Panoramas that were never merged

`grouping.find-panoramas: true` finds panoramas by their pictures. Brackets and bursts are found
first. Each of them, and each single shot, is one position of the camera. The program then compares
the small pictures inside the photos of neighbouring positions and finds how far the view moved.
Positions form a panorama if all of these are true:

- The same camera took them, held the same way and with the same focal length.
- The view moves sideways, always in the same direction. It counts how the camera was held, so an
  upright camera is no problem. Movement up or down is no panorama.
- There are at least 4 positions (`panorama-positions`), and all steps together move the view by at
  least half the width of a picture (`panorama-movement`). Less is a change of the framing.
- No step moves the view up or down by more than 6 % of the picture (`panorama-drift`).
- No step is more than 3 times as large as the usual one (`panorama-step`), and no pause is longer
  than 30 seconds (`panorama-pause`).

A position whose view did not move, such as a repeated shot, joins the panorama without counting. If
the direction changes, a new panorama begins.

The cover is the middle position. A merged file, an export or a higher rating still wins.

This is off by default, because it is a guess: about one in nine was wrong in a
[test with other years](tag-findings.md#panoramas-that-were-never-merged). Most of those were a
person or an animal that the camera followed. Dissolve a wrong stack in Immich. The journals tell
which stacks were found this way, so no later run makes it again. Its brackets become stacks of
their own.

If the brackets are stacks already, a run with `--apply` replaces them with the panorama. The
results of the comparisons are kept in the database, and a second run reads no pictures. The report
counts the shots whose picture is missing or damaged, such as HEIC photos of phones. They join no
panorama.

### Without a database

The capture times and the times in the file names must both be within `--gap` seconds, plus the
exposure time of the previous shot. File names hold whole seconds, so they get one extra second.

Shots without an EXIF capture date never join a sequence. Immich uses the file date for them, and
files written in one batch are seconds apart whatever day they were taken.

A bracket repeated back to back becomes one stack per bracket. A new stack starts when a frame's
exposure falls back inside the range that the sequence already covers.

## Cover

The best kind of file wins, in this order:

1. export marked `final`
2. other export (JPEG XL, JPEG, HEIC, TIFF, PNG)
3. merged DNG (HDR or panorama)
4. DxO DNG
5. camera DNG
6. in-camera JPEG or HEIC: only the shot in its name, beside a RAW file or a DNG
7. camera RAW

In a sequence, the shot nearest the median exposure wins. That is the 0 EV frame of a symmetric
bracket. Among several files of that shot, the most recently modified one wins. With
`cover.prefer: format`, the order in `cover.formats` counts more than the date.

With a database, the tags of the files add these rules:

- The software tag tells whether a DNG is from DxO, and the merge tags whether it is an HDR or a
  panorama, whatever its name is.
- A JPEG that an editing program wrote is an export, even with a plain name beside its RAW file.
- A file that is rejected is a cover only if there is no other. A rejected photo has the rating -1
  or the flag for it. `cover.skip-rejected: false` turns this off.
- In a sequence, the shot with the most stars beats the one with the middle exposure. All files and
  sidecars of a shot count, but the kind of file counts more than the stars. `cover.rating: false`
  turns this off.
- Of two PureRAW files of one shot, the one from the newer version wins. Both beat a DNG from
  another DxO program.
- The sidecar `A.xmp` belongs to the RAW file, such as `A.rw2`. The sidecar of another file has its
  whole name, as in `A.jpg.xmp`.

## Existing stacks

- A stack that lies wholly inside an intended group is replaced by the larger one.
- A stack that also holds other files is reported and left alone. That includes larger stacks that
  were made without a database.
- A stack with the right files but another cover is left alone, because that may be your own choice.
  `--fix-covers` changes it.

### Replace stacks that no longer match

When a rule or a setting changes, older stacks can hold files that no longer belong together. A dry
run tells how many. `--restack` replaces them, and is only a flag, so that no setting can rearrange
a library.

- `--restack` or `--restack=own` replaces stacks that this tool made and nobody changed since. The
  journals tell which ones these are, so keep them. A stack from a journal without the files of the
  stack counts as made by hand.
- `--restack=all` also replaces stacks that were made or changed by hand. Use it for a single album.

Restack one album in these steps:

1. Run `immich-stacker run --path-prefix "/mnt/photos/2021/Album/" --restack` without `--apply`. Use
   the same settings and the same database as always, because they decide what belongs together.
2. Read the lines with `[restack]`. They name each old stack, the new ones and the files left
   without one.
3. Run it again with `--apply`. `undo` with the journal of this run brings the old stacks back.

Some stacks stay as they are. A line with `[no restack]` says why:

- stacks with a file outside the scope of the run
- stacks with a file whose name does not tell which photo it belongs to
- stacks with a file whose tags or sidecar were not read, because the rules cannot judge it

A stack made by hand also stays if the rules make no stack from any of its files, because nothing
would take its place. There is no line for that.

A new stack keeps a cover that you chose in the old one, unless `--fix-covers` is given. This is not
so if stacks only become larger: then the rules choose the cover, so that a new export comes to the
top.

If a restack ends early, `undo` its journal before the next run. The next run would also stack the
files again, but without the covers that you chose.

Files in the trash of Immich are in no list, so a restack and its `undo` cannot put them back into a
stack. Empty the trash or restore them first.

## Known limits

- Without a database, splitting repeated brackets works for orders in which each frame widens the
  exposure range, such as 0 + - ++ -- or - 0 +. Other orders come out as smaller or merged stacks.
- Without a database, brackets with steps below half a stop can be merged with the next one.
- Without a database, single shots within `--gap` seconds of each other become one stack.
- A panorama is recognised only if `grouping.panoramas` or `grouping.find-panoramas` is on.
  Otherwise its frames are grouped only if they pass as a burst.
