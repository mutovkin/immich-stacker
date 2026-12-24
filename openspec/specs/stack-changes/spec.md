# stack-changes Specification

## Purpose

Carries out a plan in Immich, records every change in a journal, and reverses a recorded run, so
that no change to the library is a one-way step.

## Requirements

### Requirement: Runs are dry by default

The system SHALL change nothing in Immich and write no journal unless `--apply` or `--undo` is
given.

#### Scenario: Dry run

- **WHEN** the command runs without `--apply` and the plan holds stacks to create
- **THEN** it prints the plan, sends only read requests and exits with code 0

### Requirement: Only stacks are changed

The system SHALL create, update and delete stacks, and create, fill and clear the albums named in
the settings. It SHALL change nothing else. It SHALL NOT delete, move or edit an asset.

#### Scenario: Requests of an apply run

- **WHEN** a run with `--apply` creates, re-covers and regroups stacks, and no album is set
- **THEN** every request that changes data is for a `/api/stacks` address

### Requirement: Apply carries out the plan

With `--apply`, the system SHALL carry out `create`, `recover` and `regroup` actions. It SHALL name
the cover first when it creates a stack. A `regroup` SHALL delete the smaller stacks before it
creates the new one.

#### Scenario: Create

- **WHEN** a `create` action is applied
- **THEN** one stack is created with the cover first and the other files in name order

#### Scenario: Nothing to do

- **WHEN** every planned action is `ok`, `cover-differs` or `conflict`
- **THEN** no journal is written and the command reports that there was nothing to do

### Requirement: A failed action does not stop the run

The system SHALL report a failed action, continue with the next one, and exit with code 1 when the
run ends.

#### Scenario: Server rejects one change

- **WHEN** the second of three actions fails
- **THEN** the first and third are carried out, the failure is reported and the exit code is 1

### Requirement: Every apply run is journalled

The system SHALL write one JSON line per attempted action to a new file in the journal directory, as
soon as the action ends. The line SHALL hold what an undo needs: the stack created, the stacks
removed with their covers and files, or the previous cover. A failed action SHALL also hold its
error.

#### Scenario: Regroup fails halfway

- **WHEN** a `regroup` deletes the old stack and then fails to create the new one
- **THEN** its journal line holds the removed stack, its cover and files, and the error

#### Scenario: Journal file already exists

- **WHEN** a journal with the same name exists
- **THEN** the command stops before it changes anything and does not overwrite the file

### Requirement: Undo reverses a journalled run

With `--undo`, the system SHALL go through the journal from last line to first, delete the stacks
the run created if they still exist, create the stacks it removed with their old covers, and restore
replaced covers. It SHALL exit with code 1 if a step failed.

#### Scenario: Undo of a create and a half-done regroup

- **WHEN** the journal holds one created stack and one regroup that failed after the delete
- **THEN** the created stack is deleted and the removed stack is created again, cover first

#### Scenario: Created stack is already gone

- **WHEN** a stack created by the run no longer exists
- **THEN** the undo skips it without an error

### Requirement: Older journals can be undone

The system SHALL undo any journal with one JSON object per line that uses the fields `action`,
`cover`, `created`, `removed`, `stack`, `old_primary` and `error`. This covers journals written
before version 1.0.

#### Scenario: Undo an older journal

- **WHEN** `--undo` is given a journal from an earlier release
- **THEN** the changes recorded in it are reversed

### Requirement: A dissolved panorama is not made again

If a panorama was found by its pictures and its stack is gone, no run SHALL make it again. Its
brackets and bursts SHALL be groups of their own. The journal SHALL say which stacks were made this
way.

#### Scenario: Dissolved in Immich

- **WHEN** the owner dissolves a panorama of four brackets and `run --apply` follows
- **THEN** the four brackets become four stacks, and the panorama is not made

#### Scenario: Undone

- **WHEN** `undo` has reversed the run that made a panorama
- **THEN** the next run does not make it again
