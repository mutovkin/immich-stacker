# Proposal

## Why

A panorama that was never merged looks like single shots or separate brackets today. Its frames are
taken by hand, so neither the pauses nor the camera settings tell that they belong together. The
pictures do: each frame shows the scene moved by a similar distance in the same direction.

A test with 49,215 shots of six years set the limits. Another one with 31,007 shots of four other
years checked them. There, 43 of the 50 sequences found were panoramas, and so were all 24 taken
with the camera held upright.

## What Changes

- The tool compares small pictures of neighbouring positions and joins those of a panorama. No
  merged file is needed. The setting `grouping.find-panoramas` turns it on.
- The frame of the middle position is the cover, unless a merged file, an export or a rating says
  otherwise.
- A panorama that somebody dissolves is not made again. The brackets in it are stacked on their own.
- The limits are settings: the number of positions, the total movement, the drift, the largest step
  and the longest pause.

### Out of scope

- Movement up or down. In the test, none of seven such sequences was a panorama.
- Panoramas of two or three positions. Most sequences of three were birds, trains or a changed
  framing.
- Several rows as one panorama. Each row can become a stack.
- Merging the pictures.
- Any change to photos.

### Effect on existing stacks

None unless the setting is on. Then brackets that are stacks already can become part of one
panorama. As with every other rule, only `--restack` replaces them.

## Capabilities

### Modified Capabilities

- `shot-grouping`: finds panoramas by their pictures
- `cover-selection`: the middle position is the cover
- `stack-changes`: a dissolved panorama stays dissolved

## Impact

- **Code:** a rule in `internal/domain`, and an adapter that reads and compares pictures. It needs
  no new library and no other program.
- **Database:** a new table with the result of each comparison. It needs a migration.
- **Speed:** the first run reads about 10 KB for each photo with a close neighbour. Later runs read
  only new ones.
- **Requires:** a database and the photo folder.
- **Order:** builds on the brackets of `0001-use-file-metadata`, the replacing of stacks of
  `0002-restack-existing-stacks` and the memory of dissolved stacks of `0003-run-as-a-service`.
