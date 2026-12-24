# command-line Specification

## Purpose

Defines how the tool is run: its options, which files are in scope, how it reaches Immich, what it
prints and how it reports success or failure.

## Requirements

### Requirement: Options and defaults

The system SHALL accept `--url`, `--key-file`, `--root`, `--path-prefix`, `--library-id`, `--gap`,
`--apply`, `--fix-covers`, `--journal-dir`, `--undo`, `--show`, `--log-format` and `--version`.
`--url` and `--key-file` are required.

#### Scenario: Defaults

- **WHEN** only `--url` and `--key-file` are given
- **THEN** the root is `/mnt/photos`, the gap 2 seconds, the number of printed stacks 8, the log
  format `text` and the journal directory `~/.local/state/immich-stack`

#### Scenario: Wrong usage

- **WHEN** a required option is missing, or an option or argument is unknown
- **THEN** the command explains the problem on standard error and exits with code 2

### Requirement: The API key stays private

The system SHALL read the API key from the file given by `--key-file`. It SHALL NOT accept the key
as an option value, print it, or send it to a host other than the one in `--url`.

#### Scenario: Empty key file

- **WHEN** the key file is empty
- **THEN** the command reports it, sends no request and exits with code 1

#### Scenario: Server redirects

- **WHEN** the server answers with a redirect
- **THEN** the command does not follow it and reports an API error

### Requirement: Scope is limited to active images

The system SHALL read image assets from all result pages and use each asset once. It SHALL skip
trashed and offline assets, and those outside `--path-prefix` or `--library-id` when these are
given.

#### Scenario: Duplicate, foreign and trashed assets

- **WHEN** the pages hold one asset twice, one outside the path prefix and one in the trash
- **THEN** only the one asset is in scope

#### Scenario: Nothing in scope

- **WHEN** no asset is in scope
- **THEN** the command suggests checking the scope options and key permissions, and exits with code
  1

### Requirement: The report summarises the plan

The system SHALL print the number of assets in scope, intended stacks, single files, unmatched names
and shots in several albums, and the counts by stack size, cover kind and planned action.

#### Scenario: Counts

- **WHEN** a plan has 3 stacks to create and 138 that are already right
- **THEN** the plan line reads `create: 3, ok: 138`

### Requirement: The report lists the largest stacks

The system SHALL print the largest planned stacks, up to the `--show` number, with every file, its
exposure value and kind, and a mark on the cover. It SHALL name every `conflict` and `cover-differs`
stack.

#### Scenario: Large stacks first

- **WHEN** the plan has 20 stacks and `--show` is 8
- **THEN** the 8 stacks with the most files are listed, largest first

### Requirement: Output can be a JSON log

With `--log-format json`, the system SHALL replace the report with JSON events on standard output,
one per line, each with `time`, `level` and `msg`. It SHALL log the start, the plan counts, every
failed action and the result with its duration. It SHALL name at most `--show` `conflict` stacks and
SHALL NOT log successful actions one by one. The container image uses this format by default. Wrong
usage is still explained as text on standard error.

#### Scenario: Apply with a failed action

- **WHEN** a run with `--apply --log-format json` has one failed action
- **THEN** that action and the final event have the level `ERROR`, and the final event counts the
  failure

#### Scenario: Run cannot continue

- **WHEN** Immich cannot be reached and the format is `json`
- **THEN** the last event has the level `ERROR` and holds the error

### Requirement: Equal input gives an equal report

In text format, the system SHALL print the same report for the same library and options on every
run.

#### Scenario: Repeated dry run

- **WHEN** a dry run is repeated and the library has not changed
- **THEN** both reports are identical

### Requirement: Exit codes tell success from failure

The system SHALL exit with 0 on success, 1 when the run or any action failed, and 2 for wrong usage.

#### Scenario: Server cannot be reached

- **WHEN** Immich cannot be reached while assets are being read
- **THEN** the command reports the API error on standard error, changes nothing and exits with code
  1
