# Proposal

## Why

The tool runs once and exits. New photos arrive every few days, so somebody has to remember to start
it. A container next to Immich should do this by itself, and say so when it cannot.

A person reads the plan before `--apply` today. Nobody does that for a service, so it must not
repeat a change that the owner has taken back.

## What Changes

- A new command `serve` does the work of `run` again and again. The pause is the setting
  `service.interval`, one hour by default. Without `--apply` it only reports, as `run` does.
- If neither Immich nor the photo folder has anything new, a run ends after two short questions. It
  reads no photo and does not fetch the list of assets.
- A new command `healthcheck` tells a container host whether the service works. The image has no
  shell, so the program has to answer itself.
- The service does not make a stack again that an earlier run made and that is gone now, because
  somebody dissolved it in Immich or reversed the run with `undo`.
- The service leaves out photos whose metadata Immich has not read yet.
- Two runs that change stacks can no longer work at the same time if they share a journal folder.
- The log of the service stays short: at most 20 lines for a run, and one for a run without changes.

### Out of scope

- `--restack` and `--fix-covers` in the service. They replace existing stacks, so a person should
  read the plan first.
- Reacting to an upload at once. Immich has no stable interface for it.
- A schedule by time of day. A run without new photos takes seconds, so the hour does not matter.
- A web page or an interface for metrics.
- Albums and tags. They get their own proposal.
- Any change to photos.

### Effect on existing stacks

The first run of the service does what `run --apply` would do, except for stacks that are gone. It
extends stacks as `run` does, and leaves all others alone. The journals of earlier runs have to be
in the journal folder of the service. Without them it does not know which stacks were its own and
which were dissolved.

## Capabilities

### New Capabilities

- `service`: repeated runs, their settings, failures, health and the length of the log

### Modified Capabilities

- `stack-changes`: only one run at a time changes stacks
- `command-line`: the new commands and their exit codes

## Impact

- **Code:** a loop and the health status in `internal/app`, a lock and a status file beside the
  journals, and two commands.
- **Settings:** a new section `service`. No existing setting changes.
- **Image:** a `HEALTHCHECK` in the `Dockerfile`. The default command stays as it is.
- **Order:** builds on the journals of `0002-restack-existing-stacks` and the scan of
  `0001-use-file-metadata`.
