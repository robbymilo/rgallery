---
title: Scanning and importing media with rgallery
LinkTitle: Scanning
weight: 200
---

# Scanning and importing media

On first startup, rgallery scans the media directory and its subdirectories. With `--pregenerate-thumbs` enabled, the scan also generates thumbnails, video previews, and seek thumbnails.

## Video encoding

Use `--transcode-mode` to choose when rgallery encodes full videos for streaming.

- `ondemand` (default) starts encoding when someone requests playback.
- `hybrid` prepares the default quality during a scan.
- `pregenerate` prepares all qualities during a scan.

During playback, rgallery prepares the requested segment first, then encodes ahead in the background. Scans and background renders use one FFmpeg process for consecutive missing segments. This reduces repeated reads and seeks on network shares. Each two-second segment becomes available as soon as it is complete.

Seeking takes priority over background work. If rendering stops, rgallery reuses finished segments and fills the remaining gaps on the next playback or applicable scan.

## Supported extensions

rgallery will attempt to import files with the following extensions:

Images:

- .jpg
- .jpeg
- .heic
- .heif
- .gif
- .png

Videos:

- .mp4
- .mov

When a subsequent scan is started, rgallery removes references to any files in the database that are no longer on disk. If any files have been updated they are reimported and thumbnails are regenerated.

There are three types of scans:

1. Default scan - regenerates thumbnails of modified media only.
1. Metadata scan - re-imports all existing media items without recreating thumbnails.
1. Deep scan - re-imports all existing media items and recreates thumbnails.

> Only users with the role of admin can initiate scans.

## Scan Errors

If an error occurs with an image or video during scan, it is skipped on subsequent scans. If the file is updated, it will be scanned again.
