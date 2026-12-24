# Spec Delta

## ADDED Requirements

### Requirement: Tags identify the kind of a file
When tags are stored, the system SHALL recognise DxO files by their software tag and merged files
by their merge tag, and use the file name only without such tags. Among
PureRAW files of one shot, the newer version SHALL beat the newer date. A PureRAW file SHALL beat one
of another DxO program.

#### Scenario: PureRAW file without DxO in its name
- **WHEN** a DNG named `20250406-141528-P1055793-rw2_DeepPRIME_XD_3.dng` has the software tag `DxO PureRAW 5`
- **THEN** it ranks as a DxO DNG

#### Scenario: Two PureRAW versions of a frame
- **WHEN** a frame has DNG files from PureRAW 3 and 6 and no export
- **THEN** the one from version 6 is the cover

### Requirement: Rejected files are not covers
The system SHALL NOT choose a file marked as rejected while the group has another file. Setting
`cover.skip-rejected` to `false` turns this off.

#### Scenario: Rejected export
- **WHEN** a group has a rejected JPEG export and a DxO DNG
- **THEN** the DNG is the cover

## MODIFIED Requirements

### Requirement: An in-camera JPEG is not an export
The system SHALL treat a JPEG or HEIC file as an in-camera JPEG when its name is only the shot name and
the shot also has a camera RAW or any DNG file. When tags are stored, a file whose software tag names an
editing program SHALL count as an export. Files of other export formats SHALL always count as exports.

#### Scenario: In-camera JPEG beside a processed DNG
- **WHEN** a shot has `P1000001.rw2`, `P1000001.jpg` and `P1000001-DxO_DeepPRIME.dng`
- **THEN** the DxO DNG is the cover

#### Scenario: Export with a plain name
- **WHEN** a shot has `P1000001.rw2`, `P1000001-DxO_DeepPRIME.dng` and either `P1000001.jxl` or a `P1000001.jpg` that Lightroom wrote
- **THEN** this export is the cover

### Requirement: A sequence cover is the middle exposure
When the best kind is present for several shots of a group, the system SHALL choose the shot with
the highest rating. The rating of a shot is the highest one of its files and sidecars. Without
ratings, between equal ratings, or with `cover.rating` set to `false`, it SHALL choose the
shot whose exposure is nearest the median exposure of all shots in the group. The earliest
capture time, then the name, SHALL decide between equally near shots.

#### Scenario: Rated frame
- **WHEN** a five-frame bracket has only RAW files and the +1 frame is rated 4
- **THEN** the +1 frame is the cover

#### Scenario: Sidecar of the RAW file
- **WHEN** `A.xmp` beside `A.rw2` rejects the photo, and `A.dng` is rated 5
- **THEN** the sidecar counts for the RAW file only, and the DNG is not rejected

#### Scenario: Final export and a rated frame
- **WHEN** the 0 frame has a final export and the +1 RAW file is rated 5
- **THEN** the final export is the cover

#### Scenario: Symmetric bracket
- **WHEN** five RAW frames are exposed 0, +1, -1, +2, -2 and none is rated
- **THEN** the 0 frame is the cover

#### Scenario: Only some frames were processed
- **WHEN** only the 0, +1 and +2 frames of that bracket have a DxO DNG
- **THEN** the DxO DNG of the 0 frame is the cover

#### Scenario: RAW and JPEG pairs
- **WHEN** a three-frame bracket has a JPEG beside every RAW file and the -1 JPEG is the newest
- **THEN** the JPEG of the 0 frame is the cover

### Requirement: The newest file wins within one shot
When several files of the best kind belong to the chosen shot, the system SHALL choose the
most recently modified one. Equal dates SHALL be decided by the order in `cover.formats`, then by
the name that sorts last. With `cover.prefer` set to `format`, the format SHALL decide before
the date.

#### Scenario: Two exports without a final
- **WHEN** a shot has a JXL modified in January 2025 and a TIFF modified in January 2026
- **THEN** the TIFF is the cover

#### Scenario: Format first
- **WHEN** the same shot is planned with `cover.prefer` set to `format`
- **THEN** the JXL is the cover
