# Run beside Immich

`serve` repeats what [`run`](../README.md#run) does, so new photos are stacked without anybody
having to think of it. It is meant for a container next to Immich.

```yaml
services:
    immich-stacker:
        image: ghcr.io/mutovkin/immich-stacker:X.Y.Z # an exact version, see "Updates"
        command: serve --apply
        restart: unless-stopped
        stop_grace_period: 2m
        environment:
            IMMICH_STACKER_IMMICH_URL: http://immich-server:2283
            IMMICH_STACKER_IMMICH_KEY_FILE: /run/secrets/immich-key
            IMMICH_STACKER_DATABASE_URL: postgres://stacker@database/stacker
            IMMICH_STACKER_DATABASE_PASSWORD_FILE: /run/secrets/db-password
        volumes:
            - /path/to/api-key:/run/secrets/immich-key:ro
            - /path/to/db-password:/run/secrets/db-password:ro
            - /path/to/photos:/mnt/photos:ro
            - immich-stacker-state:/state
volumes:
    immich-stacker-state:
```

Every [setting](../README.md#settings) of `run` works here too. The database and the photo folder
are optional, as they are there. The service needs Immich 4.

`/state` holds the journals and has to be on a local drive, because some network drives have no
locks. The program runs as user 1000, who must be able to write there and to read the other files.

Check that this user can read every photo. Some programs create files that only their owner may
read, and then membership in the group of the archive is not enough. As that user, GNU `find` lists
what is closed:

```sh
find /path/to/photos \( -type d ! -executable -o ! -readable \) -print
```

If it lists anything, let the container run as the owner of the photos, with `user:` in the compose
file. That user must be able to write to `/state` as well. Keep the photos mounted with `:ro`,
because the file modes do not stop the owner from writing. The service itself opens photos only for
reading.

## Start

1. If you used the tool by hand before, copy those journals into the volume. They tell the service
   which stacks it made and which you took apart.
2. If you use a database, run the command [`scan`](../README.md#scan-the-photo-files) once and wait
   for its end. The first scan reads every photo in full, for its checksum. For 7 TB over a network
   with 1 Gbit/s, that is most of a day. You can stop it and start it again, and it goes on where it
   was. The service would do the same scan, but make no stacks before its end, and count a run of
   more than six hours as failed.
3. Start the service without `--apply`. It then logs its plan and changes nothing. Read the first
   run. For the details, use `run` with `--log-format text`.
4. Add `--apply`.

## What a run does

A run starts every hour (`service.interval`). It first asks two short questions:

1. Has an asset changed in Immich since the last complete run? Immich answers this from its
   database.
2. Is a file in the photo folder new or gone, or has it another size or date? For this, the service
   lists the folder but opens no photo.

If both answers are no, the run ends. In a test with 12,585 photos on a local disk, this took 0.15
seconds, and a complete run without changes 19 seconds. If something is new, the run is complete: it
reads the new and changed files, once, then fetches the list of assets, makes the stacks and fills
the albums. A change that the service made is news as well, so one more complete run follows it.

Some changes are not seen that way, such as a photo that was deleted in Immich. So a complete run
follows at least once a day (`service.complete-interval`), and also after a start and after a
failure.

A complete run without a database took under three minutes for 143,094 photos, while Immich was busy
with the import of another 93,567.

Nobody reads the plan of a service, so it is more careful than `run`:

- **It never makes a stack twice.** If a journal has a stack with exactly the same files, somebody
  took it apart or took a file out. The service leaves that alone. `run --apply` makes the stack
  again. If another file of the shot arrives, that is a new decision, and the service makes the
  larger stack.
- **It waits for Immich.** While Immich has not read the metadata of a photo, the service makes no
  stacks in the album of that photo, because it may belong to one of them. After a day it stops
  waiting, because then something is wrong with the photo.
- **It replaces no stacks and no covers.** `--restack` and `--fix-covers` exist only for `run`.

`run --apply`, `undo` and the service never change stacks at the same time if they share a journal
folder. You can [undo](../README.md#run) a run of the service like any other, also while the service
waits.

## Problems

A failed run does not end the service. It tries again after one minute, then after two, four and so
on, up to the interval. A run that takes longer than `service.timeout`, six hours by default, is
stopped and counts as failed. Files that were read until then are not read again, so a very long
first scan continues. A mistake in the settings ends the program with code 2.

The image has a health check, `immich-stacker healthcheck`. The service is unhealthy after three
failed runs in a row, without a sign of life for two minutes, or if a run cannot be stopped. The
check takes the journal folder from the environment or the config file, so do not set it with a
flag.

The log has one JSON event per line, or text with `--log-format text`:

| Message                                                    | Meaning                                                              |
| ---------------------------------------------------------- | -------------------------------------------------------------------- |
| `nothing new`                                              | the run ended after the two questions                                |
| `nothing to do`                                            | a complete run found no change to make                               |
| `plan ready`, then `changes applied` or `dry run finished` | the run made changes, or would with `--apply`                        |
| `run failed`                                               | with the reason and the time until the next one                      |
| `another run is in progress`                               | somebody uses `run --apply` or `undo`; the service tries again later |

A file or folder that cannot be read is named in `file not readable`, and `unreadable_files` counts
them. The service goes on with the rest, and tries a file again when it changes and at every
complete run.

A long run also logs its progress once a minute. Problems with single files and changes are named up
to `output.show`, 8 by default. The last line of the run has the numbers of all, also of the stacks
left out: `dissolved` were taken apart, `waiting` need photos without metadata.

## Updates

A new version can group differently, and nobody would read its plan. So name an exact version of the
image, and before an update read the release notes and make a dry run with the new version.

To go back, stop the container and `undo` its journals, newest first.
