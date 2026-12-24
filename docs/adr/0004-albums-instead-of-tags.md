# 0004: Mark photos with albums instead of tags

- Status: accepted
- Date: 2026-12-24

## Context

The tool knows which stacks were edited, merged to HDR or are panoramas. The owner wants to find
them in Immich. Immich offers tags and albums for this.

Immich writes a tag into the XMP sidecar beside the photo. That can be the sidecar of Lightroom. If
the photo folder is read-only, the tag is only in the database of Immich and is lost when Immich
reads the file again.

## Decision

Fill three albums, one for each kind, with the covers of the stacks. They are off by default. There
is no album for brackets that were never merged, because it would hold most of a library.

## Consequences

- No file changes, so the photo folder can stay read-only.
- The API key needs four more permissions if albums are used.
- An album has no owner per photo. The journals must tell which photos the tool added, so that it
  never takes out one that somebody else added.
