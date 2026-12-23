# Proposal

## Why

The tool can make a stack larger, but it never splits one. When a rule changes, or a bug grouped
too much, the old stacks turn into conflicts that stay forever. The only way out is to undo the
whole run from its journal, which also removes the stacks that were right.

The next rules make this real. They keep single shots seconds apart in separate stacks, which
today's rules join.

## What Changes

- A new flag `--restack` lets `run` replace stacks that no longer match the rules: split them,
  join them, or move files between them. Without it, nothing changes compared with today.
- `--restack=own` is the default meaning of the flag. It touches only stacks that this tool
  made and nobody changed since. `--restack=all` also replaces stacks made or changed by hand.
- The dry run shows each stack to be replaced, and the stacks that take its place.
- The journal records the files of every stack it creates, so the tool can recognise its own.
- The journal line for a removed stack is written before the stack is removed. Today it is
  written afterwards, so a crash in between loses it.
- `undo` reverses a restack like any other change.

### Out of scope

- Restacking without the flag, or from a setting in the config file.
- Stacks with a file outside the scope of the run. They stay conflicts.
- Any change to photos.

### Effect on existing stacks

None without `--restack`. Stacks made before this change have no file list in their journal, so
they do not count as the tool's own. They need `--restack=all`, best limited to one album with
`--path-prefix`.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `stack-planning`: a plan for stacks that no longer match, and which stacks are the tool's own
- `stack-changes`: replacing stacks, and a journal that is written before a removal
- `command-line`: the flag and its part of the report

## Impact

- **Code:** planning in `internal/domain`, the apply and undo steps in `internal/app`, and the
  journal reader, which also has to look through earlier journals.
- **Journal:** two new fields. Older journals can still be undone.
- **Order:** builds on the `run` command from `0001-use-file-metadata`. It does not need the
  database.
