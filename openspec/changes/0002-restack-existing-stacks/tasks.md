# Tasks

## 1. Journal

- [ ] 1.1 Add the files of created stacks and the IDs of removed stacks; verify older journals can still be read and undone
- [ ] 1.2 Write removals before they happen, for `regroup` too; verify with a run stopped at every step that an undo gives the first state again
- [ ] 1.3 Find own stacks in all journals of the directory; verify the three ownership scenarios and a damaged journal, which is reported and skipped

## 2. Planning

- [ ] 2.1 Connect stacks and groups that share files; verify with splits, joins, moved files and random libraries that no file is in two stacks
- [ ] 2.2 Plan `restack` for `own` and `all`; verify every scenario, and that plans without the flag do not change

## 3. Applying

- [ ] 3.1 Carry out a restack and keep covers chosen by the owner; verify every scenario, including failed requests
- [ ] 3.2 Write a journal for an undo; verify restored stacks are recognised as own

## 4. Command and documents

- [ ] 4.1 Add the flag, the report and the log events; verify text and JSON output and the exit codes
- [ ] 4.2 Update `docs/grouping.md` and `README.md` with a safe way to restack one album
- [ ] 4.3 Dry-run the trial album with `--restack=all`; verify the owner has read the result before any `--apply`
- [ ] 4.4 Run `task`; verify every check passes
