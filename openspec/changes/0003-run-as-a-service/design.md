# Design

## Context

`run` loads the settings, scans the photo folder if there is a database, plans and applies. Every
apply writes a journal, but only if there is something to change. The journals tell which stacks the
tool made and which an `undo` removed.

A scan of 20,000 unchanged files takes seconds. An empty photo folder already ends a scan with an
error, so a network drive that is not mounted does no harm.

## Goals / Non-Goals

**Goals:**

- Stack new photos without anybody having to think of it.
- Never fight with the owner about a stack.
- Recover alone from everything that passes, such as a restart of Immich or the database.

**Non-Goals:**

- Several services for one library.
- Changing settings without a restart.

## Decisions

### A loop in the program instead of a cron job

The image has no shell and no cron, and a scheduler outside would need access to the container host.
A timer in the program needs no new library. The interval counts from the start of a run. If a run
takes longer, the next one starts at once.

A cron expression was considered. It needs a library, and an hourly run that takes seconds has no
need for an hour of its own.

### A stack that is gone is not made again

The journals hold the files of every stack the tool made. If a group has exactly the files of such a
stack, and none of them is in a stack now, somebody has dissolved it. That can be the owner in
Immich or an `undo`. The service leaves it alone and counts it.

If the group has grown since, it is a new decision, so it is made. `run --apply` makes such stacks
as before, because a person has asked for it. A stack from a journal without files cannot be
recognised. Those are from the time before the first release.

### Photos without metadata wait

After an import Immich needs hours to read the metadata. Until then it reports the date of the file
instead of the photo. A wrong date can join photos that do not belong together, and a stack that is
too large does not heal. The service leaves out every shot with such a file and counts it. The next
run looks again.

### One lock in the journal folder

`run --apply`, `undo` and the service take an exclusive lock on a file in the journal folder for the
time of their work. The operating system releases it when the program ends, also after a crash, so
nothing has to be cleaned up. A lock in the database was considered, but `undo` and runs without a
database do not have one.

The service holds the lock only during a run. If it is taken, it logs that and tries again after the
interval. The two commands end with an error.

### A status file for the health check

The service writes `service.json` into the journal folder: when it last gave a sign of life, when
the last run ended, and how many failed in a row. It replaces the file in one step, so a reader
never sees half of it. `healthcheck` reads it and exits with 0 or 1.

| State                                       | Healthy                            |
| ------------------------------------------- | ---------------------------------- |
| waiting, or a run is in progress            | yes                                |
| the last run failed, the one before did not | yes, a restart of Immich is normal |
| three runs in a row failed                  | no                                 |
| no sign of life for two minutes             | no                                 |
| no file                                     | no                                 |

An HTTP address was considered. It would open a port only to answer the same question.

A run is stopped after `service.timeout`, six hours by default, and counts as failed. So a request
or drive that hangs shows up, although the sign of life goes on. The first scan of a large library
is the longest, and a scan that was stopped continues with the rest.

### Mistakes end the service, failures do not

Wrong settings end the program with code 2 at the start, before the first run. Everything else can
pass, such as a server or database that is not up yet. It is logged, and the next run tries again.
After a failed run the next one starts after a minute, then after twice as long each time, at most
after the interval.

### A short log

A log collector can drop lines above a limit. A run without changes logs one line with its numbers.
Another run logs its start, its plan, its progress once a minute and its end. Problems with single
files or stacks are named up to `output.show`, and the last line has the number of all. The journal
has every change.

## Risks / Trade-offs

- [A new rule groups wrongly, and nobody reads the plan] → Every run has a journal. Release notes
  name changes of the rules, and the documentation advises an exact version of the image and a dry
  run before an update.
- [Journals from another computer are missing] → The service logs at the start how many journals and
  stacks of its own it knows.
- [The lock does not work on some network drives] → The documentation asks for a local volume for
  the journals. If the lock is not supported, the run fails with an explanation.
- [An owner wants a dissolved stack back] → `run --apply` with `--path-prefix` makes it again.

## Migration Plan

1. Stop using the tool by hand, and copy the journals into the volume of the container.
2. Start the service without `--apply` and read the log of the first run.
3. Add `--apply`.

To go back, stop the container and `undo` its journals, newest first.

## Open Questions

- How Immich shows that it has not read the metadata of a photo yet. A library scan in progress has
  to answer this before the rule is built.
