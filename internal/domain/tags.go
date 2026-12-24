package domain

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
)

// TagChange is a tag that differs between two versions of a file. The values are JSON; an
// empty one means that the version does not have the tag.
type TagChange struct {
	Name     string
	Old, New string
}

// DiffTags returns the tags that differ between two JSON objects, in order of name.
func DiffTags(before, after jsontext.Value) ([]TagChange, error) {
	old, err := tagValues(before)
	if err != nil {
		return nil, err
	}
	values, err := tagValues(after)
	if err != nil {
		return nil, err
	}
	names := maps.Clone(old)
	maps.Copy(names, values)
	var changes []TagChange
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if old[name] != values[name] {
			changes = append(changes, TagChange{Name: name, Old: old[name], New: values[name]})
		}
	}
	return changes, nil
}

func tagValues(tags jsontext.Value) (map[string]string, error) {
	var raw map[string]jsontext.Value
	if err := json.Unmarshal(tags, &raw); err != nil {
		return nil, fmt.Errorf("read tags: %w", err)
	}
	values := make(map[string]string, len(raw))
	for name, value := range raw {
		if err := value.Compact(); err != nil {
			return nil, fmt.Errorf("read tag %s: %w", name, err)
		}
		values[name] = string(value)
	}
	return values, nil
}
