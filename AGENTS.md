# Working on immich-stacker

Groups the files of one photo shot into Immich stacks. `README.md` covers usage,
`docs/grouping.md` and `docs/albums.md` the rules, `docs/service.md` the service, `docs/tag-findings.md` what cameras and programs
write into photos, `docs/adr/` the decisions, `openspec/` the specifications. Add new findings about
tags to `docs/tag-findings.md`.

## Rules

- Change only stacks and the albums named in the settings. Never delete, move or edit a photo.
- Runs are dry unless `--apply` is given. Every `--apply` writes a journal, and the `undo`
  command must keep working.
- Prefer grouping too little: a stack that is too small heals on the next run, one that
  is too large does not.
- Dry-run any new scope before applying it.
- Never print the API key or accept it on the command line; it is read from a file.
- This repository is public. Use `immich.example.com` in examples, never real hosts,
  addresses or keys.

## Proposals

- Name a change `NNNN-short-name`, such as `0001-use-file-metadata`. The number is the order
  of implementation: take the lowest open one first.
- A new proposal gets the next number after the highest one used, including archived ones.
  Never use a number twice. If the order changes, renumber only proposals not yet started.

## Code

- `internal/domain` holds the grouping rules and imports nothing from the other
  packages; `internal/ports` holds the interfaces to the outside; `internal/adapters`
  holds the Immich API client, the settings, the journal and the database; `internal/app` carries out a run.
- `internal/immichtest` simulates an Immich server. Add a case to its library for every
  new rule, in `Tagged` if the rule needs tags of the photo files.
- `cmd/immich-stacker/testdata/` holds the expected results of whole runs. After a
  deliberate change, run `go test ./cmd/immich-stacker -update` and review the difference.
- After a change of `queries.sql` or a new migration in `internal/adapters/postgres`, run
  `task generate`. Never edit a migration that has been released. Every new one needs a test that
  upgrades a database filled by the version before it.
- Write the test first. Prefer the standard library.
- Pin GitHub Actions by commit SHA.
- Run `task` before committing. Add unknown but correct words to `.cspell/project.txt`.
