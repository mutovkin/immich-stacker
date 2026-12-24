# Tasks

## 1. Rules

- [x] 1.1 Find the photos of each album from the plan; verify exports, camera JPEGs, covers that the
      owner chose, merged files with and without a stack, found panoramas and stacks left alone

## 2. Immich and journal

- [x] 2.1 List, create, fill and clear albums in the client; verify against the simulated server,
      with photos that are refused and with lost answers
- [x] 2.2 Remember in the history what the journals say about albums; verify unknown outcomes and
      undos

## 3. Run and undo

- [x] 3.1 Plan and report the changes; verify that a dry run changes nothing, and both kinds of
      output
- [x] 3.2 Apply them after the stacks; verify a changed cover, a photo that the owner took out, a
      renamed album, two albums of one name and a failed stack
- [x] 3.3 Reverse them with `undo`; verify it after every way a run can end, and the undo of an undo

## 4. Settings and documents

- [x] 4.1 Add the three settings; verify all sources
- [x] 4.2 Describe the albums and the permissions in `README.md`, `docs/albums.md` and
      `config.example.yaml`; record the decision in `docs/adr/`
- [ ] 4.3 Dry-run the test library, look at the photos of each album, then apply; verify that a
      second run has nothing to do
- [ ] 4.4 Run `task`; verify every check passes
