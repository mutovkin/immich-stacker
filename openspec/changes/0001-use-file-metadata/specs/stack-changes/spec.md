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
created with its files, the stacks removed with their covers and files, or the previous cover. A
failed action SHALL also hold its error, and whether it may have been carried out all the same.

#### Scenario: Regroup fails halfway
- **WHEN** a `regroup` deletes the old stack and then fails to create the new one
- **THEN** its journal line holds the removed stack, its cover and files, and the error

#### Scenario: Journal file already exists
- **WHEN** a journal with the same name exists
- **THEN** the command stops before it changes anything and does not overwrite the file

### Requirement: Undo reverses a journalled run
The `undo` command SHALL go through the journal from last line to first, delete the stacks the
run created if they still exist, create the stacks it removed with their old covers, and restore
replaced covers. It SHALL change a stack only if the stack is as the run left it, report every other
one as a failure, and continue. It SHALL exit with code 1 if a step failed.

#### Scenario: Undo of a create and a half-done regroup
- **WHEN** the journal holds one created stack and one regroup that failed after the delete
- **THEN** the created stack is deleted and the removed stack is created again, cover first

#### Scenario: The program ended during a change
- **WHEN** the last line of the journal is marked as begun or incomplete
- **THEN** a stack with exactly the files and the cover of the change is deleted, and removed stacks are created again

#### Scenario: Lost answer
- **WHEN** Immich created a stack, but the answer did not arrive
- **THEN** the undo finds the stack by its files and cover, and deletes it

#### Scenario: Refused change
- **WHEN** Immich refused to create a stack, and the owner made the same one by hand
- **THEN** the undo leaves it alone

#### Scenario: Files are in another stack now
- **WHEN** the owner has put a file of a removed stack into another stack
- **THEN** the undo leaves that stack alone, reports a failure and continues with the other changes

#### Scenario: The owner changed a stack
- **WHEN** a stack of the run has other files than the run gave it, or another cover
- **THEN** the undo leaves the stack alone and reports a failure

#### Scenario: Stack of archived files
- **WHEN** the files of a stack are archived, so that Immich does not name their stack when it is asked for one of them
- **THEN** the undo finds the stack in the list of all stacks, and treats it like any other

#### Scenario: Another library
- **WHEN** none of the photos in the journal exists for the API key
- **THEN** the undo changes nothing and reports a failure

#### Scenario: Interrupted undo
- **WHEN** an undo was stopped and is run again
- **THEN** it reverses the rest and leaves alone what has been reversed

#### Scenario: Removed stack still exists
- **WHEN** a regroup failed before it deleted one of its old stacks
- **THEN** the undo leaves that stack alone

#### Scenario: Created stack is already gone
- **WHEN** a stack created by the run no longer exists, and its files are in no stack
- **THEN** the undo skips it without an error

### Requirement: Older journals can be undone
The system SHALL undo any journal with one JSON object per line that uses the fields
`action`, `cover`, `created`, `removed`, `stack`, `old_primary` and `error`. This covers
journals written before version 1.0.

#### Scenario: Undo an older journal
- **WHEN** `undo` is given a journal from an earlier release
- **THEN** the changes recorded in it are reversed

#### Scenario: Stack of an older journal is gone
- **WHEN** a journal does not name the files of a created stack, the stack is gone, and a later run replaced it or may have
- **THEN** the undo reports a failure

## ADDED Requirements

### Requirement: Every change is announced in the journal
Before each action, the system SHALL write a line that is marked as begun. Every line SHALL be on the
disk before the next action starts.

#### Scenario: The program is killed during a change
- **WHEN** the program is killed after it has sent a change to Immich, and before it has the answer
- **THEN** the last line of the journal names the change, and an undo can reverse it

### Requirement: An undo is journalled
The `undo` command SHALL write a journal in the folder of the journal it reverses, with the new ID of
each stack that it creates again. It SHALL read the other journals of that folder to find such stacks.

#### Scenario: Undo of two runs
- **WHEN** a second run replaced a stack of the first one, and the second run is undone, then the first
- **THEN** the library has the stacks from before the first run

#### Scenario: Undo of the earlier run only
- **WHEN** a second run replaced a stack of the first one, and only the first run is undone
- **THEN** the undo leaves the larger stack alone and reports that later runs have to be undone first

#### Scenario: Undo of an undo
- **WHEN** the journal of an undo is undone
- **THEN** the library has the stacks from before that undo

### Requirement: A stack changed during the run is left alone
Immich takes a file out of its old stack if a new one gets it. Directly before a change, the system
SHALL check that the stacks to be replaced are as planned, and that no other stack holds a file of the
new one. Otherwise it SHALL change nothing for this group, report a failure and continue.

#### Scenario: The owner makes a stack during a run
- **WHEN** the owner stacks a file after the run has listed the stacks, and the plan puts it into a new stack
- **THEN** the stack of the owner stays as it is, and the run exits with code 1

#### Scenario: A photo is deleted during a run
- **WHEN** a photo of a new stack is deleted after the run has listed the photos
- **THEN** the stacks to be replaced stay as they are, and the run exits with code 1

### Requirement: No change without a journal
The system SHALL stop before the next change if it cannot write a line of the journal.

#### Scenario: The disk is full
- **WHEN** a line cannot be written
- **THEN** no other change is started, and the command exits with code 1

### Requirement: A stopped run leaves no half-done change
When it is asked to stop, the system SHALL complete and journal the change that has begun, start no
other one, report what was done and exit with code 1. A second request SHALL end it at once.

#### Scenario: Stop during a regroup
- **WHEN** the program receives SIGTERM after it has deleted a stack that a larger one replaces
- **THEN** it creates the larger stack, writes it to the journal and stops
