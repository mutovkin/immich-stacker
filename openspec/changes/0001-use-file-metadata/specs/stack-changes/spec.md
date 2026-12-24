# Spec Delta

## MODIFIED Requirements

### Requirement: Runs are dry by default
The system SHALL change nothing in Immich and write no journal unless `run --apply` or `undo` is
called.

#### Scenario: Dry run
- **WHEN** `run` is called without `--apply` and the plan holds stacks to create
- **THEN** it prints the plan, sends only read requests and exits with code 0

### Requirement: Undo reverses a journalled run
The `undo` command SHALL go through the journal from last line to first, delete the stacks the
run created if they still exist, create the stacks it removed with their old covers, and restore
replaced covers. It SHALL exit with code 1 if a step failed.

#### Scenario: Undo of a create and a half-done regroup
- **WHEN** the journal holds one created stack and one regroup that failed after the delete
- **THEN** the created stack is deleted and the removed stack is created again, cover first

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
