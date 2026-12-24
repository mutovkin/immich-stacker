# Albums

A run can fill three albums, so that you find these photos quickly in Immich. Each is off until you
give it a name:

```yaml
albums:
    edited: Edited
    hdr: HDR
    panoramas: Panoramas
```

| Album       | What it gets                                                                              |
| ----------- | ----------------------------------------------------------------------------------------- |
| `edited`    | JXL and JPEG exports that are the cover of a stack with a RAW file or DNG                 |
| `hdr`       | stacks with a merged HDR photo, by its tags or by a part of its name such as `-HDR`       |
| `panoramas` | the same for `-Pano` and `-Panorama`, and panoramas that were [found by their pictures][] |

[found by their pictures]: grouping.md#panoramas-that-were-never-merged

Only the cover of a stack goes into an album. An exported HDR panorama is in all three. A JPEG that
the camera wrote beside the RAW file is not an edited photo. `hdr` and `panoramas` need a database.
A merged file in no stack is added as well, but only if its tags say that it was merged.

A dry run shows for each album how many photos it would add and take out.

## Your own changes

- **Take a photo out**, and it is not added again.
- **Add photos of your own**, and they stay. A run takes out only what a run added, when the photo
  is not the cover of a stack any more.
- **Rename an album in Immich**, and runs go on filling it. With another name in the settings, a run
  uses another album and leaves the old one as it is.
- **Delete an album**, and the next run makes it again. Remove its name from the settings to stop
  that.

The journals tell what a run added, so keep them. Without them, a run adds photos again that you
took out, and never takes any out.

If you have two albums of one name, a run ends with an error before it changes anything.

## Undo

`undo` takes out the photos that the run added and puts back those that it took out. The album
itself stays, because you may have added photos to it or shared it.

Photos that you archived after the run are not taken out, because Immich does not list them.
