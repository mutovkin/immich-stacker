# Spec Delta

## ADDED Requirements

### Requirement: One run at a time changes stacks

The system SHALL let only one of `run --apply`, `undo` and `serve --apply` change stacks at a time
if they share a journal folder. Dry runs SHALL always be possible. After a crash the next run SHALL
need no cleaning up.

#### Scenario: Undo during a run

- **WHEN** `undo` is started while the service changes stacks
- **THEN** it says that another run is in progress, changes nothing and exits with code 1

#### Scenario: Service meets a manual run

- **WHEN** a run of the service is due while `run --apply` works
- **THEN** the service logs it and tries again after the interval, and this does not count as a
  failure

#### Scenario: Crash

- **WHEN** a run was killed
- **THEN** the next one starts without any help
