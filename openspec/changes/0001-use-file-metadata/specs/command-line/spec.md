# Spec Delta

## ADDED Requirements

### Requirement: Commands
The system SHALL offer the commands `run`, `undo`, `scan` and `outdated`. Without a command it
SHALL print the help text and change nothing.

#### Scenario: Undo
- **WHEN** `immich-stacker undo <journal>` is called
- **THEN** the run recorded in the journal is reversed

## MODIFIED Requirements

### Requirement: Options and defaults
The `run` command SHALL accept `--url`, `--key-file`, `--root`, `--path-prefix`, `--library-id`,
`--gap`, `--apply`, `--fix-covers`, `--journal-dir`, `--show` and `--log-format`. Every command
SHALL accept `--config`. The address and the key file are required and can come from any
source of settings.

#### Scenario: Defaults
- **WHEN** only the address and the key file are given
- **THEN** the root is `/mnt/photos`, the gap 2 seconds, the number of printed stacks 8, the log format `text` and the journal directory `~/.local/state/immich-stack`

#### Scenario: Wrong usage
- **WHEN** a required setting is missing, or an option or argument is unknown
- **THEN** the command explains the problem on standard error and exits with code 2
