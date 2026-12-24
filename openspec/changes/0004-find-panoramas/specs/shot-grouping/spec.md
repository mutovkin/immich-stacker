# Spec Delta

## ADDED Requirements

### Requirement: Panoramas are found by their pictures

If `grouping.find-panoramas` is on, the system SHALL join consecutive positions whose pictures show
the same scene moved sideways, step by step in one direction. A position is a single shot, a bracket
or a burst. The limits for positions, movement, drift, steps and pauses SHALL be settings. The
setting is off by default and needs a database.

#### Scenario: Panorama held upright

- **WHEN** seven frames taken with an upright camera each show the scene moved by a quarter to the
  left
- **THEN** they form one group

#### Scenario: Panorama of brackets

- **WHEN** four positions with five bracketed frames each move the scene by similar steps to the
  right
- **THEN** the twenty frames and their versions form one group

#### Scenario: Changed framing

- **WHEN** three frames move a little to one side
- **THEN** they are not joined

#### Scenario: Movement up

- **WHEN** four frames each show the scene moved down
- **THEN** they are not joined

#### Scenario: Change of direction

- **WHEN** four frames move to the right and the next four to the left
- **THEN** they form two groups, and the frame at the turn belongs to the first one

#### Scenario: Nothing in common

- **WHEN** neighbouring frames show different scenes
- **THEN** they are not joined

### Requirement: Pictures that cannot be compared join nothing

A photo without a readable small picture SHALL NOT be joined by its picture, and SHALL NOT make the
run fail. The report SHALL give the number of such photos.

#### Scenario: Damaged thumbnail

- **WHEN** the thumbnail of the third of six frames is damaged
- **THEN** no panorama spans that frame, and the report counts it

### Requirement: Comparisons are kept

The system SHALL store the result of each comparison and SHALL compare two photos again only if the
content of one of them or the method has changed.

#### Scenario: Second run

- **WHEN** a run follows another one without new photos
- **THEN** it reads no pictures and gives the same groups
