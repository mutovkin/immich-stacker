# Spec Delta

## ADDED Requirements

### Requirement: Own stacks are recognised
The system SHALL treat a stack as its own when a journal records its creation and the stack still
holds exactly the recorded files. It SHALL treat every other stack as made by hand.

#### Scenario: Unchanged stack
- **WHEN** a journal records a stack with three files and Immich shows the same three files
- **THEN** the stack is the tool's own

#### Scenario: Stack changed by the owner
- **WHEN** the owner removed one of the three files from the stack
- **THEN** the stack counts as made by hand

#### Scenario: Stack from an older journal
- **WHEN** the journal has the ID of the stack but not its files
- **THEN** the stack counts as made by hand

### Requirement: Stacks that no longer match can be replaced
With `--restack`, the system SHALL plan `restack` for stacks and groups that are connected
through shared files and do not match. This SHALL apply only if every stack among them may be
replaced and all their files are in scope. With `own` only the tool's own stacks may be replaced,
with `all` every stack.

#### Scenario: Split
- **WHEN** an own stack holds two shots that the rules now keep apart, each with a RAW file and a DNG
- **THEN** the plan replaces it with two stacks

#### Scenario: File without a group
- **WHEN** an own stack holds three files and the rules group only two of them
- **THEN** the plan replaces it with a stack of two and leaves the third file without a stack

#### Scenario: No group at all
- **WHEN** the rules group none of the files of an own stack
- **THEN** the plan removes the stack and leaves its files without one

#### Scenario: Stack made by hand from other files
- **WHEN** the rules group none of the files of a stack made by hand, and `--restack=all` is given
- **THEN** the stack stays as it is

#### Scenario: File that was not read
- **WHEN** the rules need the tags of the files, and those of a file in the stack were not read
- **THEN** the plan is `conflict`

#### Scenario: Sidecar that was not read
- **WHEN** the rules need the tags of the files, and the sidecar of a photo in the stack was not read
- **THEN** the plan is `conflict`

#### Scenario: File name without a shot
- **WHEN** the name of a file in an own stack does not tell which photo it belongs to
- **THEN** the plan leaves the stack as it is and says why

#### Scenario: Stack made by hand
- **WHEN** one of the connected stacks was made by hand and `--restack=own` is given
- **THEN** the plan is `conflict` for all groups connected to it

#### Scenario: File outside the scope
- **WHEN** a stack holds a file outside `--path-prefix` and `--restack=all` is given
- **THEN** the plan is `conflict`

## MODIFIED Requirements

### Requirement: Foreign stacks are left alone
The system SHALL plan `conflict` and change nothing when a stack that holds a file of the
group also holds a file outside it, or is missing from the stack list. The only exception is a
stack that may be replaced because of `--restack`.

#### Scenario: Manual stack with another file
- **WHEN** a stack holds one file of the group and one unrelated file, and `--restack` is not given
- **THEN** the plan is `conflict` and the stack is reported

#### Scenario: Stack not listed
- **WHEN** a file names a stack that the stack list does not contain
- **THEN** the plan is `conflict`
