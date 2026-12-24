# stack-planning Specification

## Purpose

Compares the intended groups with the stacks Immich already has and decides one action per group, so
that stacks made by the owner are never broken up.

## Requirements

### Requirement: Membership comes from the stack list

The system SHALL take the current stack of each file from the Immich stack list, because asset
search does not report it.

#### Scenario: Second run

- **WHEN** a run is repeated after a successful `--apply` and nothing else has changed
- **THEN** every group is planned as `ok`

### Requirement: Groups without a stack are created

The system SHALL plan `create` for a group when none of its files is in a stack.

#### Scenario: New shot

- **WHEN** a RAW file and its export are in no stack
- **THEN** the plan for the group is `create`

### Requirement: Matching stacks are kept

The system SHALL plan `ok` when one existing stack holds exactly the files of the group and has the
chosen cover.

#### Scenario: Same files and cover

- **WHEN** a stack holds exactly the group's files with the chosen cover
- **THEN** the plan is `ok` and the stack is not touched

### Requirement: A different cover is respected by default

When a stack holds exactly the group's files but has another cover, the system SHALL plan
`cover-differs` and leave it alone. With `--fix-covers` it SHALL plan `recover`, which sets the
chosen cover.

#### Scenario: Cover chosen by the owner

- **WHEN** the files match, the cover differs and `--fix-covers` is not given
- **THEN** the plan is `cover-differs` and the difference is reported

#### Scenario: Covers are to be fixed

- **WHEN** the files match, the cover differs and `--fix-covers` is given
- **THEN** the plan is `recover`

### Requirement: Smaller stacks are regrouped

The system SHALL plan `regroup` when the group's files are in one or more existing stacks and every
one of those stacks lies wholly inside the group.

#### Scenario: A file was added to a shot

- **WHEN** a stack holds a RAW file and an export, and the shot now also has a DxO DNG
- **THEN** the plan is `regroup`

### Requirement: Foreign stacks are left alone

The system SHALL plan `conflict` and change nothing when a stack that holds a file of the group also
holds a file outside it, or is missing from the stack list.

#### Scenario: Manual stack with another file

- **WHEN** a stack holds one file of the group and one unrelated file
- **THEN** the plan is `conflict` and the stack is reported

#### Scenario: Stack not listed

- **WHEN** a file names a stack that the stack list does not contain
- **THEN** the plan is `conflict`
