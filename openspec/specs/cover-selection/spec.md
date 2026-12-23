# cover-selection Specification

## Purpose

Chooses which file of a group is shown as the cover of its stack, so that the timeline
shows the most finished picture of a shot.

## Requirements

### Requirement: Covers follow a fixed order of file kinds
The system SHALL choose the cover from the best kind present, in this order: export marked
`final`, other export (JXL, JPEG, HEIC, TIFF, PNG), merged DNG (HDR or panorama), DxO DNG,
camera DNG, in-camera JPEG, camera RAW, anything else.

#### Scenario: Export marked final
- **WHEN** a group holds a RAW file, a DxO DNG, a newer JPEG export and a JXL export ending in `_final`
- **THEN** the `_final` JXL is the cover

#### Scenario: Merged DNG
- **WHEN** a group holds a RAW file, a DxO DNG and a DNG ending in `-HDR`
- **THEN** the HDR DNG is the cover

### Requirement: An in-camera JPEG is not an export
The system SHALL treat an export-type file as an in-camera JPEG when its name is only the
shot name and the shot also has a camera RAW or camera DNG file.

#### Scenario: In-camera JPEG beside a processed DNG
- **WHEN** a shot has `P1000001.rw2`, `P1000001.jpg` and `P1000001-DxO_DeepPRIME.dng`
- **THEN** the DxO DNG is the cover

### Requirement: A sequence cover is the middle exposure
When the best kind is present for several shots of a group, the system SHALL choose the
shot whose exposure is nearest the median exposure of all shots in the group. The earliest
capture time, then the name, SHALL decide between equally near shots.

#### Scenario: Symmetric bracket
- **WHEN** five RAW frames are exposed 0, +1, -1, +2, -2
- **THEN** the 0 frame is the cover

#### Scenario: Only some frames were processed
- **WHEN** only the 0, +1 and +2 frames of that bracket have a DxO DNG
- **THEN** the DxO DNG of the 0 frame is the cover

#### Scenario: RAW and JPEG pairs
- **WHEN** a three-frame bracket has a JPEG beside every RAW file and the -1 JPEG is the newest
- **THEN** the JPEG of the 0 frame is the cover

### Requirement: The newest file wins within one shot
When several files of the best kind belong to the chosen shot, the system SHALL choose the
most recently modified one. Equal dates SHALL be decided by format (JXL, JPEG, HEIC, TIFF,
PNG), then by the name that sorts last.

#### Scenario: Two exports without a final
- **WHEN** a shot has a JXL modified in January 2025 and a TIFF modified in January 2026
- **THEN** the TIFF is the cover
