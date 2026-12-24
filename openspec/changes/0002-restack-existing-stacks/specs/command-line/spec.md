# Spec Delta

## ADDED Requirements

### Requirement: Restacking needs a flag
The `run` command SHALL accept `--restack` with the values `own` and `all`; without a value it
means `own`. The flag SHALL NOT be accepted from the config file or an environment variable.

#### Scenario: Flag without apply
- **WHEN** `--restack` is given without `--apply`
- **THEN** the plan is printed and nothing changes

#### Scenario: Unknown value
- **WHEN** `--restack=some` is given
- **THEN** the command explains the problem and exits with code 2

### Requirement: The report shows what a restack replaces
The system SHALL print how many stacks a restack replaces. It SHALL list the planned restacks, up to
the number to show, with the old stacks, the new stacks and the files left without a stack, and
SHALL mark old stacks that are not the tool's own. For conflicts that
`--restack` could resolve, it SHALL print their number and the value needed.

#### Scenario: Conflicts that can be resolved
- **WHEN** a dry run without the flag finds 19 own stacks that no longer match
- **THEN** the report says that `--restack` would replace 19 stacks
