# Spec Delta

## ADDED Requirements

### Requirement: A restack replaces stacks as one unit
For a `restack`, the system SHALL remove the old stacks and then create the new ones. If a step
fails, it SHALL report the unit as failed and continue with the next one.

#### Scenario: Undo of a split
- **WHEN** a run replaced one stack with two and its journal is undone
- **THEN** the two stacks are deleted, and the old one exists again with its files and cover

#### Scenario: Creation fails
- **WHEN** the old stack is removed and one of the new stacks cannot be created
- **THEN** the failure is reported, the exit code is 1, and an undo restores the old stack

#### Scenario: Cover chosen by the owner
- **WHEN** an own stack with another cover is split and `--fix-covers` is not given
- **THEN** the new stack that holds this file keeps it as cover

### Requirement: Undo keeps ownership
The system SHALL write a journal for an undo that restores stacks, so that restored stacks that
were the tool's own are recognised again.

#### Scenario: Restack after an undo
- **WHEN** a split of an own stack is undone and `--restack=own` is planned again
- **THEN** the restored stack is the tool's own

## MODIFIED Requirements

### Requirement: Every apply run is journalled
The system SHALL write one JSON line per step to a new file in the journal directory. It SHALL
write the stacks to be removed, with their IDs, covers and files, before it removes them. It
SHALL write a created stack, with its cover and files, or the previous cover of a changed one,
as soon as the step ends. A failed step SHALL also have its error.

#### Scenario: Regroup fails halfway
- **WHEN** a `regroup` deletes the old stack and then fails to create the new one
- **THEN** the journal holds the removed stack, its cover and files, and the error

#### Scenario: Run is interrupted before a removal
- **WHEN** the run stops after the line for a removal was written and before the stack is removed
- **THEN** an undo finds the stack still there and leaves it alone

#### Scenario: Journal file already exists
- **WHEN** a journal with the same name exists
- **THEN** the command stops before it changes anything and does not overwrite the file
