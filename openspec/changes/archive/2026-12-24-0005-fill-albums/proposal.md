# Proposal

## Why

A library with thousands of stacks does not show which photos were finished, which are merged HDR
photos and which are panoramas. The tool knows it for every stack. An album for each of the three
makes them easy to find.

## What Changes

- Three new settings: `albums.edited`, `albums.hdr` and `albums.panoramas`. Each is the name of an
  album, and empty by default. Then nothing changes.
- A run puts the cover of each matching stack into the album, and creates the album if there is
  none.
- If the cover of a stack changes, the new one takes the place of the old one.
- A photo that the owner took out of an album is not put back.
- The plan shows what would be added and taken out. The journal records it, and `undo` reverses it.

### Out of scope

- Tags. Immich writes them into sidecars beside the photos, or loses them when it reads the photos
  again.
- An album for exposure brackets that were not merged, and albums for folders.
- Deleting, renaming or sharing an album.

### Effect on existing stacks

None. Stacks that are right already are only read, and their covers are added to the albums.

## Capabilities

### New Capabilities

- `albums`: which photos belong in an album, and how a run and an undo change it

### Modified Capabilities

- `stack-changes`: a run may change stacks and these albums, and nothing else

## Impact

- **Code:** a rule in `internal/domain`, a port for albums with its adapter in
  `internal/adapters/immich`, and a step after the stacks in `internal/app`.
- **Journal:** new fields. Older versions of the tool ignore them, so they cannot reverse changes of
  albums.
- **API key:** `album.read`, `album.create`, `albumAsset.create` and `albumAsset.delete`, only if an
  album is set.
