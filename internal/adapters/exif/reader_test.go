package exif

import (
	"context"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

var _ ports.TagReader = (*Reader)(nil)

// The tests are also the program that reads a single file.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == ChildCommand {
		switch os.Getenv(childBehaviour) {
		case "killed":
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL) // as when the memory runs out
		case "stuck":
			time.Sleep(time.Minute)
		}
		if err := Child(context.Background(), os.Args[2], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

const childBehaviour = "TEST_CHILD"

func TestChildThatEndsEarly(t *testing.T) {
	path := editedDNG(t, 3<<20)
	reader := newReader(t)
	reader.timeout = 3 * time.Second
	for behaviour, want := range map[string]string{"killed": "killed", "stuck": "longer than"} {
		t.Setenv(childBehaviour, behaviour)
		start := time.Now()
		if _, err := reader.Read(t.Context(), path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v", behaviour, err)
		}
		if spent := time.Since(start); spent > 10*time.Second {
			t.Errorf("%s: the reader waited for %v", behaviour, spent)
		}
	}
	t.Setenv(childBehaviour, "")
	reader.timeout = time.Minute
	if got := read(t, reader, path); got["XMP-xmp:Rating"] != 3.0 {
		t.Errorf("rating = %v", got["XMP-xmp:Rating"])
	}
}

func newReader(t *testing.T) *Reader {
	t.Helper()
	reader := NewReader()
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
	})
	return reader
}

func testFile(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func write(t *testing.T, name string, text []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, text, 0o600); err != nil { //nolint:gosec // a temporary folder
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, reader *Reader, path string) map[string]any {
	t.Helper()
	tags, err := reader.Read(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tags.Reader, "ExifTool 1") {
		t.Errorf("reader = %q", tags.Reader)
	}
	var values map[string]any
	if err := json.Unmarshal(tags.JSON, &values); err != nil {
		t.Fatal(err)
	}
	return values
}

func TestReadImage(t *testing.T) {
	t.Parallel()
	got := read(t, newReader(t), testFile(t, "tagged.jpg"))
	for name, want := range map[string]any{
		"IFD0:Model": "DC-G9", "IFD0:Software": "DxO PureRAW 5", "XMP-xmp:Rating": 5.0,
		"ExifIFD:ExposureTime": 0.01, "ExifIFD:DateTimeOriginal": "2021:06:06 08:00:00",
	} {
		if got[name] != want {
			t.Errorf("%s = %v, want %v", name, got[name], want)
		}
	}
	if subjects, _ := got["XMP-dc:Subject"].([]any); len(subjects) != 2 {
		t.Errorf("subjects = %v", got["XMP-dc:Subject"])
	}
	for name := range got {
		// These depend on the place of the file or on the program, not on the content.
		if name == "SourceFile" || strings.HasPrefix(name, "System:") || name == "ExifTool:ExifToolVersion" {
			t.Errorf("%s = %v is stored", name, got[name])
		}
	}
}

func TestReadSidecar(t *testing.T) {
	t.Parallel()
	got := read(t, newReader(t), testFile(t, "sidecar.xmp"))
	if got["XMP-xmp:Rating"] != 4.0 || got["XMP-xmp:Label"] != "Red" {
		t.Errorf("tags = %v", got)
	}
}

func TestUnreadableFiles(t *testing.T) {
	t.Parallel()
	reader := newReader(t)
	image, err := os.ReadFile("testdata/tagged.jpg")
	if err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct{ path, want string }{
		"empty":          {write(t, "x.jpg", nil), "empty"},
		"text as raw":    {write(t, "x.dng", []byte("hello\n")), "not an image"},
		"broken sidecar": {write(t, "x.xmp", []byte("<x\n")), "not an image"},
		"noise":          {write(t, "x.rw2", []byte("\x01\x02\x03\x04\xff\xfe\xfd")), "format"},
		"does not exist": {filepath.Join(t.TempDir(), "x.jpg"), "not found"},
		"line break":     {write(t, "a\nb.jpg", image), "line break"},
		"relative":       {"testdata/tagged.jpg", "absolute"},
	} {
		if _, err := reader.Read(t.Context(), tt.path); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want it to contain %q", name, err, tt.want)
		}
	}
	// The interpreter must still answer for the right file.
	if got := read(t, reader, testFile(t, "sidecar.xmp")); got["XMP-xmp:Rating"] != 4.0 {
		t.Errorf("tags after the errors = %v", got)
	}
}

func TestUnusualNames(t *testing.T) {
	t.Parallel()
	reader := newReader(t)
	image, err := os.ReadFile("testdata/tagged.jpg")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"# a.jpg", "-b.jpg", "ü \"q\" $x %d.jpg", "写真.jpg", " c .jpg", "wrong.png"} {
		if got := read(t, reader, write(t, name, image)); got["IFD0:Model"] != "DC-G9" {
			t.Errorf("%q: tags = %v", name, got)
		}
	}
}

// editedDNG writes a TIFF file whose XMP data has about the given size.
func editedDNG(t *testing.T, size int) string {
	t.Helper()
	const start, end = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description rdf:about="" xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmlns:crs="http://ns.adobe.com/camera-raw-settings/1.0/" ` +
		`xmp:Rating="3" xmp:Label="`, `"/></rdf:RDF></x:xmpmeta>`
	data := start + strings.Repeat("0123456789abcdef", size/16) + end
	order := binary.LittleEndian
	file := order.AppendUint32([]byte("II*\x00"), 8)
	file = order.AppendUint16(file, 2)
	for _, field := range [][2]uint32{{256, 8}, {700, uint32(len(data))}} { //nolint:gosec // small numbers
		file = order.AppendUint16(file, uint16(field[0])) //nolint:gosec // small numbers
		if field[0] == 256 {
			file = order.AppendUint32(order.AppendUint32(order.AppendUint16(file, 4), 1), field[1]) // the width
			continue
		}
		file = order.AppendUint32(order.AppendUint32(order.AppendUint16(file, 1), field[1]), 8+2+2*12+4)
	}
	file = append(order.AppendUint32(file, 0), data...)
	return write(t, "x.dng", file)
}

func TestEditDataSize(t *testing.T) {
	t.Parallel()
	small, large := editedDNG(t, 1000), editedDNG(t, 3<<20)
	if n := editData(small); n < 1000 || n > 2000 {
		t.Errorf("small file: %d", n)
	}
	if n := editData(large); n < 3<<20 {
		t.Errorf("large file: %d", n)
	}
	if n := editData(write(t, "x.XMP", make([]byte, 5000))); n != 5000 {
		t.Errorf("sidecar: %d", n)
	}
	cut := write(t, "cut.dng", []byte("II*\x00\x08\x00\x00\x00\xff\xff"))
	for _, path := range []string{testFile(t, "tagged.jpg"), cut, write(t, "x", nil), "/none"} {
		if n := editData(path); n != 0 {
			t.Errorf("%s: %d, want 0", path, n)
		}
	}
}

func TestFileWithMuchEditData(t *testing.T) {
	t.Parallel()
	reader := newReader(t)
	path := editedDNG(t, 3<<20) // the answer is longer than a running interpreter can give
	got := read(t, reader, path)
	if label, _ := got["XMP-xmp:Label"].(string); got["XMP-xmp:Rating"] != 3.0 || len(label) != 3<<20 {
		t.Errorf("rating = %v, label with %d bytes", got["XMP-xmp:Rating"], len(label))
	}
	if reader.server != nil {
		t.Error("the file was read by the interpreter that is kept")
	}
	if got := read(t, reader, testFile(t, "sidecar.xmp")); got["XMP-xmp:Rating"] != 4.0 {
		t.Errorf("tags of the next file = %v", got)
	}
}

// sidecarWithLabel writes a sidecar with a label of the given size.
func sidecarWithLabel(t *testing.T, name string, size int) (path, label string) {
	t.Helper()
	text, err := os.ReadFile("testdata/sidecar.xmp")
	if err != nil {
		t.Fatal(err)
	}
	label = strings.Repeat("0123456789abcdef", size/16)
	return write(t, name, []byte(strings.Replace(string(text), `"Red"`, `"`+label+`"`, 1))), label
}

func TestLongAnswers(t *testing.T) {
	t.Parallel()
	for name, size := range map[string]int{
		"x.xmp": 3 << 20,
		"x.jpg": 3 << 19, // its name does not tell that it is a sidecar, so only the answer is too long
	} {
		reader := newReader(t)
		path, want := sidecarWithLabel(t, name, size)
		if label, _ := read(t, reader, path)["XMP-xmp:Label"].(string); label != want {
			t.Errorf("%s: label with %d bytes, want %d", name, len(label), len(want))
		}
		if started := reader.server != nil; started != (name == "x.jpg") {
			t.Errorf("%s: read by the interpreter that is kept: %v", name, started)
		}
	}
}

// TestCodeInTheWorkingFolder makes sure that a photo folder cannot bring its own Perl code.
func TestCodeInTheWorkingFolder(t *testing.T) {
	folder := t.TempDir()
	proof := filepath.Join(folder, "proof")
	code := `open(my $f, ">", "` + proof + `"); print $f "x"; close($f); 1;`
	if err := os.WriteFile(filepath.Join(folder, ".ExifTool_config"), []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	path := testFile(t, "tagged.jpg")
	t.Chdir(folder)
	read(t, newReader(t), path)
	if err := Child(t.Context(), path, io.Discard); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(proof); err == nil {
		t.Error("the code was run")
	}
}

func TestCancelledChild(t *testing.T) {
	t.Setenv(childBehaviour, "stuck")
	path := editedDNG(t, 3<<20)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	start := time.Now()
	if _, err := newReader(t).Read(ctx, path); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v", err)
	}
	if spent := time.Since(start); spent > 10*time.Second {
		t.Errorf("the reader waited for %v", spent)
	}
}

func TestFileThatTakesTooLong(t *testing.T) {
	t.Parallel()
	reader := newReader(t)
	reader.timeout = time.Nanosecond
	if _, err := reader.Read(t.Context(), testFile(t, "tagged.jpg")); err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Errorf("error = %v", err)
	}
	reader.timeout = time.Minute
	// The next answer must not be the late one of the first file.
	if got := read(t, reader, testFile(t, "sidecar.xmp")); got["XMP-xmp:Rating"] != 4.0 {
		t.Errorf("tags after the timeout = %v", got)
	}
}
