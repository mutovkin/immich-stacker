# Spec Delta

## MODIFIED Requirements

### Requirement: Only stacks are changed

The system SHALL create, update and delete stacks, and create, fill and clear the albums named in
the settings. It SHALL change nothing else. It SHALL NOT delete, move or edit an asset.

#### Scenario: Requests of an apply run

- **WHEN** a run with `--apply` creates, re-covers and regroups stacks, and no album is set
- **THEN** every request that changes data is for a `/api/stacks` address
