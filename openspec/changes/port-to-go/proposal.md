# Proposal

## Why

The tool is about to grow a scheduled mode, configurable file naming and metadata read
from the original files. Building those on a 519-line Python script and then porting it
would mean writing them twice, so the port comes first (`docs/adr/0001-port-to-go.md`).

## What Changes

- The Go command does everything `immich-stack.py` does: grouping, cover choice,
  planning, dry run, `--apply` with a journal, `--undo` and `--fix-covers`.
- It takes the same options with the same defaults, reports the same plan and returns
  the same exit codes. It can undo journals written by the Python version.
- The 24 Python tests are ported, and an automated test runs both versions against the
  same simulated Immich server and compares them.
- The container image switches to the Go binary after both versions print the same plan
  for the trial album. The new image has only the binary on a distroless base.
- Dependabot opens pull requests for new versions of the base images, the GitHub Actions
  and any Go modules.

- When both versions match, every trace of Python leaves the repository: the script, its
  tests, the CI and build steps, and all mentions in documents, specs and comments.

Four deliberate differences:

- Shortened option names such as `--path` for `--path-prefix` are rejected.
- The command does not follow HTTP redirects, so the API key goes only to the host given
  in `--url`.
- An unreadable key file or a malformed server reply gives a one-line error instead of a
  Python traceback. The exit code stays 1.
- Counts in the report are plain text (`create: 3, ok: 138`) instead of printed Python
  dictionaries.

### Out of scope

- Scheduled mode, configurable naming, reading original files, and XMP metadata.
- Any change to the grouping rules, including their known gaps.
- Rewriting the Git history. Earlier commits still contain the Python version.
- Running `--apply` on the live library.

### Effect on existing stacks

None. Stacks made by the Python version are recognised as they are, so a dry run on the
trial album must report every one of them as `ok`.

## Capabilities

### New Capabilities

- `shot-grouping`: which files belong to one stack
- `cover-selection`: which file of a stack is its cover
- `stack-planning`: how intended stacks compare with the ones Immich already has
- `stack-changes`: applying a plan, journalling it and undoing it
- `command-line`: options, scope, API access, report and exit codes

### Modified Capabilities

None. There are no specs yet; these five record the behaviour of the Python version.

## Impact

- **Code:** new packages under `internal/`; `cmd/immich-stacker` becomes the real command.
- **Image:** `Dockerfile` and `.dockerignore` build the Go binary. The user, the `/state`
  volume and the arguments stay the same.
- **CI:** the Go job runs the comparison test until the script is removed. The Python job
  goes away with it.
- **Removed:** `immich-stack.py` and `test-immich-stack.py`.
- **Updates:** a new `.github/dependabot.yml`.
- **Docs:** `README.md` and `AGENTS.md`.
- **Dependencies:** none beyond the Go standard library.
