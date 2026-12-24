# Design

## Context

A run ends with stacks whose covers are known. The tags tell which files are merged HDR photos and
panoramas, and the rules know which covers are exports. Immich has albums with a name, and nothing
keeps two albums from having the same one.

## Goals / Non-Goals

**Goals:**

- Three albums that stay right by themselves.
- Never fight with the owner about a photo in an album.

**Non-Goals:**

- Finding edited photos that are in no stack.

## Decisions

### Albums instead of tags

Immich writes a tag into the sidecar of the photo, which can be the one of Lightroom. If the photo
folder is read-only, the tag is lost when Immich reads the photo again. An album is only in the
database of Immich.

### What belongs in an album

Only the cover is added. It stands for the whole stack, and an album with all frames would be hard
to look through.

| Album     | Stacks                                                                            |
| --------- | --------------------------------------------------------------------------------- |
| edited    | the cover is a JXL or JPEG export, and the stack has a RAW file or DNG            |
| hdr       | a file is marked as merged HDR in its tags, or its name says so, as in `-HDR.dng` |
| panoramas | the same for merged panoramas, and panoramas that were found by their pictures    |

An HDR panorama is in two albums, and in all three if it was exported. The cover is the one that
Immich shows. If the owner chose another one, that one counts. A JPEG that the camera wrote is no
export.

A merged file that is in no stack is added too if its tags mark it. A name alone is not enough
there, because phones use such names as well.

Stacks that the run leaves alone because they mix in other files are left out.

### Finding the album

The journals know the album that the tool filled last. It is used as long as it exists, so the owner
can rename it. Otherwise it is the album of the owner with the name in the settings. If there are
two of that name, the run says so before it changes anything. If there is none, it is created.

### Photos that the owner took out

The journals know every photo that the tool added. If one is not in the album any more, the owner
took it out, and it is not added again. After an `undo` it may be. If the outcome of a request is
unknown, the photo is offered again.

The tool takes out only photos that it added itself, and only if they are not the cover of a stack
any more. A photo stays if a rule was switched off, since a run with other settings must not empty
an album.

### After the stacks

Albums are changed after all stacks. If the change of a stack failed, its photos are left out, and
the next run adds them. Photos are added in groups of 500, with one line in the journal before and
after each request.

### Undo leaves the album

`undo` takes out the photos that the run added, and puts back those that it took out. An album that
the run created stays, even if it is empty, because the owner may have added photos or shared it.

## Risks / Trade-offs

- [The journals are lost] → The tool does not know its additions any more. It takes nothing out, and
  adds photos again that the owner took out.
- [A photo in an album is archived] → Immich does not list it, neither in the album nor in the library.
  Nothing happens to it, also in an undo.
- [An owner gives the name of an album with other photos] → They stay, because the tool takes out
  only its own.

## Migration Plan

1. Give the API key the four permissions.
2. Set the names, and read the plan of a dry run.
3. Run with `--apply`. To go back, `undo` the run.
