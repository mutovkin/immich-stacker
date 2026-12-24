package app

import (
	"encoding/json/jsontext"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

// converted holds one shot converted with version 3, and one converted with 3 and 6.
func converted() *fakeStore {
	version := func(name string) map[string]jsontext.Value {
		return map[string]jsontext.Value{"IFD0:Software": jsontext.Value(`"DxO PureRAW ` + name + `"`)}
	}
	store := &fakeStore{files: map[string]ports.File{}, tags: map[string]map[string]jsontext.Value{
		"2021/A/" + shotA + ".rw2":      {},
		"2021/A/" + shotA + "-DxO.dng":  version("3"),
		"2021/A/" + shotB + ".rw2":      {},
		"2021/A/" + shotB + "-DxO.dng":  version("3"),
		"2021/A/" + shotB + "-DxO6.dng": version("6"),
		"2021/B/scan-P1-DxO.dng":        version("5"),
	}}
	for path := range store.tags {
		store.files[path] = ports.File{Path: path}
	}
	return store
}

func TestOutdatedReport(t *testing.T) {
	t.Parallel()
	const first, second = "2021/A/" + shotA, "2021/B/scan-P1-DxO.dng"
	var out strings.Builder
	list := Lister{Store: converted(), Report: NewTextReporter(&out, io.Discard)}
	if err := list.Outdated(t.Context(), "2021/", 6); err != nil {
		t.Fatal(err)
	}
	want := "PureRAW 3  " + first + ".rw2\n" +
		"PureRAW 5  no RAW file for " + second + "\n" +
		"older than PureRAW 6  2\n"
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}

	out.Reset()
	list.Report = NewLogReporter(slog.New(slog.NewJSONHandler(&out, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, field slog.Attr) slog.Attr {
			if field.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return field
		},
	})))
	if err := list.Outdated(t.Context(), "2021/", 6); err != nil {
		t.Fatal(err)
	}
	want = `{"level":"INFO","msg":"outdated conversion","version":3,"raw":"` + first + `.rw2","file":"` + first + `-DxO.dng"}` + "\n" +
		`{"level":"INFO","msg":"outdated conversion","version":5,"raw":"","file":"` + second + `"}` + "\n" +
		`{"level":"INFO","msg":"outdated conversions listed","older_than":6,"count":2}` + "\n"
	if out.String() != want {
		t.Errorf("events:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestOutdatedWithoutTags(t *testing.T) {
	t.Parallel()
	list := Lister{Store: converted(), Report: NewTextReporter(io.Discard, io.Discard)}
	if err := list.Outdated(t.Context(), "2099/", 6); err == nil || !strings.Contains(err.Error(), "scan") {
		t.Errorf("err = %v, want a hint to scan first", err)
	}
	list.Store = &fakeStore{tagsErr: errBoom}
	if err := list.Outdated(t.Context(), "", 6); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want %v", err, errBoom)
	}
}
