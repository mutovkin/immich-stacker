# 0002: Embed ExifTool for reading original files

- Status: accepted
- Date: 2026-12-21

## Context

A later version will read bracket, burst and focus-bracket tags from the original files. Each
camera maker stores them in its own format. ExifTool reads them best, but it is written in
Perl, and installing Perl would make the image larger and add a second program to run.

Two Go libraries were compared with ExifTool 13.68 on 3,275 RAW files taken from 2005 to 2026 with
Panasonic, Canon, Sony, Olympus and phone cameras:

| | imagemeta 1.1.0 | go-exiftool-wasm 0.9.0 |
|---|---|---|
| Files compared | 3,275 | 409, every eighth file |
| Result | 442 of 678 CR2, 57 of 542 ARW and 33 of 250 DNG files came back empty without an error; all 60 ORF files failed | no difference in 25 tags |
| Panasonic RW2 | burst mode and sequence number only from the embedded JPEG; no bracket settings; exposure compensation wrong in 304 of 1,745 files | complete |

Files that come back empty without an error are the worst case, because they would be grouped
wrongly without a warning.

## Decision

Use [go-exiftool-wasm](https://github.com/lbe/go-exiftool-wasm). It holds ExifTool and a Perl
interpreter translated to Go, so nothing has to be installed. Keep it behind an interface in
`internal/ports`.

This does not affect the port. The library is added with the first feature that reads
original files.

## Consequences

- The image can stay on a distroless base.
- The binary grows: a static Linux test program with the library is 32 MB, 18 MB compressed.
- Reading took about 17 ms per file on a Mac, with the files already in memory. A large
  archive needs a local cache, so that only new files are read.
- The library is young and has few users. If it is abandoned, the interface allows a change to
  the regular ExifTool, which needs a base image with Perl.
- The comparison with ExifTool is repeated before an upgrade of the library.
