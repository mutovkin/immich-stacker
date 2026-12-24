# Design

## Context

The rules group shots into brackets and bursts from the tags of the files. A merged panorama is
joined with its frames if `grouping.panoramas` is on. For panoramas without a merged file, runs with
equal exposure, zoom and orientation were tried: 4,233 runs, of which 60 were known panoramas.

## Goals / Non-Goals

**Goals:**

- Find most panoramas with at least four positions.
- Be right in most cases. Some wrong stacks are accepted, because they can be dissolved.
- Work for brackets at each position.

**Non-Goals:**

- Pictures good enough to merge.
- Recognising what a picture shows.

## Decisions

### Compare pictures, not settings

Two pictures are laid over each other at every possible shift. The shift at which the overlapping
parts match best is the movement. This is a normalized cross-correlation, computed with a Fourier
transform. A match counts more the larger the overlap is, because small areas match by chance.

The pictures are 96 pixels wide and grey. Slow changes of brightness are removed first, so that
frames with different exposures still match.

OpenCV was considered. From Go it needs a large C++ library in the image, and the task is only to
find one shift between two tiny pictures.

### Thumbnails inside the photos

Camera files hold a JPEG of about 160 pixels, and the stored tags name its place and length. The
program reads only these bytes. In a test, thumbnails and pictures of 320 pixels gave the same
result for 47 of 49 sequences. A DNG without a camera file beside it has only a larger preview,
which is read instead.

Thumbnails from Immich were considered. They need another permission for the API key, and one
request for each photo.

### One picture for each position

Brackets and bursts are found first. Each of them is one position, and its frame with the middle
exposure stands for it. Comparing the last frame of one bracket with the first of the next broke
long panoramas in the test, because their exposures differ most.

The frames of a burst have the same exposure, and some panoramas are bursts while the camera turns.
Between bursts, the last frame of one is compared with the first of the next. Comparing their
middles would skip the movement during the burst.

### What makes a panorama

| Rule                                         | Setting              | Default |
| -------------------------------------------- | -------------------- | ------- |
| at least this many positions                 | `panorama-positions` | 4       |
| total movement, in widths of the picture     | `panorama-movement`  | 0.5     |
| largest drift to the other side in one step  | `panorama-drift`     | 0.06    |
| largest step, as a multiple of the usual one | `panorama-step`      | 3       |
| longest pause between two positions          | `panorama-pause`     | 30 s    |

All positions have the same camera, zoom and orientation, and all steps go the same way. Movement
counts only sideways as the camera was held:

| At least four positions | Panoramas | Others |
| ----------------------- | --------- | ------ |
| held upright, sideways  | 30        | 2      |
| held level, sideways    | 20        | 16     |
| held level, up or down  | 0         | 7      |

The numbers are from the photos that set the limits, before the other limits apply.

### Results are kept, pictures are not

The database keeps the shift for each pair of file contents, by their checksums, with the version of
the method. An hourly run then reads and compares only new pairs. Keeping the pictures would take
several hundred megabytes and still need the comparison each time.

### Off by default

A stack that is too large does not heal, and one in seven was wrong in the test. An owner who
prefers finding panoramas turns the setting on.

### Dissolved panoramas

A person can dissolve a wrong panorama in Immich. No run makes it again, neither by hand nor in the
service, because the finding is a guess. Its brackets and bursts are then groups of their own, as if
the setting were off. The journal tells which stacks were panoramas.

## Risks / Trade-offs

- [Something that moves past the camera looks like a panorama] → The camera follows a bird while the
  background moves. Bursts of this kind are one stack already. The rest can be dissolved.
- [Few details, such as sea and sky] → The match is too weak, and the frames stay single. That is
  the safe side.
- [Photos arrive while Immich imports a folder] → The brackets can be stacks before the panorama is
  complete. A later run replaces them with the panorama, as it does with any stack that is only too
  small.
- [The limits fit one photographer] → All of them are settings.

## Migration Plan

1. The migration adds an empty table. Nothing else changes.
2. Turn on `grouping.find-panoramas` and read a dry run.
3. Apply it. Brackets that are stacks already are replaced.

To go back, turn the setting off and `undo` the run.
