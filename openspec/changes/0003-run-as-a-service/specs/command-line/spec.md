# Spec Delta

## ADDED Requirements

### Requirement: Commands for a service

The system SHALL have the commands `serve` and `healthcheck`. `serve` SHALL take the settings of
`run`, and `service.interval`, `service.complete-interval` and `service.timeout` as flags,
environment variables or entries of the config file.

#### Scenario: Container

- **WHEN** the container is started with `serve --apply` and its settings as environment variables
- **THEN** the service runs without a config file

#### Scenario: Health of the container

- **WHEN** the container host runs the health check of the image
- **THEN** it needs no shell and no other settings than those of the service
