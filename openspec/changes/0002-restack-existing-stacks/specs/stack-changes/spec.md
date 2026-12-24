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
- **THEN** the new stack that holds this file keeps it as cover, also when it is replaced again

#### Scenario: The library changes after the plan
- **WHEN** one of the old stacks got another cover or another file after the run has listed the stacks
- **THEN** no stack of the unit changes, and the failure is reported

### Requirement: Undo keeps ownership
The system SHALL recognise a stack that an undo has restored as its own if the first one was.

#### Scenario: Undo of an older run
- **WHEN** a restack was undone and made again by a later run, and the first one is undone once more
- **THEN** nothing changes, and the undo reports that a later run replaced the stack

#### Scenario: Restack after an undo
- **WHEN** a split of an own stack is undone and `--restack=own` is planned again
- **THEN** the restored stack is the tool's own
