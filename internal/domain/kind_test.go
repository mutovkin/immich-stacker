package domain

import (
	"strings"
	"testing"
)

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

// TestImmichFormats has the image formats of Immich 4.0.0, from server/src/utils/mime-types.ts.
func TestImmichFormats(t *testing.T) {
	t.Parallel()
	for ext := range strings.FieldsSeq(`3fr ari arw cap cin cr2 cr3 crw dcr dng erf fff iiq k25 kdc mrw nef nrw orf ori
		pef psd raf raw rw2 rwl sr2 srf srw x3f avif bmp gif jfif jpeg jpg png webp heic heif hif insp jp2 jpe jxl mpo
		svg tif tiff`) {
		if !HasTags("x." + ext) {
			t.Errorf("a scan skips .%s", ext)
		}
	}
}
