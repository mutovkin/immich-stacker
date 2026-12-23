# Tasks

In every task, write the test first and see it fail.

## 1. Assets and file kinds

- [x] 1.1 Parse shot names, albums, times and exposure in `internal/domain`; verify with table tests that include the Python root-directory and unmatched-name cases
- [x] 1.2 Classify file kinds and build assets from raw values; verify with a table test covering every kind and unknown exposure values

## 2. Grouping and covers

- [x] 2.1 Group versions within an album and report shots in several albums; verify the ported version, single-file and cross-album tests pass
- [x] 2.2 Join sequences and split repeated brackets; verify the ported burst, bracket, drift, long-exposure, clock, camera and missing-date tests pass
- [x] 2.3 Choose covers; verify the ported cover tests pass, plus new tests for equally near frames and equal modification dates

## 3. Planning

- [x] 3.1 Plan create, ok, cover-differs, recover, regroup and conflict; verify the ported planning tests pass
- [x] 3.2 Check test coverage of `internal/domain` with `task cover`; verify every scenario in the grouping, cover and planning specs has a test

## 4. Immich client

- [x] 4.1 Define the stack store and journal interfaces in `internal/ports`; verify `go build ./...` passes
- [x] 4.2 Read assets page by page and read stacks; verify against a local test server, including paging, filters and a malformed reply
- [x] 4.3 Create, update and delete stacks, refuse redirects and shorten server errors; verify the test server sees the right requests and the key never appears in an error

## 5. Apply, journal and undo

- [x] 5.1 Write and read the journal; verify that it never overwrites a file and reads a sample written by the Python version
- [x] 5.2 Apply a plan; verify the ported partial-failure test passes and nothing but stack requests is sent
- [x] 5.3 Undo a journal; verify the ported undo test passes, plus new tests for restored covers and stacks that are already gone

## 6. Command

- [x] 6.1 Print the report; verify against text captured from the Python version, with its counts as plain text
- [x] 6.2 Replace the command stub with the real options and exit codes; verify tests cover defaults, wrong usage, an empty key file and an empty scope
- [x] 6.3 Update `README.md` and `AGENTS.md` for the Go command and `internal/app`; verify every documented command runs as written
- [x] 6.4 Add `--log-format json` with `log/slog` and use it in the image; verify every line is valid JSON and failures have the level `ERROR`

## 7. Comparison with the Python version

- [x] 7.1 Build the simulated Immich server and library, including even-numbered brackets, conflicts and names with non-ASCII letters; verify the Python version runs against it
- [x] 7.2 Compare dry run, apply, second apply and undo of both versions, including each other's journals; verify the test passes locally and cannot skip in CI
- [x] 7.3 With the owner's address and key file, make a dry run of both versions on the trial album with `--show 100000`; verify `diff` finds no difference once the Python counts are plain text, and that the report shows 730 files, 141 stacks, all `ok`

## 8. Image

- [ ] 8.1 Build the Go binary in `Dockerfile` with a `golang` Alpine build stage and a distroless static final stage, both pinned by digest, keeping user 1000 and a writable `/state`, and update `.dockerignore`; verify CI builds the image on a pull request
- [ ] 8.2 Run the built image in CI before it is published: `--version`, and an `--apply` against the simulated server with a new `/state` volume; verify a journal is written as user 1000 and the job fails if either command fails
- [x] 8.3 Update the status section of `README.md`; verify it no longer says the image runs Python
- [x] 8.4 Add `.github/dependabot.yml` with weekly checks for `docker`, `github-actions` and `gomod`; verify the file parses and names all three

## 9. Remove Python

Start only when groups 1 to 8 are done.

- [ ] 9.1 Store the agreed reports, requests and journal in `testdata/` and turn the comparison into a test against them; verify it passes without `python3` on the path
- [ ] 9.2 Delete `immich-stack.py` and `test-immich-stack.py`, the Python CI job and `Taskfile.yml` step, and the Python entries in `.gitignore`, `.dockerignore`, `.cspell.json` and `.cspell/project.txt`; verify `task` and CI pass
- [ ] 9.3 Move the grouping rules and known limits from the script's docstring into `README.md` or `docs/`; verify nothing from the docstring is lost
- [ ] 9.4 Rewrite `README.md`, `AGENTS.md`, `openspec/config.yaml`, `docs/adr/0001-port-to-go.md` and code comments for a tool written in Go; verify a search for `python`, `immich-stack.py`, `.pyc` and `pycache` finds nothing outside this change folder

## 10. Final check

- [ ] 10.1 Run `task`; verify every check passes

## Workflow follow-up

- After the merge, check that GitHub shows all three Dependabot checks without an error.
- Archive this change, which merges its specs into `openspec/specs/`. Then delete the archived folder, and check that a search of the whole repository for Python finds nothing.
