package domain

import (
	"math"
	"testing"
	"time"
)

func TestParseShot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want Shot
		ok   bool
	}{
		{"20210906-155821-P1220530.rw2", Shot{"20210906", "155821", "P", 1220530}, true},
		{"20210906-120000-P1000001-DxO_DeepPRIME XD2s_XD.dng", Shot{"20210906", "120000", "P", 1000001}, true},
		{"20210906-120000-IMG_1234.cr2", Shot{"20210906", "120000", "IMG_", 1234}, true},
		{"20210906-120000-0042.jpg", Shot{"20210906", "120000", "", 42}, true},
		{"20210906-120000-P12.rw2", Shot{}, false},
		{"19991011-122330.jpg", Shot{}, false},
		{"DSCF1799.jpg", Shot{}, false},
		{"20210906-120000-P99999999999999999999999.rw2", Shot{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ParseShot(tt.name)
			if got != tt.want || ok != tt.ok {
				t.Errorf("ParseShot = %v, %v, want %v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestKindOf(t *testing.T) {
	t.Parallel()
	tests := map[string]Kind{
		"a_final.jxl":            KindFinal,
		"a-Final.JPG":            KindFinal,
		"a-finalist.jpg":         KindExport,
		"a.jxl":                  KindExport,
		"a.jpeg":                 KindExport,
		"a.heic":                 KindExport,
		"a.tiff":                 KindExport,
		"a.png":                  KindExport,
		"a-HDR.dng":              KindMerged,
		"a-pano-2.dng":           KindMerged,
		"a-DxO_DeepPRIME.dng":    KindDxO,
		"a-DxO_HDR.dng":          KindDxO,
		"a.dng":                  KindDNG,
		"a.RW2":                  KindRaw,
		"a.cr3":                  KindRaw,
		"a.webp":                 KindOther,
		"no extension":           KindOther,
		"a_final.dng":            KindDNG,
		"20210906-120000-P1.nef": KindRaw,
	}
	for name, want := range tests {
		if got := kindOf(name); got != want {
			t.Errorf("kindOf(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestAlbumOf(t *testing.T) {
	t.Parallel()
	tests := []struct{ path, root, want string }{
		{"/mnt/photos/2021/X/DxO/f.jpg", "/mnt/photos", "2021/X"},
		{"/mnt/photos/2021/X/f.jpg", "/mnt/photos/", "2021/X"},
		{"/mnt/photos2/2021/X/f.jpg", "/mnt/photos", "mnt/photos2"},
		{"/mnt/photos/f.jpg", "/mnt/photos", ""},
	}
	for _, tt := range tests {
		if got := albumOf(tt.path, tt.root); got != tt.want {
			t.Errorf("albumOf(%q, %q) = %q, want %q", tt.path, tt.root, got, tt.want)
		}
	}
}

func TestParseTime(t *testing.T) {
	t.Parallel()
	noon := time.Date(2021, 9, 6, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		value string
		want  time.Time
	}{
		{"2021-09-06T12:00:00Z", noon},
		{"2021-09-06T12:00:00.000+00:00", noon},
		{"2021-09-06T14:00:00+02:00", noon},
		{"2021-09-06T12:00:00", noon},
		{"2021-09-06 12:00:00", noon},
		{"2021-09-06T12:00:00.1234567Z", noon.Add(123456 * time.Microsecond)},
		{"", time.Time{}},
		{"yesterday", time.Time{}},
	}
	for _, tt := range tests {
		if got := parseTime(tt.value); !got.Equal(tt.want) {
			t.Errorf("parseTime(%q) = %v, want %v", tt.value, got, tt.want)
		}
	}
}

func TestExposure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		src         Source
		wantSeconds float64
		wantEV      EV
	}{
		{"fraction", Source{ExposureTime: "1/100", FNumber: 1, ISO: 100}, 0.01, EV{math.Log2(100), true}},
		{"number", Source{ExposureTime: "8", FNumber: 1, ISO: 100}, 8, EV{-3, true}},
		{"iso raises brightness", Source{ExposureTime: "1", FNumber: 1, ISO: 200}, 1, EV{-1, true}},
		{"no shutter", Source{FNumber: 1, ISO: 100}, 0, EV{}},
		{"bad shutter", Source{ExposureTime: "fast", FNumber: 1, ISO: 100}, 0, EV{}},
		{"division by zero", Source{ExposureTime: "1/0", FNumber: 1, ISO: 100}, 0, EV{}},
		{"no aperture", Source{ExposureTime: "1/2", ISO: 100}, 0.5, EV{}},
		{"no iso", Source{ExposureTime: "1/2", FNumber: 4}, 0.5, EV{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a := NewAsset(tt.src, testRoot)
			if a.Exposure != tt.wantSeconds {
				t.Errorf("Exposure = %v, want %v", a.Exposure, tt.wantSeconds)
			}
			if a.EV.Known != tt.wantEV.Known || math.Abs(a.EV.Value-tt.wantEV.Value) > 1e-9 {
				t.Errorf("EV = %v, want %v", a.EV, tt.wantEV)
			}
		})
	}
}

func TestNewAsset(t *testing.T) {
	t.Parallel()
	t.Run("file name falls back to the path", func(t *testing.T) {
		t.Parallel()
		a := NewAsset(Source{Path: "/mnt/photos/2021/X/20210906-120000-P1000001.rw2"}, testRoot)
		if a.Name != "20210906-120000-P1000001.rw2" || !a.HasShot || a.Kind != KindRaw {
			t.Errorf("asset = %+v", a)
		}
	})
	t.Run("a file date is not a capture date", func(t *testing.T) {
		t.Parallel()
		a := photo{name: "a.jpg", noCapture: true, fileSec: 3}.asset()
		if a.HasCaptureDate || a.Taken.IsZero() {
			t.Errorf("HasCaptureDate = %v, Taken = %v", a.HasCaptureDate, a.Taken)
		}
	})
}
