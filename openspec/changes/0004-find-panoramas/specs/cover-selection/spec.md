# Spec Delta

## ADDED Requirements

### Requirement: The middle of a panorama is its cover

For a panorama found by its pictures, the system SHALL choose the middle position when the best kind
of file is present for several of them. Between two middle positions it SHALL choose the earlier
one. Within a position, the rules for sequences apply. A merged file, an export and a higher rating
SHALL still win.

#### Scenario: Single frames

- **WHEN** a panorama has seven RAW files without ratings
- **THEN** the fourth one is the cover

#### Scenario: Brackets

- **WHEN** a panorama has five positions of five bracketed frames
- **THEN** the frame with the middle exposure of the third position is the cover

#### Scenario: Merged later

- **WHEN** a merged panorama joins the group
- **THEN** the merged file is the cover

#### Scenario: Only some frames are processed

- **WHEN** only the first two of seven frames have a DxO DNG
- **THEN** the DNG of the second one is the cover, because it is nearest to the middle
