# Spec Delta

## ADDED Requirements

### Requirement: The service repeats runs

The command `serve` SHALL start a run at once and then one every `service.interval`, one hour by
default, counted from the start of the last run. If a run takes longer, the next one SHALL start
when it ends.

#### Scenario: New photos

- **WHEN** photos arrive in Immich while `serve --apply` waits
- **THEN** the next run stacks them

#### Scenario: Long run

- **WHEN** a run takes 90 minutes and the interval is one hour
- **THEN** the next run starts when it ends, and never beside it

#### Scenario: Interval too short

- **WHEN** `service.interval` is less than one minute
- **THEN** the command explains the problem and exits with code 2

### Requirement: A run without news ends early

If no asset in Immich and no file in the photo folder has changed since the last complete run, a run
of the service SHALL end without reading a photo and without fetching the list of assets. The first
run SHALL be complete, and so SHALL one after each `service.complete-interval`, a day by default.

#### Scenario: Nothing new

- **WHEN** a run is due, and nothing has changed since the last complete one
- **THEN** it asks Immich once for changes, compares the sizes and dates of the files, and ends

#### Scenario: New photo

- **WHEN** Immich has imported one photo since the last complete run
- **THEN** the run is complete, and reads only this photo

#### Scenario: Rating changed in a sidecar

- **WHEN** only a sidecar in the photo folder has changed
- **THEN** the run is complete, and reads only this file

#### Scenario: Last run failed

- **WHEN** the last run failed before its end
- **THEN** the next one is complete

### Requirement: The service is dry by default

The system SHALL change stacks only if `serve` was started with `--apply`. It SHALL NOT accept this
as a setting. `serve` SHALL have no `--restack` and no `--fix-covers`.

#### Scenario: Without the flag

- **WHEN** `serve` runs without `--apply` and new photos have arrived
- **THEN** it logs the plan, changes nothing and writes no journal

#### Scenario: Undo

- **WHEN** a run of the service has made stacks
- **THEN** its journal can be undone like that of `run --apply`

### Requirement: Dissolved stacks stay dissolved

The service SHALL NOT make a stack if a journal records one with exactly the same files that is not
there now, because somebody dissolved it or took files out. It SHALL report how many it left out.
The command `run` SHALL still make them.

#### Scenario: Dissolved in Immich

- **WHEN** the owner dissolves a stack that the service made
- **THEN** the next run does not make it again

#### Scenario: One file taken out

- **WHEN** the owner takes one of three files out of a stack that the service made
- **THEN** the next run leaves the stack with the other two alone

#### Scenario: Undone

- **WHEN** a run is reversed with `undo` while the service waits
- **THEN** the next run does not make its stacks again

#### Scenario: Another version arrives

- **WHEN** the owner dissolved a stack of two files, and a third file of the same shot arrives
- **THEN** the next run makes a stack of three

### Requirement: Photos without metadata wait

While Immich has not read the metadata of a photo, the service SHALL make no stack in the album of
that photo, and SHALL report how many photos and stacks these are. It SHALL stop waiting for a photo
that Immich has had for more than a day.

#### Scenario: Import in progress

- **WHEN** Immich has read the metadata of two of the three frames of a bracket
- **THEN** the service makes no stack of the bracket until Immich has read the third

#### Scenario: Photo that is never read

- **WHEN** Immich cannot read a photo, and has had it for two days
- **THEN** the service stacks the other photos of its album

### Requirement: Failures do not end the service

The system SHALL log a failed run and try again. The first pause SHALL be one minute, and twice as
long after each further failure, up to the interval. It SHALL stop a run after `service.timeout`,
six hours by default, and treat it as failed. Wrong settings SHALL end the program at the start.

#### Scenario: Immich is not up yet

- **WHEN** Immich does not answer at the start and does so two minutes later
- **THEN** the service stacks the photos without a restart

#### Scenario: Run that hangs

- **WHEN** a run does not end within `service.timeout`
- **THEN** the service stops it, logs a failure and tries again

#### Scenario: Wrong setting

- **WHEN** the settings have a mistake
- **THEN** `serve` explains it and exits with code 2 before the first run

#### Scenario: Damaged photo

- **WHEN** a run came to its end, but one photo could not be read
- **THEN** the run reports the photo and does not count as failed, and the next one ends early if
  nothing else is new

### Requirement: The service stops in order

On an interrupt or termination signal the service SHALL finish the change in progress, complete the
journal and exit with code 0.

#### Scenario: Container is stopped

- **WHEN** the service gets a termination signal during a run
- **THEN** it starts no further change, and `undo` can reverse those that were made

### Requirement: Health can be checked

The command `healthcheck` SHALL exit with code 0 if the service works, and otherwise print the
reason and exit with code 1. The service SHALL count as broken after three failed runs in a row,
without a sign of life for two minutes, or if a run goes on although it was stopped.

#### Scenario: Long first scan

- **WHEN** the first run has been reading files for an hour
- **THEN** the service is healthy

#### Scenario: One failure

- **WHEN** only the last run failed
- **THEN** the service is healthy

#### Scenario: Database gone

- **WHEN** three runs in a row failed because the database does not answer
- **THEN** `healthcheck` prints the error of the last run and exits with code 1

#### Scenario: No service

- **WHEN** no service has run with this journal folder
- **THEN** `healthcheck` says so and exits with code 1

### Requirement: The log of the service is short

A run without changes and problems SHALL log one line with its numbers. With the default settings,
any other run SHALL log at most 20 lines. A run that takes longer than a minute SHALL also log one
line of progress a minute.

#### Scenario: Nothing new

- **WHEN** a run finds nothing to do
- **THEN** the log gets one line

#### Scenario: Many failures

- **WHEN** 500 changes of one run fail
- **THEN** the log names the first ones up to `output.show`, and the last line has the number of all
