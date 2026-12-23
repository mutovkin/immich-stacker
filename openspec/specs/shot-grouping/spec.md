# shot-grouping Specification

## Purpose

Decides which files belong to the same photo shot or shooting sequence, so that each
group can become one Immich stack. When in doubt it groups too little.

## Requirements

### Requirement: Shot names are recognised
The system SHALL recognise a file as part of a shot when its name starts with
`YYYYMMDD-HHMMSS-`, optional letters or underscores, and a counter of at least three
digits. It SHALL leave every other file out of all groups and count it as unmatched.

#### Scenario: Name with a suffix
- **WHEN** a file is named `20210906-120000-P1000001-DxO_DeepPRIME.dng`
- **THEN** it belongs to shot `20210906-120000-P1000001`

#### Scenario: Other naming schemes
- **WHEN** the files are named `19991011-122330.jpg` and `DSCF1799.jpg`
- **THEN** both are counted as unmatched and appear in no group

### Requirement: Versions of a shot are grouped within an album
The system SHALL group files that share a shot and an album, whatever subfolder they are
in. An album is the first two directories below the library root.

#### Scenario: Versions in a subfolder
- **WHEN** `2021/Album` holds a RAW file and `2021/Album/DxO` holds a DNG and a JXL of the same shot
- **THEN** the three files form one group

#### Scenario: Single file
- **WHEN** a shot has one file and is not part of a sequence
- **THEN** no group is created for it

#### Scenario: Root is a directory, not a text prefix
- **WHEN** the root is `/mnt/photos` and a file is `/mnt/photos2/2021/X/f.jpg`
- **THEN** its album is `mnt/photos2`

### Requirement: A shot found in several albums is reported
The system SHALL report a shot that is present in more than one album and SHALL NOT
group its files across albums.

#### Scenario: Same shot in two albums
- **WHEN** albums `2021/A` and `2021/B` each hold one file of the same shot
- **THEN** no group is created and the shot is reported with both albums

### Requirement: Consecutive frames form a sequence
The system SHALL join two shots of one album, camera make and model, and counter prefix
when their counters are consecutive and the second follows the first within the allowed
gap by EXIF capture time and by file-name time. The allowed gap is `--gap` seconds plus
the first frame's exposure time. File-name times get one extra second.

#### Scenario: Burst
- **WHEN** four frames with consecutive counters are taken 0.1 seconds apart
- **THEN** they form one group

#### Scenario: Pause or missing counter
- **WHEN** the next frame comes 9.7 seconds later, or skips a counter
- **THEN** it does not join the sequence

#### Scenario: Long exposure
- **WHEN** two 8-second exposures start 9 seconds apart and the gap is 2 seconds
- **THEN** they form one group

#### Scenario: Clocks disagree
- **WHEN** EXIF times are 0.2 seconds apart and file-name times are an hour apart
- **THEN** the frames are not joined

#### Scenario: Different cameras or prefixes
- **WHEN** consecutive counters come from two camera models or two counter prefixes
- **THEN** the frames are not joined

### Requirement: Frames without a capture date are never chained
The system SHALL NOT join a shot to a sequence when its representative file has no EXIF
capture date, even if other dates known for the file are close together.

#### Scenario: Scans written to disk together
- **WHEN** five scans without EXIF dates have file dates one second apart
- **THEN** no sequence is formed

### Requirement: One file represents a shot in sequence detection
The system SHALL take a shot's camera, capture time and exposure time from one file. It
prefers a known file type, then a file with a capture date, then the type closest to the
camera original. If that file has no exposure value, the first one known for the shot is used.

#### Scenario: Unknown file type beside a RAW file
- **WHEN** a shot in a sequence also has a `.webp` file without a camera model
- **THEN** the RAW file represents the shot and the sequence stays whole

### Requirement: Repeated brackets are split
The system SHALL start a new group when a frame's exposure value lies within the range the
sequence already covers, widened by 0.15 EV on both sides. This SHALL apply only when at
least two exposures are known and the range is wider than 0.45 EV.

#### Scenario: Bracket repeated back to back
- **WHEN** six consecutive frames are exposed 0, +1, -1, 0, +1, -1
- **THEN** they form two groups of three

#### Scenario: Base exposure drifts between brackets
- **WHEN** two five-frame brackets follow each other and the second is a third of a stop brighter
- **THEN** they form two groups of five

#### Scenario: Burst with small exposure changes
- **WHEN** the exposures of a six-frame burst vary by a third of a stop
- **THEN** the burst stays one group
