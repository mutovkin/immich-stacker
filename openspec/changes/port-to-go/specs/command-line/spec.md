# Spec Delta

## Purpose

Defines how the tool is run: its options, which files are in scope, how it reaches Immich,
what it prints and how it reports success or failure.

## ADDED Requirements

### Requirement: Options match the Python version
The system SHALL accept `--url`, `--key-file`, `--root`, `--path-prefix`, `--library-id`,
`--gap`, `--apply`, `--fix-covers`, `--journal-dir`, `--undo` and `--show`, with the
defaults of `immich-stack.py`. `--url` and `--key-file` are required.

#### Scenario: Defaults
- **WHEN** only `--url` and `--key-file` are given
- **THEN** the root is `/mnt/photos`, the gap 2 seconds and the number of printed stacks 8

#### Scenario: Wrong usage
- **WHEN** a required option is missing, or an option or argument is unknown
- **THEN** the command explains the problem on standard error and exits with code 2

### Requirement: The API key stays private
The system SHALL read the API key from the file given by `--key-file`. It SHALL NOT accept
the key as an option value, print it, or send it to a host other than the one in `--url`.

#### Scenario: Empty key file
- **WHEN** the key file is empty
- **THEN** the command reports it, sends no request and exits with code 1

#### Scenario: Server redirects
- **WHEN** the server answers with a redirect
- **THEN** the command does not follow it and reports an API error

### Requirement: Scope is limited to active images
The system SHALL read image assets from all result pages and use each asset once. It SHALL
skip trashed and offline assets, and those outside `--path-prefix` or `--library-id` when
these are given.

#### Scenario: Duplicate, foreign and trashed assets
- **WHEN** the pages hold one asset twice, one outside the path prefix and one in the trash
- **THEN** only the one asset is in scope

#### Scenario: Nothing in scope
- **WHEN** no asset is in scope
- **THEN** the command suggests checking the scope options and key permissions, and exits with code 1

### Requirement: The report matches the Python version
For the same library and options, the system SHALL print the same plan report as
`immich-stack.py`, character for character.

#### Scenario: Same library, both versions
- **WHEN** both versions make a dry run against the same server with the same options
- **THEN** their standard output is identical

### Requirement: Exit codes tell success from failure
The system SHALL exit with 0 on success, 1 when the run or any action failed, and 2 for
wrong usage.

#### Scenario: Server cannot be reached
- **WHEN** Immich cannot be reached while assets are being read
- **THEN** the command reports the API error on standard error, changes nothing and exits with code 1
