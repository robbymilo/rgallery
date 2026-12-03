---
title: Map tiles
---

# Map tiles

The map view shows geo tagged images on the world map. You can zoom and pan the map, and navigate to media items by clicking on their icons.

{{< figure src="/rgallery-map.png" alt="rgallery map" >}}

## Add GPS coordinates with ExifTool

ExifTool can match image capture times with a GPS track log (for example, a
GPX file) and write GPS coordinates into the media files. Back up your files,
then run this command with the track and image paths replaced with your own:

```shell
exiftool -geotag track.gpx /path/to/photos
```

ExifTool keeps the original files and writes copies with `_original` appended
to their names. Once the coordinates are written, scan the files in rgallery
to see them on the map.

### When the camera and GPS track use different timezones

GPS track times are UTC. ExifTool normally interprets camera capture times in
the computer's local timezone. If the photos were taken in a different timezone
from the computer running ExifTool, tell ExifTool the timezone offset that was
in effect where the photos were taken. For example, if they were taken at UTC+2:

```shell
exiftool -geotag track.gpx '-Geotime<${DateTimeOriginal}+02:00' /path/to/photos
```

Replace `+02:00` with the actual offset on the capture date, including daylight
saving time where applicable. Use a negative offset west of UTC (for example,
`-07:00`). This sets the timezone used to match the capture time against the
track; it does not change the photo's recorded capture time. If the camera's
clock itself was fast or slow, use ExifTool's `-geosync` correction as described
in the [ExifTool geotagging documentation](https://exiftool.org/geotag.html).

## Tile server

By default, a low-resolution, offline-only map tile server is used.

Use the `tile-server` CLI flag or `RGALLERY_TILE_SERVER` environmental variable to set a custom tile server URL.

To use a higher resolution map such as OpenStreetMap, tiles can be served from Thunderforest.

To use Thunderforest, create an account and obtain an API key.

You can then set the `tile-server` CLI flag or `RGALLERY_TILE_SERVER` environmental variable to the URL of the Thunderforest tile server.

For example:

```bash
RGALLERY_TILE_SERVER=https://tile.thunderforest.com/cycle/{z}/{x}/{y}.png?apikey=<replace-with-your-api-key>
```
