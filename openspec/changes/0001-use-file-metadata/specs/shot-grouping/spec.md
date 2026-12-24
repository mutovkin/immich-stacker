# Spec Delta

## ADDED Requirements

### Requirement: Camera tags decide sequences
When the stored tags say that a frame belongs to a bracket or burst, the system SHALL build the
sequence from these tags, in any exposure order. It SHALL use exposures and times only for
frames without such tags.

#### Scenario: Any exposure order
- **WHEN** five consecutive frames have positions 1 to 5 of one bracket and exposures of -2, +1, 0, -1 and +2
- **THEN** they form one group

#### Scenario: Two brackets in a row
- **WHEN** ten consecutive frames have the positions 1 to 5 twice
- **THEN** they form two groups of five

#### Scenario: Canon bracket
- **WHEN** three frames of one automatic bracket have the offsets -2, 0 and +2 and are taken within the gap
- **THEN** they form one group, and a repeated offset starts the next one

#### Scenario: Canon bracket without any number
- **WHEN** neither the names nor the tags of three bracketed Canon frames hold a number, and their offsets differ
- **THEN** they form one group if the pauses are within the limit

#### Scenario: Clock of one frame is wrong
- **WHEN** the capture time of one frame is hours off, but its position and the time in its name fit
- **THEN** it stays in the group of its bracket

#### Scenario: Missing frame
- **WHEN** the second of five bracketed frames was deleted and the others were taken within the gap
- **THEN** the four frames form one group

#### Scenario: New folder on the memory card
- **WHEN** the counters of a bracket go from 1197343 to 1207344 because the camera started a new folder
- **THEN** the frames form one group

#### Scenario: File name without a counter
- **WHEN** the names of a Canon bracket hold only the time, and the files hold the file number of the camera
- **THEN** the frames form one group

#### Scenario: Tags that were not read
- **WHEN** no file of a shot is in the database, or its RAW file is missing there and the tags of the others say nothing about a sequence
- **THEN** the shot does not join a sequence, and the report counts its files

### Requirement: Single shots are joined only within milliseconds
The system SHALL join consecutive frames that the camera marked as single shots only when the
pause from the end of one exposure to the start of the next is at most
`grouping.quick-shot-pause`, 500 milliseconds by default. With 0 it SHALL never join them. The same
SHALL apply to frames with the same exposure of which the tags say nothing about the sequence. If
their time has no fraction, they SHALL be joined only within the same second.

#### Scenario: Milliseconds apart
- **WHEN** the pause between two single shots is 200 milliseconds
- **THEN** they form one group

#### Scenario: Seconds apart
- **WHEN** the pause between two single shots is one second
- **THEN** they are not joined

#### Scenario: Drone panorama
- **WHEN** a drone takes frames with the same exposure two seconds apart and writes nothing about the sequence
- **THEN** they are not joined

#### Scenario: Drone bracket
- **WHEN** a drone takes five frames with different exposures within the gap and writes nothing about the sequence
- **THEN** they form one group

#### Scenario: Rule turned off
- **WHEN** `grouping.quick-shot-pause` is 0 and the pause is 200 milliseconds
- **THEN** they are not joined

### Requirement: Times that cannot be right prove nothing
The system SHALL NOT join single shots if the second one starts before the end of the first exposure
by more than `grouping.quick-shot-pause`. Two files with the same time SHALL count as one moment only
if the time has a fraction of a second that is not zero.

#### Scenario: Times that contradict each other
- **WHEN** a single shot of 20 seconds is followed by another one that starts 17 seconds after it
- **THEN** they are not joined

#### Scenario: High resolution mode
- **WHEN** a camera writes two files with an exposure of one second and the same time, down to the millisecond
- **THEN** they form one group

#### Scenario: Clock that stands still
- **WHEN** the clock of a camera was never set, so that single shots all have the same full second
- **THEN** they are not joined

### Requirement: A merged panorama is one stack
If `grouping.panoramas` is on, the system SHALL group a file marked as a merged panorama with its
source frames and all their versions, also when every position is a bracket. The setting is off by
default. The source frames are all frames of the camera between the frame that the panorama is named
after, the frame with its capture time and the frame with its document identifier or source name.

#### Scenario: Panorama of brackets
- **WHEN** a merged panorama has the name, the time and the document of frames in a run of three positions with five bracketed frames each
- **THEN** the fifteen frames, their versions and the panorama form one group

#### Scenario: Frame of the panorama is known only from a sidecar
- **WHEN** the document identifier of a RAW file is in its XMP sidecar
- **THEN** the RAW file is found as a source of the panorama

#### Scenario: Pause that is too long
- **WHEN** two frames between the ends of a panorama are further apart than `grouping.panorama-gap`
- **THEN** the panorama forms a group only with the versions of the frame it is named after

#### Scenario: Panorama without a merged file
- **WHEN** a run of frames was taken for a panorama and no merged file exists
- **THEN** the frames are not grouped as a panorama

#### Scenario: Switched off
- **WHEN** `grouping.panoramas` is off
- **THEN** a panorama forms a group only with the versions of the frame it is named after

## MODIFIED Requirements

### Requirement: Shot names are recognised
The system SHALL recognise a file as part of a shot when its name matches one of the configured
patterns. The built-in patterns accept `YYYYMMDD-HHMMSS-`, optional letters or underscores and a
counter of at least three digits, and `YYYYMMDD-HHMMSS` with up to nine more digits and no
counter. It SHALL leave every other file out of all groups and count it as unmatched.

#### Scenario: Name with a suffix
- **WHEN** a file is named `20210906-120000-P1000001-DxO_DeepPRIME.dng`
- **THEN** it belongs to shot `20210906-120000-P1000001`

#### Scenario: Name without a counter
- **WHEN** the files are named `20100123-153505000.CR2` and `20100123-153505000-CR2_DxO_DeepPRIME.dng`
- **THEN** both belong to one shot

#### Scenario: Two pictures of the same second
- **WHEN** the files are named `20100123-153505.CR2`, `20100123-153505_2.CR2` and `20100123-153505_2-CR2_DxO_DeepPRIME.dng`
- **THEN** the last two form one group, and the first stays single

#### Scenario: Several RAW files with one name
- **WHEN** a name with only a time or only a counter has two RAW files, or two DNG files from the camera
- **THEN** its files are counted as unmatched and appear in no group

#### Scenario: Another number after the time
- **WHEN** the files `20210906-120000_IMG_1234.cr2`, `20210906-120000_IMG_1234-DxO.dng` and `20210906-120000_IMG_1235.cr2` are matched with the built-in patterns
- **THEN** the first two are versions of one shot, and the third is another shot

#### Scenario: Date instead of a counter
- **WHEN** a phone burst has the files `20210704-132630-20210704_132630_07.jpg` and `20210704-132630-20210704_132630_08.jpg`
- **THEN** they are two shots

#### Scenario: Counter after a word for a version
- **WHEN** the files `20210906-120000_HDR_0012.jpg` and `20210906-120000_HDR_0013.jpg` are matched with the built-in patterns
- **THEN** they are two shots, because the number of a version does not begin with a zero

#### Scenario: Configured pattern
- **WHEN** `grouping.name-patterns` holds only `(?P<prefix>DSCF)(?P<counter>\d{4})`
- **THEN** `DSCF1799.raf` and `DSCF1799-Edit.jpg` form one group, and the built-in patterns do not apply

#### Scenario: Invalid pattern
- **WHEN** a pattern marks neither a time nor a counter
- **THEN** the command names the pattern and exits with code 2

#### Scenario: Other naming schemes
- **WHEN** a file is named `DSCF1799.jpg`
- **THEN** it is counted as unmatched and appears in no group
