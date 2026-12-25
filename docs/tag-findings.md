# What the tags of real photos say

Findings from surveys of one photo archive in December 2026. They are the evidence for the rules in
[grouping.md](grouping.md). Read this before adding a rule, a camera or a feature, so that nothing
has to be found out twice.

The archive has 124,931 files. The numbers come from 39,791 Panasonic RAW files, 39,223 XMP
sidecars, 14,891 files from the time of the Canon EOS 7D and 40D, 64 files of a Canon Rebel XT and a
40D, and about 45,000 DNG, JPEG, TIFF and JPEG XL files. Tags have the names of ExifTool 13.55, with
their numeric values. Statements without a number were seen in a few files only.

## In short

- No camera here writes an ID that ties the frames of a bracket together. Tag by tag, 32 real
  brackets had nothing in common that the frames next to them lacked. A series must be put together
  from positions, offsets, counters and times. Apple writes a `BurstUUID`, but only for bursts.
- RAW files, camera JPEGs and the DNG files of PureRAW have the bracket tags. TIFF and JPEG XL
  exports have lost them.
- Order of exposures differs between cameras and within one camera. Never rely on it.
- Capture times can be hours off in one of two neighbouring frames. Counters are more reliable.

## Photos that Immich has not read yet

From the source code of Immich 4.0.1, and requests to a server before and during a large import.
After an import, Immich needs hours to read the metadata of all photos.

- A photo from a library folder has no `exifInfo` until then. An uploaded one has the size of the
  file there, but no `dateTimeOriginal`. After the reading there always is one: Immich falls back to
  the date of the file.
- `POST /search/metadata` with `withExif` leaves out photos without any `exifInfo`. So a photo that
  was not read is missing in the list, and a bracket can seem to have two frames.
- The same request with a `filter`, new in Immich 4, does return them. With `make` equal to `null`,
  it answered in 0.15 seconds for 71,117 photos. 863 of them had no camera, and all had been read.
  During the import it took 16 seconds to return 95,510 photos that were not read. None of them had
  any `exifInfo`. In a sample of eight, the usual list had none.
- `updatedAt` changes when the metadata is read, when the thumbnail is made and when a stack is made
  or dissolved.

## Panasonic

DC-G9, DC-G9M2 and DC-FZ80.

| Tag                              | Meaning                                                                                  |
| -------------------------------- | ---------------------------------------------------------------------------------------- |
| `Panasonic:BurstMode`            | 0 single, 1 burst, 2 exposure bracket, 3 focus bracket, 18 aperture bracket              |
| `Panasonic:SequenceNumber`       | position in the series, from 1                                                           |
| `Panasonic:BracketSettings`      | 1 and 2: 3 frames, 3 and 4: 5 frames, 5 and 6: 7 frames; odd: 0/-/+, even: -/0/+; 0 none |
| `Panasonic:FocusBracket`         | steps from the first focus, negative is closer                                           |
| `Panasonic:InternalSerialNumber` | tells two cameras of one model apart                                                     |

Traps:

- 1,133 single shots of the DC-FZ80 have a position that counts on through the day. Ignore the
  position if `BurstMode` is 0.
- `BracketSettings` is 0 for focus and aperture brackets, so it cannot replace `BurstMode`.
- `TimeLapseShotNumber` is also set in ordinary brackets. It does not mark a time lapse.
- `HDR` and `MultiExposure` had one value per model in all files. They say nothing.
- Counters in file names jump from 1197343 to 1207344 when the camera starts a new folder.

Offsets of complete brackets, counted from the first frame:

| Camera  | Offsets               | Brackets |
| ------- | --------------------- | -------- |
| DC-G9   | 0 -1 +1 -2 +2         | 3,687    |
| DC-G9M2 | 0 -1 +1               | 1,643    |
| DC-G9M2 | 0 -⅓ +⅓               | 250      |
| DC-FZ80 | 0 -1 +1 -2 +2         | 80       |
| DC-FZ80 | rising, 5 or 7 frames | 16       |

With these tags, 5,679 of 5,680 complete brackets became one group each. Times and exposures alone
gave 3,775.

## Canon

| Tag                                               | EOS 7D, 40D                      | Rebel XT                       |
| ------------------------------------------------- | -------------------------------- | ------------------------------ |
| `Canon:BracketMode`                               | 1 on every frame of a bracket    | always 0                       |
| `Canon:AutoExposureBracketing`                    | always 0 on the 7D               | -1 on every frame of a bracket |
| `Canon:AEBBracketValue`                           | offset of the frame              | offset of the frame            |
| `Composite:FileNumber`                            | folder and file, such as 1000606 | missing in some files          |
| `ExifIFD:SubSecTimeOriginal`                      | present on the 7D                | never                          |
| `Canon:SequenceNumber`, `Canon:BracketShotNumber` | always 0                         | always 0                       |

There is no position and no number of frames. The frames of one bracket are the ones with
consecutive file numbers and different offsets, close in time. Canon bursts cannot be recognised as
such: `Canon:ContinuousDrive` only tells how the camera was set.

Order in the brackets of the 7D: -/0/+ in 198, 0/+/- in 23 and 0/-/+ in 16. The Rebel XT and 40D use
0/-/+. A frame with offset 0 never came after both others, so it can start a new bracket.

Of 732 bracket frames of the 7D, 730 are in a group: 240 groups of three and 5 pairs whose third
frame is gone.

## DxO PureRAW

- `IFD0:Software` has the version: `DxO PureRAW` is version 1, later ones are `DxO PureRAW 3`,
  `DxO PureRAW 5` and `DxO PureRAW 6`.
- The name of the file is no safe sign. 411 of about 3,450 files had no `DxO` in it.
- The DNG keeps the tags of the camera, with bracket mode, position and serial number. It can stand
  in for a deleted RAW file.
- `XMP-crs:RawFileName` names the file it was made from. In a few files it is the name before a
  later rename.

## Merged files from Lightroom

| Tag                            | Meaning                                          |
| ------------------------------ | ------------------------------------------------ |
| `XMP-aux:IsMergedHDR`          | merged from a bracket                            |
| `XMP-aux:IsMergedPanorama`     | merged from a panorama; an HDR panorama has both |
| `XMP-xmpMM:OriginalDocumentID` | document ID of the first frame                   |
| `XMP-xmpMM:PreservedFileName`  | file name of the first frame at that time        |

- Exports of a merged file can have these tags too.
- A merged panorama is named after one of its frames. Its capture time is that of the last frame,
  with one more digit in the fraction of the second.
- The document ID of a RAW file is in its sidecar, not in the RAW file. 54 of 75 panoramas led to a
  sidecar this way.
- The merged file lists no other frames. The rest must be found between the first and the last one.
- Pauses within a panorama reach 142 seconds. Some mix focal lengths or orientations.

## Panoramas that were never merged

- Tags do not show them. 4,233 series have equal exposure, focal length and orientation, and only 60
  belong to a known panorama. Portrait orientation does not help.
- The pictures do. Each frame shows the scene moved by a similar distance. The thumbnail of 160
  pixels inside the file is enough: it gave the same result as a preview of 320 pixels for 47 of 49
  series.
- `IFD1:ThumbnailOffset` and `IFD1:ThumbnailLength` name its place in all RAW files and camera
  JPEGs. Converted DNG files have only a preview, in `SubIFD1`, `IFD0` or `SubIFD`. Not one of about
  25,000 pictures was unreadable.
- HEIC photos of phones and most edited files name no thumbnail. The rule does not see them.
- Thumbnails of wide photos have black bars. Canon and Sony write 160 x 120 pixels for a photo of
  3:2.
- The camera moves by 10 to 50 % of the picture from one position to the next.
- Some panoramas are taken in bursts while the camera turns. Compare the last frame of one burst
  with the first of the next. In a bracket, compare the frames with the middle exposure.

The limits were set with six years. The rules then ran, unchanged, over 29,162 files from 2014
to 2017. A person looked at every result:

| Found | Panoramas | Doubtful | Wrong |
| ----- | --------- | -------- | ----- |
| 36    | 32        | 2        | 2     |

The wrong ones were a row of glasses and a swimmer. Other years had birds, air shows and a toy
filmed frame by frame. Of 5 panoramas with at least four frames that had been stacked by hand, 4
were found. In a library of five years, the rule found 52 panoramas among 12,000 stacks. 6 of them
were wrong: planes, a person on a board and people at a waterfall, all followed by the camera. Those
that are missed have fewer than four positions, move less than half a picture, or drift up or down.

## Exports and edited files

A sample of 12 DC-G9 and DC-G9M2 files of each format:

| Format  | Bracket tags                      | Serial number | Original document | Rating |
| ------- | --------------------------------- | ------------- | ----------------- | ------ |
| DNG     | 11                                | 12            | 12                | 0      |
| JPEG    | 5, those straight from the camera | 11            | 9                 | 10     |
| TIFF    | 0                                 | 12            | 12                | 2      |
| JPEG XL | 0                                 | 12            | 12                | 7      |

- `IFD0:Software` names the last program, such as Lightroom, Topaz Photo AI, Luminar or Pixelmator.
- Among all files of these cameras, 3 % of the DNG files, 18 % of the TIFF, 55 % of the JPEG and 61
  % of the JPEG XL files have a rating.

## Ratings, flags and sidecars

- `XMP-xmp:Rating` goes from 0 to 5, and -1 means rejected. Only 1 % of the sidecars have one, so
  ratings must also be read from DNG files and exports.
- `XMP-xmpDM:Pick` is the flag of Lightroom: 0 none, -1 rejected. A picked photo should have 1, but
  no sidecar here had it.
- `XMP-xmp:Label` was in 40 sidecars.
- A sidecar has several possible names. Lightroom writes `A.xmp` for `A.rw2`, other programs write
  `A.rw2.xmp`.
- Lightroom writes edits, ratings and flags to sidecars only if it is told to, so its catalog knows
  more. The catalog is an SQLite file with stacks made by hand and ratings of all formats. Its
  format is not documented and changes between versions.

## File names

- About 21,800 files from phones and other programs repeat the date after the time, as in
  `20210704-132630-20210704_132630_07.jpg`. The first number there is no counter.
- Phones tell pictures of one second apart by the end of the name: `_07` in a burst, `(0)` for the
  next picture. Taken as versions, they gave 298 wrong stacks.

## Camera JPEG or export

A sample of 200 JPEG files with plain names, each beside a RAW file or a DNG with the same name, had
195 from cameras and phones. `IFD0:Software` holds the firmware of those, such as `Ver.1.5`, or is
absent. The other five name an editing program there, such as `Bibble` or `Aperture`.

## Times

- In 133 of 21,448 pairs of neighbouring bracket frames, one time is seven or eight hours off,
  because a program has corrected the time zone of one of them. The time in the file name was right.
- The pause after a long exposure can be 2.3 times as long as the exposure, for the dark frame that
  the camera takes. A full buffer delayed one frame by 13 seconds.
- Between single shots, 170 pauses were up to 500 ms long, and 599 were 500 ms to one second.
  Pressing the button again by hand starts at about 500 ms.
- The time is the start of an exposure. In 1 of 291 pairs with a long exposure the next photo starts
  seconds before the exposure ends, so a time can be wrong.
- The high resolution mode of the G9 and G9M2 writes two files, 10368 x 7776 and 5184 x 3888 on the
  G9, with the same time down to the millisecond. There were 59 pairs. The G9 sets `IFD0:Multishot`
  to 65536, the G9M2 has no such tag.
- A clock that was never set gives every file the same time with `000` as fraction.
  `Panasonic:TimeSincePowerOn` still tells how far such photos are apart.

## Immich

- The checksum of a file in an external library is a hash of its path. It does not show changes.
- Adding a tag to a photo makes Immich write a sidecar next to it, or change the one from Lightroom,
  unless its photo folder is read-only.
- Immich can import the names of faces from XMP by itself.

## Size

A RAW file has about 290 tags. They take 11 KB as JSON and 3.5 KB compressed. Lightroom sidecars
with generative edits can have many megabytes.

## Look at tags yourself

```sh
exiftool -G1 -s -n -a photo.rw2
```

After a scan, the database can count them. This lists the bracket settings of each camera:

```sql
SELECT tags->>'IFD0:Model' AS model, tags->>'Panasonic:BurstMode' AS mode,
       tags->>'Panasonic:BracketSettings' AS settings, count(*)
FROM file JOIN file_tags ON file_id = id AND file_tags.sha256 = file.sha256
WHERE missing_since IS NULL AND tags ? 'Panasonic:BurstMode'
GROUP BY 1, 2, 3 ORDER BY 4 DESC;
```

Not looked at: ISO and white balance brackets, Sony cameras, and what phones write.
