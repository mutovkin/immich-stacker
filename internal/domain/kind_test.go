package domain

import "testing"

func TestHasTags(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"x.RW2": true, "x.cr2": true, "x.dng": true, "x.JXL": true, "x.jpeg": true, "x.tif": true, "x.xmp": true,
		"x.rw2.xmp": true, "x.mp4": false, "x.txt": false, "x": false, "x.acr": false,
	} {
		if got := HasTags(name); got != want {
			t.Errorf("HasTags(%q) = %v, want %v", name, got, want)
		}
	}
}
