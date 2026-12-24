package app

import (
	"encoding/json/v2"
	"log/slog"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// logged runs the action with a JSON log and returns its events without time and duration.
func logged(t *testing.T, lib *library, action func(Service) error) (events []string, err error) {
	t.Helper()
	var out strings.Builder
	report := NewLogReporter(slog.New(slog.NewJSONHandler(&out, nil)))
	err = action(Service{Assets: lib, Stacks: lib, Journals: &memory{}, Report: report})
	for line := range strings.Lines(out.String()) {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("%q is not JSON: %v", line, err)
		}
		if event["time"] == nil {
			t.Errorf("no time in %s", line)
		}
		delete(event, "time")
		delete(event, "duration_ms")
		text, err := json.Marshal(event, json.Deterministic(true))
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, string(text))
	}
	return events, err
}

func wantEvents(t *testing.T, got []string, want ...string) {
	t.Helper()
	if g, w := strings.Join(got, "\n"), strings.Join(want, "\n"); g != w {
		t.Errorf("events:\n%s\nwant:\n%s", g, w)
	}
}

func TestLogOfRuns(t *testing.T) {
	t.Parallel()
	const planned = `{"assets":7,"level":"INFO","msg":"plan ready","plan":{"create":1,"recover":1,"regroup":1},` +
		`"shots_in_several_albums":0,"singles":0,"stacked_assets":7,"stacks":3,"unmatched":0}`
	tests := []struct {
		name    string
		failOn  int
		options Options
		want    []string
	}{
		{"dry run", 0, Options{FixCovers: true}, []string{
			`{"apply":false,"level":"INFO","library_id":"","msg":"run started","path_prefix":""}`,
			planned,
			`{"level":"INFO","msg":"dry run finished"}`,
		}},
		{"apply", 0, Options{FixCovers: true, Apply: true}, []string{
			`{"apply":true,"level":"INFO","library_id":"","msg":"run started","path_prefix":""}`,
			planned,
			`{"changes":{"create":1,"recover":1,"regroup":1},"failed":0,"journal":"journal.jsonl","level":"INFO","msg":"changes applied"}`,
		}},
		{"failed change", 1, Options{FixCovers: true, Apply: true}, []string{
			`{"apply":true,"level":"INFO","library_id":"","msg":"run started","path_prefix":""}`,
			planned,
			`{"action":"create","cover":"` + shotA + `.jxl","error":"boom","level":"ERROR","msg":"change failed"}`,
			`{"changes":{"recover":1,"regroup":1},"failed":1,"journal":"journal.jsonl","level":"ERROR","msg":"changes applied"}`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lib := sample()
			lib.failOn = tt.failOn
			tt.options.Root, tt.options.Rules.Gap = "/mnt/photos", 2
			got, err := logged(t, lib, func(s Service) error { return s.Run(t.Context(), tt.options) })
			if (err != nil) != (tt.failOn > 0) {
				t.Errorf("err = %v", err)
			}
			wantEvents(t, got, tt.want...)
		})
	}
}

func TestLogNamesConflictsUpToTheLimit(t *testing.T) {
	t.Parallel()
	for show, want := range map[int]int{0: 0, 1: 1, 8: 2} {
		lib := sample()
		for i := range lib.stacks {
			lib.stacks[i].Assets = append(lib.stacks[i].Assets, "foreign")
		}
		got, err := logged(t, lib, func(s Service) error {
			return s.Run(t.Context(), Options{Root: "/mnt/photos", Rules: domain.Rules{Gap: 2}, Show: show})
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(strings.Join(got, "\n"), `"level":"WARN","msg":"stack left alone"`); n != want {
			t.Errorf("show %d: %d conflicts, want %d", show, n, want)
		}
	}
}

func TestLogOfUndo(t *testing.T) {
	t.Parallel()
	lib := &library{stacks: []domain.Stack{{ID: "new1"}}}
	got, err := logged(t, lib, func(s Service) error {
		return s.Undo(t.Context(), []ports.Entry{{Action: "create", Created: "new1"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	wantEvents(t, got, `{"changes":{"stack_removed":1},"failed":0,"journal":"journal.jsonl","level":"INFO","msg":"undo finished"}`)
}
