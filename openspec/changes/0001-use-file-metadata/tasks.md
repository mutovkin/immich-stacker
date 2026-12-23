# Tasks

Each group is one pull request and leaves the tool working.

## 1. Configuration and commands

- [x] 1.1 Add the settings type and its loading with viper; verify tests cover the order of sources, unknown keys, invalid values and `apply` in the file
- [x] 1.2 Move to cobra commands `run` and `undo`; verify the stored results in `testdata/` do not change except for how the command is called
- [x] 1.3 Update the image entry point, the CI trial run and `README.md`, and add an example config file; verify a test loads the example

## 2. Database

- [x] 2.1 Add the first goose migration, `sqlc` configuration and `task generate`; verify CI fails when generated code is out of date
- [x] 2.2 Implement the store with pgx; verify against a PostgreSQL service in CI, which must not skip, and that two starts at once migrate once
- [x] 2.3 Keep earlier tags and show the difference between two; verify with a changed rating and a touched file

## 3. Scan

- [x] 3.1 Read tags with go-exiftool-wasm; verify the output equals that of ExifTool for files of every camera and program in the survey, and keep small files without private data as tests
- [x] 3.2 Walk the folder, detect new, changed and missing files, and pair sidecars; verify nothing is read twice and nothing is written to the photo folder
- [x] 3.3 Add `scan`, `--verify`, workers and progress; verify an interrupted scan continues and a damaged file does not stop it
- [ ] 3.4 Measure a scan of one large album from the network share; record files per second in `docs/`

## 4. Grouping

- [ ] 4.1 Add configurable name patterns and names without a counter; verify every scenario and that the trial album does not change
- [ ] 4.2 Build brackets and bursts from camera tags; verify every scenario, and that all complete brackets of the survey are found
- [ ] 4.3 Add `grouping.quick-shot-pause`; verify every scenario and a pause of exactly the limit
- [ ] 4.4 Group merged panoramas; compare with stacks made in Lightroom, and switch it off by default if fewer than 95 % match

## 5. Covers and conversions

- [ ] 5.1 Recognise kinds by tag and prefer newer PureRAW versions; verify every scenario
- [ ] 5.2 Add ratings, rejected files and `cover.prefer`; verify every scenario
- [ ] 5.3 Add `outdated`; verify its scenario and the text and JSON output

## 6. Finish

- [ ] 6.1 Add the new cases to the simulated library and update `docs/grouping.md`; verify `testdata/` changes only where intended
- [ ] 6.2 Compare a dry run of the trial album with the one before; verify the owner has read every difference
- [ ] 6.3 Run `task`; verify every check passes
