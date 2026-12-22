# Tasks

In every task, write the test first and see it fail.

## 1. Assets and file kinds

- [ ] 1.1 Parse shot names, albums, times and exposure in `internal/domain`; verify with table tests that include the Python root-directory and unmatched-name cases
- [ ] 1.2 Classify file kinds and build assets from raw values; verify with a table test covering every kind and unknown exposure values

## 2. Grouping and covers

- [ ] 2.1 Group versions within an album and report shots in several albums; verify the ported Python version, single-file and cross-album tests pass
- [ ] 2.2 Join sequences and split repeated brackets; verify the ported burst, bracket, drift, long-exposure, clock, camera and missing-date tests pass
- [ ] 2.3 Choose covers; verify the ported cover tests pass, plus new tests for equally near frames and equal modification dates

## 3. Planning

- [ ] 3.1 Plan create, ok, cover-differs, recover, regroup and conflict; verify the ported planning tests pass
- [ ] 3.2 Check test coverage of `internal/domain` with `task cover`; verify every scenario in the grouping, cover and planning specs has a test

## 4. Immich client

- [ ] 4.1 Define the stack store and journal interfaces in `internal/ports`; verify `go build ./...` passes
- [ ] 4.2 Read assets page by page and read stacks; verify against a local test server, including paging, filters and a malformed reply
- [ ] 4.3 Create, update and delete stacks, refuse redirects and shorten server errors; verify the test server sees the right requests and the key never appears in an error

## 5. Apply, journal and undo

- [ ] 5.1 Write and read the journal; verify that it never overwrites a file and reads a sample written by the Python version
- [ ] 5.2 Apply a plan; verify the ported partial-failure test passes and nothing but stack requests is sent
- [ ] 5.3 Undo a journal; verify the ported undo test passes, plus new tests for restored covers and stacks that are already gone

## 6. Command

- [ ] 6.1 Print the report; verify against text captured from the Python version
- [ ] 6.2 Replace the command stub with the real options and exit codes; verify tests cover defaults, wrong usage, an empty key file and an empty scope
- [ ] 6.3 Update `README.md` and `AGENTS.md` for the Go command and `internal/app`; verify every documented command runs as written

## 7. Comparison with the Python version

- [ ] 7.1 Build the simulated Immich server and library, including even-numbered brackets, conflicts and names with non-ASCII letters; verify the Python version runs against it
- [ ] 7.2 Compare dry run, apply, second apply and undo of both versions, including each other's journals; verify the test passes locally and cannot skip in CI
- [ ] 7.3 With the owner's address and key file, make a dry run of both versions on the trial album with `--show 100000`; verify `diff` finds no difference and the report shows 730 files, 141 stacks, all `ok`

## 8. Image

- [ ] 8.1 Build the Go binary in `Dockerfile` with a `golang` Alpine build stage and a distroless static final stage, both pinned by digest, keeping user 1000 and a writable `/state`, and update `.dockerignore`; verify CI builds the image on a pull request
- [ ] 8.2 Run the built image in CI before it is published: `--version`, and an `--apply` against the simulated server with a new `/state` volume; verify a journal is written as user 1000 and the job fails if either command fails
- [ ] 8.3 Update the status section of `README.md`; verify it no longer says the image runs Python
- [ ] 8.4 Add `.github/dependabot.yml` with weekly checks for `docker`, `github-actions` and `gomod`; verify the file parses and names all three

## 9. Final check

- [ ] 9.1 Run `task`; verify every check passes

## Workflow follow-up

- After the merge, check that GitHub shows all three Dependabot checks without an error.
- Archive this change after it is merged.
- Remove `immich-stack.py` and its tests in a later change, after the first real `--apply` with the Go version. The comparison test goes with them.
