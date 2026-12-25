# Tasks

## 1. Safe repetition

- [x] 1.1 Find out how Immich shows metadata that it has not read yet, during a library scan; record
      it in `docs/tag-findings.md`
- [x] 1.2 Leave out shots with such files; verify a bracket whose frames become ready one after the
      other
- [x] 1.3 Leave out stacks that are gone; verify all three scenarios, and that `run` still makes
      them
- [x] 1.4 Lock the journal folder; verify with two processes, also after one was killed

## 2. Service

- [x] 2.1 Add the settings `service.interval`, `service.complete-interval` and `service.timeout`;
      verify all sources, the limits and the example file
- [x] 2.2 Repeat runs; verify the interval, a long run, growing pauses after failures and the
      timeout with a simulated clock
- [x] 2.3 End a run early if there is nothing new; verify every scenario, that no photo and no list
      of assets is read, and measure it with the test library
- [x] 2.4 Stop in order; verify that the journal of a run that was stopped can be undone
- [x] 2.5 Write the status file and add `healthcheck`; verify every row of the table in the design
- [x] 2.6 Shorten the log; verify the number of lines of a run with nothing to do and of one with
      500 failures

## 3. Container and documents

- [x] 3.1 Add the `HEALTHCHECK`; verify in the image build that a container without a service
      becomes unhealthy
- [x] 3.2 Describe the service in `README.md`: a compose example, the journals of earlier runs,
      updates and the way back
- [ ] 3.3 Let the service run for a week against the test library; verify its log, its health and
      that no stack was made twice
- [ ] 3.4 Run `task`; verify every check passes
