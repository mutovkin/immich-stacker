# File metadata

`immich-stacker scan` reads the tags of photo files and XMP sidecars and keeps them in a
PostgreSQL database.

## Set up the database

PostgreSQL 14 or later is needed. The server of Immich can be used, but not its database:

```sql
CREATE ROLE stacker LOGIN PASSWORD '...';
CREATE DATABASE stacker OWNER stacker;
```

Put the password in a file and name it with `database.password-file`. The scan creates its tables
itself. It refuses a database that holds tables of another program.

## What a scan does

- It reads `.xmp` files and all image formats of Immich. It skips videos, other files, hidden files
  and folders, and symbolic links.
- A file with the same path, size and modification time as in the last scan is not read.
  `--verify` reads every file and compares the checksum. That also finds damage on the disk. Each
  file whose content changed behind the same date is named once, by the scan that finds it.
- Each file is stored at once. After an interruption, such as Ctrl+C or a stopped container, the
  next scan continues with the rest.
- A file that is damaged or not an image is reported. The scan continues and ends with code 1.
- A file that is gone is marked as missing. Its tags are kept.
- `--path-prefix` limits a scan to a folder, with the path as Immich sees it.

## What is stored

Table `file` has one row per file: path, size, modification time, SHA-256 checksum and since when it
is missing. Table `file_tags` has the tags of every content a file has had, so an older rating can
still be found. Embedded previews are left out.

Tags have the names of [ExifTool](https://exiftool.org) with their exact group, and numbers
instead of descriptions. This query lists the best photos:

```sql
SELECT path, tags->>'XMP-xmp:Rating' AS rating
FROM file JOIN file_tags ON file_id = id AND file_tags.sha256 = file.sha256
WHERE missing_since IS NULL AND (tags->>'XMP-xmp:Rating')::numeric >= 4;
```

The tags can hold private data, such as places and serial numbers. Protect the database like the
photos.

[tag-findings.md](tag-findings.md) describes what the tags of several cameras and programs mean.

## Find photos to convert again

DxO PureRAW writes its version into each DNG. This lists the shots whose newest PureRAW file was made
by a version before 6:

```sh
immich-stacker outdated 6
```

It prints the version found and the RAW file, or the file from PureRAW if there is no RAW file. It only reads the
database, so run `scan` first. `--path-prefix` limits it to a folder.

## Time and memory

An album with 1,078 files and 28 GB took 23 seconds on a Mac with an external SSD, and 3
milliseconds when nothing had changed. A first scan reads every byte, so over a network it takes
as long as copying the photos. Its tags need about 9 KB per file in the database.

The scan needs about 50 to 100 MB of memory per worker. A DNG or sidecar with many megabytes of edits, such as those of the
generative remove tool in Lightroom, needs up to 2 GB for a second. Such files are read one at a
time in a process of their own. If the memory limit of a container is too low for one, this file is
reported and the scan continues.
