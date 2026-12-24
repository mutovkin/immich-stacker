# Design

## Context

A plan compares intended groups with the stacks in Immich. A stack that lies wholly inside a
group is replaced by the larger one. A stack with any other file is a conflict, because the
tool cannot tell its own mistake from a choice of the owner.

Immich does not record who made a stack. The journals do record the ID of each stack created.

## Goals / Non-Goals

**Goals:**

- Correct wrong stacks after a rule change or a bug, in one run and with a way back.
- Never replace the owner's own stacks unless asked to.

**Non-Goals:**

- Remembering single decisions of the owner, such as "never stack these two".

## Decisions

### A stack is the tool's own if a journal says so and it is unchanged

The journal gets the files and the cover of every stack it creates. A stack in Immich is the
tool's own when its ID is in a journal and it has exactly those files. If somebody added or
removed a file, it is treated as made by hand. Another cover does not make it foreign, but
the new stack that holds this cover keeps it, unless `--fix-covers` is given. The same is true for
the cover of a stack made by hand. The last cover that the tool itself gave a stack is no choice of the
owner, and neither is one that the rules would take as well. The journal marks a new stack that keeps
a chosen cover, so that the next restack keeps it too.

The database of `0001-use-file-metadata` was considered for this. Journals were chosen because
they exist without a database. If they are deleted, stacks count as made by hand, which is the
safe side.

### Stacks and groups that share files are replaced together

Splitting one stack can touch several groups, and a group can touch several stacks. All stacks
and groups connected through shared files form one unit. The unit is planned as `restack` only
if every stack in it may be replaced and all their files are in scope. Otherwise its groups
stay conflicts. Files that end up in no group are left without a stack.

A stack can also hold files that are in no group at all. An own one is removed, because the rules no
longer join its files. One made by hand stays, also with `all`: nothing would take its place, and the
owner can know more about the photos than the rules do.

### A file that was not read blocks its unit

With a database, a file without tags joins no sequence. A frame that could not be read for a moment
would split a good bracket. So a unit with such a file stays a conflict. The same is true for a photo
whose sidecar could not be read, because the tags that join a panorama can be there, and for a file
whose name does not tell which photo it belongs to.

### The journal is written before a removal

For each unit, the journal gets a line with the stacks to be removed, then they are removed, and
then each new stack gets its own `restack` line. The existing `undo` reads lines from last to
first, so it deletes the new stacks and then creates the old ones again. A regroup uses the
same order.

If the tool stops between the first line and the removal, the old stacks still exist. The line
therefore holds their IDs, and `undo` skips those that are still there. Directly before the removal,
the tool checks that the old stacks are as planned and that no other stack holds one of the files.

### Failures

If a removal or creation fails, the unit is reported as failed and the run continues with the
next. The files may then be without a stack. The next run plans `create` for them, or `undo`
brings the old stacks back.

### A flag, not a setting

`--restack` can only be given on the command line, like `--apply`. A service that restacked on
its own after every upgrade could rearrange a whole library because of one bug.

## Risks / Trade-offs

- [A bug in a new rule splits good stacks] → Only with the flag, only in scope, shown in the dry
  run first, and `undo` restores them.
- [Restored stacks get new IDs, so they no longer count as the tool's own] → `undo` writes a
  journal of its own with the restored stacks that were the tool's own.
- [`--restack=all` replaces stacks made by hand] → The dry run marks these stacks, and the
  documentation advises a single album.

## Migration Plan

1. Release with the new journal fields, so stacks made from then on are recognised.
2. Restack the trial album with `--restack=all` after a dry run read by the owner.
3. To go back, use `undo` with the journal of that run.
