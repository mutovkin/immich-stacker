# Spec Delta

## MODIFIED Requirements

### Requirement: Runs are dry by default
The system SHALL change nothing in Immich and write no journal unless `run --apply` or `undo` is
called.

#### Scenario: Dry run
- **WHEN** `run` is called without `--apply` and the plan holds stacks to create
- **THEN** it prints the plan, sends only read requests and exits with code 0

### Requirement: Every apply run is journalled
The system SHALL write one JSON line per attempted action to a new file in the journal
directory, as soon as the action ends. The line SHALL hold what an undo needs: the stack
created, the stacks removed with their covers and files, or the previous cover. A failed
action SHALL also hold its error. Before an action removes stacks, the system SHALL write an
additional line with them that is marked as begun.

#### Scenario: Regroup fails halfway
- **WHEN** a `regroup` deletes the old stack and then fails to create the new one
- **THEN** its journal line holds the removed stack, its cover and files, and the error

#### Scenario: Journal file already exists
- **WHEN** a journal with the same name exists
- **THEN** the command stops before it changes anything and does not overwrite the file

### Requirement: Undo reverses a journalled run
The `undo` command SHALL go through the journal from last line to first, delete the stacks the
run created if they still exist, create the stacks it removed with their old covers, and restore
replaced covers. It SHALL exit with code 1 if a step failed.

#### Scenario: Undo of a create and a half-done regroup
- **WHEN** the journal holds one created stack and one regroup that failed after the delete
- **THEN** the created stack is deleted and the removed stack is created again, cover first

#### Scenario: The program was ended during a regroup
- **WHEN** the last line of the journal is marked as begun, and the old stack is gone
- **THEN** a stack that took its place is deleted and the old stack is created again

#### Scenario: Removed stack still exists
- **WHEN** a regroup failed before it deleted one of its old stacks
- **THEN** the undo leaves that stack alone

#### Scenario: Created stack is already gone
- **WHEN** a stack created by the run no longer exists
- **THEN** the undo skips it without an error

### Requirement: Older journals can be undone
The system SHALL undo any journal with one JSON object per line that uses the fields
`action`, `cover`, `created`, `removed`, `stack`, `old_primary` and `error`. This covers
journals written before version 1.0.

#### Scenario: Undo an older journal
- **WHEN** `undo` is given a journal from an earlier release
- **THEN** the changes recorded in it are reversed

## ADDED Requirements

### Requirement: A stopped run leaves no half-done change
When it is asked to stop, the system SHALL complete and journal the change that has begun, start no
other one, report what was done and exit with code 1. A second request SHALL end it at once.

#### Scenario: Stop during a regroup
- **WHEN** the program receives SIGTERM after it has deleted a stack that a larger one replaces
- **THEN** it creates the larger stack, writes it to the journal and stops
