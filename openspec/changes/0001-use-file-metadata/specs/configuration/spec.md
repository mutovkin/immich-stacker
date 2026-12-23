# Spec Delta

## Purpose

Defines where settings come from, which source wins, and how mistakes in them are reported.

## ADDED Requirements

### Requirement: Settings come from four sources
The system SHALL take each setting from the first source that has it: command-line flag,
environment variable, config file, built-in default. Environment variables SHALL start with
`IMMICH_STACKER_` and use underscores for dots and dashes.

#### Scenario: Flag beats the other sources
- **WHEN** the config file sets `grouping.gap` to `3s`, `IMMICH_STACKER_GROUPING_GAP` is `4s` and `--gap 5s` is given
- **THEN** the gap is 5 seconds

#### Scenario: No config file
- **WHEN** no config file exists and none was named
- **THEN** the command runs with flags, environment variables and defaults

### Requirement: Every rule can be configured
The system SHALL offer a setting for each choice a user may want to make differently: camera
tags, the pause between single shots, panoramas, name patterns, ratings, rejected files and export preference.

#### Scenario: Middle exposure instead of rating
- **WHEN** `cover.rating` is `false`
- **THEN** a sequence cover is the middle exposure, whatever the ratings are

### Requirement: Mistakes in the configuration stop the command
The system SHALL reject unknown keys and invalid values, name the key, change nothing and exit
with code 2.

#### Scenario: Misspelled key
- **WHEN** the config file has the key `grouping.panorama`
- **THEN** the command names the unknown key and exits with code 2

#### Scenario: Misspelled environment variable
- **WHEN** `IMMICH_STACKER_LIBRARY_PATHPREFIX` is set
- **THEN** the command names the unknown variable and exits with code 2, instead of running on the whole library

### Requirement: The configuration cannot apply changes by itself
The system SHALL accept `--apply` and `--fix-covers` as flags only.

#### Scenario: Apply in the config file
- **WHEN** the config file has the key `apply`
- **THEN** the command rejects it as an unknown key

### Requirement: Secrets are read from files
The system SHALL read the API key and the database password from files named in the settings,
and SHALL NOT print or log them.

#### Scenario: Database cannot be reached
- **WHEN** the connection fails
- **THEN** the error names the host and holds no password
