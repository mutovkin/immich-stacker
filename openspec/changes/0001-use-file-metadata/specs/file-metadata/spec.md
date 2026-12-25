# Spec Delta

## Purpose

Reads the tags of original files and sidecars, keeps them with checksums in a database, and
answers questions about them, so that rules rely on what cameras and programs recorded.

## ADDED Requirements

### Requirement: A scan stores the tags of every file
The `scan` command SHALL read every image and XMP sidecar in the scope and store all tags except
embedded images, with size, modification time and SHA-256. It SHALL only read the photo folder.

#### Scenario: First scan
- **WHEN** an album with a RAW file, its sidecar and a DNG is scanned
- **THEN** the database holds the tags and checksums of all three files, and no file was changed

#### Scenario: File cannot be read
- **WHEN** one file is damaged
- **THEN** the scan reports it, continues with the others and exits with code 1

#### Scenario: Text file with the name of a photo
- **WHEN** a file is called `x.dng` but holds text
- **THEN** the scan reports it and stores nothing for it

#### Scenario: File with much edit data
- **WHEN** reading a file needs more memory than the system allows
- **THEN** only this file fails, and the scan continues

#### Scenario: File changes while it is read
- **WHEN** a sidecar changes between its checksum and its tags and keeps its size and date
- **THEN** the scan reports the file and stores nothing for it, and the next scan reads it

#### Scenario: Perl code in the photo folder
- **WHEN** a scan is started inside a photo folder that holds a file `.ExifTool_config`
- **THEN** the code in it does not run

#### Scenario: Scan is stopped
- **WHEN** the scan receives an interrupt or termination signal
- **THEN** it stops, leaves no process behind and exits with code 1

#### Scenario: Database fails during a scan
- **WHEN** the connection to the database is lost
- **THEN** the scan stops with an error, and the files stored so far stay stored

### Requirement: Later scans read only what changed
The system SHALL skip a file whose size and modification time are unchanged. With `--verify` it
SHALL compare the checksum of every file.

#### Scenario: Nothing changed
- **WHEN** an album is scanned again and no file changed
- **THEN** no file content is read

#### Scenario: Interrupted scan
- **WHEN** a scan stops halfway and is started again
- **THEN** it continues with the files that are still missing

#### Scenario: Content changed behind the same date
- **WHEN** `--verify` finds a file with the old size and modification time but another checksum
- **THEN** it warns about this file, however many other problems it reports, and stores the new
  content

### Requirement: A folder that cannot be read is not empty
The system SHALL NOT mark files as missing because the photo folder, or a part of it, cannot be
read.

#### Scenario: Drive is not mounted
- **WHEN** the photo folder is empty and the last scan found files in the scope
- **THEN** the scan changes nothing, explains the problem and exits with code 1

#### Scenario: One folder is locked
- **WHEN** one folder cannot be opened
- **THEN** the scan reads the others, names the folder, marks no file as missing and exits with
  code 1

### Requirement: Changes are recorded
The system SHALL keep the earlier tags when the content of a file changes, and SHALL mark files
that are gone instead of deleting their records.

#### Scenario: New rating
- **WHEN** a sidecar gets a rating of 5 and is scanned again
- **THEN** the earlier tags are kept, and the difference shows the rating

#### Scenario: Touched file
- **WHEN** only the modification time of a file changed
- **THEN** its checksum is the same and no new tags are stored

### Requirement: The database is optional and separate
Without a configured database, the system SHALL group files from the data that Immich provides. It
SHALL NOT read or write the tables of Immich.

#### Scenario: New files before a run
- **WHEN** a database is configured and photos were added since the last scan
- **THEN** `run` reads them before it plans the stacks

#### Scenario: Unreadable file before a run
- **WHEN** one of the new files is damaged
- **THEN** `run` reports it, carries out its work without the tags of this file and exits with code 1

#### Scenario: Configured database is down
- **WHEN** a database is configured and cannot be reached
- **THEN** `run` changes nothing, reports the error and exits with code 1

#### Scenario: Database of another program
- **WHEN** the configured database already holds tables of Immich
- **THEN** the command creates no table, explains that it needs a database of its own and exits with code 1

#### Scenario: Database of a newer version
- **WHEN** a newer version of the tool has updated the database
- **THEN** the command changes nothing and exits with code 1

### Requirement: Outdated conversions can be listed
The `outdated` command SHALL list shots whose newest DxO PureRAW file was made by a version older
than the given one. It SHALL take the version from the software tag, and SHALL treat
`DxO PureRAW` without a number as version 1.

#### Scenario: Shots to convert again
- **WHEN** one shot has a file from version 3, another has files from 3 and 6, and the command gets version 6
- **THEN** only the first shot is listed, with its RAW file and the version found
