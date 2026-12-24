package domain

import (
	"encoding/json/jsontext"
	"slices"
	"testing"
)

func TestDiffTags(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		before, after string
		want          []TagChange
	}{
		"same":            {`{"A": 1, "B": ["x"]}`, `{"B":["x"],"A":1}`, nil},
		"changed":         {`{"A": 1}`, `{"A": 2}`, []TagChange{{"A", "1", "2"}}},
		"text and number": {`{"A": 1}`, `{"A": "1"}`, []TagChange{{"A", "1", `"1"`}}},
		"long numbers":    {`{"A": 12345678901234567890}`, `{"A": 12345678901234567891}`, []TagChange{{"A", "12345678901234567890", "12345678901234567891"}}},
		"added, removed":  {`{"B": 1}`, `{"A": null}`, []TagChange{{"A", "", "null"}, {"B", "1", ""}}},
	} {
		got, err := DiffTags(jsontext.Value(tt.before), jsontext.Value(tt.after))
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("%s: changes = %v, %v, want %v", name, got, err, tt.want)
		}
	}
	if _, err := DiffTags(jsontext.Value(`{`), jsontext.Value(`{}`)); err == nil {
		t.Error("no error for tags that are not JSON")
	}
}
