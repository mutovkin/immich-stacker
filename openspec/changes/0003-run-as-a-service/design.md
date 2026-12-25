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

### A run without news ends early

A photo is read once. Its tags, its checksum and the comparisons of its picture are in the database,
and are used again until the file or the method changes. What a run repeats is the list of all
assets of Immich. For 60,000 assets this is about 80 MB and took half a minute, while the program
itself worked for 1.4 seconds. With 200,000 assets an hourly run would keep Immich busy for nothing.

So the service first asks two short questions:

1. Has Immich changed an asset after the newest change that the last complete run saw? The search
   takes such a time (`updatedAfter`), and answered in 0.06 seconds. The times are those of Immich,
   so the clocks of two computers are not compared.
2. Has a file in the photo folder another size or date than in the database, or is one new or gone?
   This took 0.07 seconds for 18,672 files on a local disk.

If both answers are no, the run ends. Stacks that the service makes count as changes in Immich, so
one more complete run follows them. Some changes are not seen this way, such as a photo that was
deleted in Immich. A complete run therefore follows after `service.complete-interval`, a day by
default. A new version of the program and other settings also start with a complete run, because the
service always does so at its start.

Reading only the changed assets was considered. The rules need the neighbours of each photo as well,
and a complete run after real news is fast enough.

### A stack that is gone is not made again

The journals hold the files of every stack the tool made. If a group has exactly the files of such a
stack, and the stack is not there now, somebody has dissolved it or taken files out. That can be the
owner in Immich or an `undo`. The service leaves it alone and counts it.

If the group has grown since, it is a new decision, so it is made. `run --apply` makes such stacks
as before, because a person has asked for it. A stack from a journal without files cannot be
recognised. Those are from the time before the first release.

### Photos without metadata wait

After an import Immich needs hours to read the metadata. Until then it reports the date of the file
instead of the photo. A wrong date can join photos that do not belong together, and a stack that is
too large does not heal. A photo without any metadata is even missing in the list of assets, so a
bracket can seem to have two frames. A request of its own returns these photos. The service asks
before and after it reads the list, because a photo can be imported or read in between.

A frame that was not read tells nothing about its neighbours, so the service cannot know which
stacks it belongs to. But no stack has files of two albums. The service therefore makes none in the
album of such a photo until Immich has read it, or for a day. The next run looks again.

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
| a run goes on 5 minutes after its timeout   | no                                 |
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
Another run logs its plan, its progress once a minute and its end. Problems with single files or
stacks are named up to `output.show`, and the last line has the number of all. The journal has every
change.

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

None. A large import into a real library confirmed what the source code of Immich says: photos that
were not read are missing in the list, and the request of its own returns them.
