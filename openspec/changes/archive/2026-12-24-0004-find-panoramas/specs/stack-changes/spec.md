# Spec Delta

## ADDED Requirements

### Requirement: A dissolved panorama is not made again

If a panorama was found by its pictures and its stack is gone, no run SHALL make it again. Its
brackets and bursts SHALL be groups of their own. The journal SHALL say which stacks were made this
way.

#### Scenario: Dissolved in Immich

- **WHEN** the owner dissolves a panorama of four brackets and `run --apply` follows
- **THEN** the four brackets become four stacks, and the panorama is not made

#### Scenario: Undone

- **WHEN** `undo` has reversed the run that made a panorama
- **THEN** the next run does not make it again
