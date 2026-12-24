# albums Specification

## Purpose

Fills up to three albums with edited photos, merged HDR photos and panoramas, so that their owner
finds them quickly, and never undoes what the owner changed in them.

## Requirements

### Requirement: Albums are off by default

The system SHALL change an album only if its name is set in `albums.edited`, `albums.hdr` or
`albums.panoramas`. Without any of them it SHALL NOT read or change albums.

#### Scenario: No name

- **WHEN** no album is set and `run --apply` makes stacks
- **THEN** no request for an album is sent

### Requirement: Edited photos

The album `albums.edited` SHALL get the cover of every stack whose cover is a JXL or JPEG export and
that also has a RAW file or DNG. A JPEG that the camera wrote SHALL NOT count as an export.

#### Scenario: Export of a RAW file

- **WHEN** a stack has a RAW file, a DNG and a JXL export, which is its cover
- **THEN** the JXL file is added

#### Scenario: Camera JPEG

- **WHEN** a stack has a RAW file and the JPEG that the camera wrote beside it
- **THEN** nothing is added

### Requirement: Merged HDR photos and panoramas

The albums `albums.hdr` and `albums.panoramas` SHALL get the cover of every stack with a file that
was merged in this way, by its tags or its name. The latter SHALL also get the cover of panoramas
found by their pictures. A merged file in no stack SHALL be added itself if its tags mark it.

#### Scenario: HDR panorama

- **WHEN** a stack has an HDR panorama and its frames
- **THEN** its cover is added to both albums

#### Scenario: Found panorama

- **WHEN** a panorama was found by its pictures and never merged
- **THEN** its middle frame is added to the album for panoramas

#### Scenario: Sources deleted

- **WHEN** only the merged file of an HDR photo is left
- **THEN** it is added to the album for HDR photos

### Requirement: The album follows the cover

If a photo that the tool added is not the cover of a stack any more, and does not belong in the
album for another reason, the system SHALL take it out. It SHALL NOT take out any other photo.

#### Scenario: New export

- **WHEN** a newer export becomes the cover of a stack
- **THEN** it takes the place of the old one in the album

#### Scenario: Photo of the owner

- **WHEN** the owner added a photo to the album that matches no rule
- **THEN** it stays

### Requirement: The owner has the last word

The system SHALL NOT add a photo again that it had added and that the owner took out. It SHALL go on
with an album that the owner renamed.

#### Scenario: Photo taken out

- **WHEN** the owner takes a photo out of an album and `run --apply` follows
- **THEN** the photo is not added again

#### Scenario: Renamed album

- **WHEN** the owner renames the album and `run --apply` follows
- **THEN** new photos go into it, and no other album is created

### Requirement: Finding or creating the album

The system SHALL use the album it filled before, then an album of the owner with this name. It SHALL
create one if there is none. If there are several with this name, it SHALL end with an error before
it changes anything.

#### Scenario: Two albums of one name

- **WHEN** the owner has two albums called Edited and the tool has filled none of them
- **THEN** the run explains it, changes nothing and exits with code 1

### Requirement: Albums in the plan

The report SHALL name each album with the number of photos to add and to take out, and the number
that the owner took out. A dry run SHALL change nothing.

#### Scenario: Dry run

- **WHEN** a run without `--apply` finds ten photos for an album that does not exist
- **THEN** the report shows a new album with ten photos, and no album is created

### Requirement: Albums are journalled and reversible

The system SHALL write a journal line before and after each change of an album. `undo` SHALL take
out what the run added and put back what it took out. It SHALL NOT delete an album.

#### Scenario: Undo

- **WHEN** a run created an album with ten photos and is undone
- **THEN** the album is empty, and the next run may fill it again

#### Scenario: Failed stack

- **WHEN** the change of a stack failed
- **THEN** its photos are neither added nor taken out in this run
