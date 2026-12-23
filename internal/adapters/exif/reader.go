// Package exif reads the tags of photo files with an ExifTool that is part of the program.
package exif

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	exiftool "github.com/lbe/go-exiftool-wasm"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

// arguments select all tags with their exact group and as plain numbers. The group System has
// what depends on the place of the file, such as its name and permissions. ExifTool leaves out
// embedded images unless it is asked for them.
var arguments = []string{
	"-json", "-G1", "-a", "-struct", "-n", "-api", "LargeFileSupport=1", "--System:all",
}

// noConfig is an empty module inside the program. Without it, ExifTool runs the Perl code of a
// file .ExifTool_config in the working folder.
const noConfig = "/zeroperl/lib/5.16.3/strict.pm"

var setConfig = sync.OnceFunc(func() { exiftool.Config = noConfig })

const (
	defaultTimeout = 2 * time.Minute

	sourceTag  = "SourceFile"
	versionTag = "ExifTool:ExifToolVersion"
	errorTag   = "ExifTool:Error"
	typeTag    = "File:MIMEType"
)

// otherTypes are the types of sidecars and of Photoshop files.
var otherTypes = map[string]bool{"application/rdf+xml": true, "application/vnd.adobe.photoshop": true}

// Reader reads one file at a time. It keeps an interpreter with about 50 MB of memory.
type Reader struct {
	server  *exiftool.Server
	timeout time.Duration
}

// NewReader returns a reader. It starts the interpreter with the first file. The working folder
// of the program should be a safe one, because Perl looks there for modules it does not have.
func NewReader() *Reader {
	setConfig()
	return &Reader{timeout: defaultTimeout}
}

// Read returns all tags of a file. The path must be absolute.
func (r *Reader) Read(ctx context.Context, path string) (ports.Tags, error) {
	switch {
	case !filepath.IsAbs(path):
		return ports.Tags{}, errors.New("the path is not absolute") // could be taken for an option
	case strings.ContainsAny(path, "\r\n"):
		return ports.Tags{}, errors.New("the name holds a line break") // ExifTool would see two files
	}
	var output []byte
	var err error
	if editData(path) > largeEditData {
		output, err = r.commandAlone(ctx, path)
	} else if output, err = r.command(ctx, path); errors.Is(err, bufio.ErrTooLong) {
		output, err = r.commandAlone(ctx, path)
	}
	if err != nil {
		return ports.Tags{}, err
	}
	return parse(output)
}

// Close stops the interpreter.
func (r *Reader) Close() error {
	if r.server == nil {
		return nil
	}
	server := r.server
	r.server = nil
	return server.Shutdown()
}

// command runs ExifTool. A file on which it gets stuck costs the interpreter, not the scan.
func (r *Reader) command(ctx context.Context, path string) ([]byte, error) {
	if r.server == nil {
		server, err := exiftool.NewServer(arguments...)
		if err != nil {
			return nil, fmt.Errorf("start ExifTool: %w", err)
		}
		r.server = server
	}
	type answer struct {
		output []byte
		err    error
	}
	server, answers := r.server, make(chan answer, 1)
	go func() {
		output, err := server.Command(path)
		answers <- answer{output, err}
	}()
	timeout := time.NewTimer(r.timeout)
	defer timeout.Stop()
	select {
	case a := <-answers:
		return a.output, a.err
	case <-ctx.Done():
		r.server = nil
		return nil, ctx.Err()
	case <-timeout.C:
		// The library offers no safe way to stop a busy interpreter, so it is left behind.
		r.server = nil
		return nil, r.tooLong()
	}
}

// largeEditData is the size from which a file gets a process of its own. Lightroom stores the
// pixels of its generative tools in the XMP data of a DNG, up to 48 MB in one that was seen.
// The interpreter then needs about 40 times as much memory and does not give it back. If the
// system ends that process for using too much, only this file fails and not the scan.
const largeEditData = 2 << 20

// ChildCommand is the first argument of the process that reads a single file. The program
// must call Child when it gets this argument.
const ChildCommand = "read-tags"

// Child reads one file and writes the answer of ExifTool. It ends the process if that takes too
// long, because the scan that started it may be gone.
func Child(ctx context.Context, path string, out io.Writer) error {
	setConfig()
	limit := time.AfterFunc(defaultTimeout+10*time.Second, func() { os.Exit(1) })
	defer limit.Stop()
	output, err := exiftool.CommandContext(ctx, nil, append(slices.Clone(arguments), path)...)
	if err != nil && len(output) == 0 {
		return err
	}
	_, err = out.Write(output) // it describes the problem of the file, if there is one
	return err
}

// alone allows one such process at a time.
var alone = make(chan struct{}, 1)

func (r *Reader) commandAlone(ctx context.Context, path string) ([]byte, error) {
	select {
	case alone <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-alone }()
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	limited, cancel := context.WithTimeoutCause(ctx, r.timeout, r.tooLong())
	defer cancel()
	child := exec.CommandContext(limited, program, ChildCommand, path) //nolint:gosec // this program itself
	child.Dir = filepath.VolumeName(program) + string(filepath.Separator)
	child.WaitDelay = time.Second
	var problems strings.Builder
	child.Stderr = &problems
	output, err := child.Output()
	if limited.Err() != nil {
		return nil, context.Cause(limited)
	}
	if err != nil {
		return nil, fmt.Errorf("read a file with much edit data: %w: %s", err, strings.TrimSpace(problems.String()))
	}
	return output, nil
}

func (r *Reader) tooLong() error { return fmt.Errorf("reading takes longer than %v", r.timeout) }

// editData returns the size of a sidecar or of the XMP data that the header of a TIFF or DNG
// file names. It returns zero for other files, in which no large edit data has been seen.
func editData(path string) int64 {
	const (
		fieldSize = 12
		xmpField  = 700
	)
	info, err := os.Stat(path)
	switch {
	case err != nil || !info.Mode().IsRegular():
		return 0
	case strings.EqualFold(filepath.Ext(path), ".xmp"):
		return info.Size()
	}
	file, err := os.Open(path) //nolint:gosec // a photo that is about to be read
	if err != nil {
		return 0
	}
	defer func() { _ = file.Close() }()
	header := make([]byte, 8)
	if _, err := io.ReadFull(file, header); err != nil {
		return 0
	}
	var order binary.ByteOrder = binary.LittleEndian
	switch string(header[:4]) {
	case "II*\x00":
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return 0
	}
	directory := io.NewSectionReader(file, int64(order.Uint32(header[4:])), 2+math.MaxUint16*fieldSize)
	count := make([]byte, 2)
	if _, err := io.ReadFull(directory, count); err != nil {
		return 0
	}
	field := make([]byte, fieldSize)
	for range order.Uint16(count) {
		if _, err := io.ReadFull(directory, field); err != nil {
			return 0
		}
		if order.Uint16(field) == xmpField {
			return int64(order.Uint32(field[4:]))
		}
	}
	return 0
}

// parse checks the answer of ExifTool and removes what is not part of the content.
func parse(output []byte) (ports.Tags, error) {
	var files []map[string]jsontext.Value
	if err := json.Unmarshal(output, &files, jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true)); err != nil {
		return ports.Tags{}, fmt.Errorf("read the answer of ExifTool: %w", err)
	}
	if len(files) != 1 {
		return ports.Tags{}, fmt.Errorf("ExifTool answered for %d files", len(files))
	}
	tags := files[0]
	if problem, failed := tags[errorTag]; failed {
		return ports.Tags{}, errors.New(text(problem))
	}
	// ExifTool also describes text and archives without an error, whatever the file is called.
	kind := text(tags[typeTag])
	if !strings.HasPrefix(kind, "image/") && !otherTypes[kind] {
		return ports.Tags{}, fmt.Errorf("not an image or sidecar, but %q", kind)
	}
	reader := "ExifTool " + text(tags[versionTag])
	delete(tags, sourceTag)
	delete(tags, versionTag)
	content, err := json.Marshal(tags, json.Deterministic(true), jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return ports.Tags{}, err
	}
	return ports.Tags{Reader: reader, JSON: content}, nil
}

// text returns a JSON string without its quotes, and any other value as it is.
func text(value jsontext.Value) string {
	var s string
	if json.Unmarshal(value, &s) == nil {
		return s
	}
	return string(value)
}
