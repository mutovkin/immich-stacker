# Grouping rules

How `immich-stacker` decides which files form a stack and which file is the cover.

## File names

Two forms of names are recognised. Anything may follow them. Files with other names are counted
as unmatched and left alone.

- `YYYYMMDD-HHMMSS-<prefix><counter>`. The prefix is optional and holds letters or underscores,
  such as `P` or `IMG_`. The counter has at least three digits.
- `YYYYMMDD-HHMMSS`, with up to nine more digits for the fraction of the second. A short number
  after it, as in `20100123-153505_2.CR2`, belongs to the shot, because programs add it to
  pictures of the same second. Two RAW files with the same name in this form are different
  pictures, so the files of that name are left alone. These shots never join a sequence.

`grouping.name-patterns` replaces these forms with your own.

An album is the first two folders below the library root: `<year>/<album>`.

## Versions

Files of one album whose names share date, time, prefix and counter are versions of one shot,
whatever subfolder they are in. A shot found in several albums is reported, not merged.

## Sequences

Brackets and bursts are shots from one camera with consecutive counters. The capture times and
the times in the file names must both be within `--gap` seconds, plus the exposure time of the
previous shot. File names hold whole seconds, so they get one extra second.

Shots without an EXIF capture date never join a sequence. Immich uses the file date for them,
and files written in one batch are seconds apart whatever day they were taken.

A bracket repeated back to back becomes one stack per bracket. A new stack starts when a
frame's exposure falls back inside the range that the sequence already covers.

## Cover

The best kind of file wins, in this order:

1. export marked `final`
2. other export (JPEG XL, JPEG, HEIC, TIFF, PNG)
3. merged DNG (HDR or panorama)
4. DxO DNG
5. camera DNG
6. in-camera JPEG beside its RAW file
7. camera RAW

In a sequence, the shot nearest the median exposure wins. That is the 0 EV frame of a
symmetric bracket. Among several files of that shot, the most recently modified one wins.

## Existing stacks

- A stack that lies wholly inside an intended group is replaced by the larger one.
- A stack that also holds other files is reported and left alone.
- A stack with the right files but another cover is left alone, because that may be your own
  choice. `--fix-covers` changes it.

## Known limits

- Splitting repeated brackets works for orders in which each frame widens the exposure range,
  such as 0 + - ++ -- or - 0 +. Other orders come out as smaller or merged stacks.
- Brackets with steps below half a stop can be merged with the next one.
- A panorama is not recognised as one. Its frames are grouped only if they pass as a burst.
