package resize

import (
	"fmt"
	"image"
	"io"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/disintegration/imaging"
	"github.com/robbymilo/rgallery/pkg/config"
	"github.com/robbymilo/rgallery/pkg/queries"
	"github.com/robbymilo/rgallery/pkg/sizes"
)

// RegenerateThumbnails regenerates every configured thumbnail size for media IDs.
func RegenerateThumbnails(ids []uint32, c Conf) error {
	for _, id := range ids {
		media, err := queries.GetSingleMediaItem(id, c)
		if err != nil {
			return fmt.Errorf("getting media ID %d: %w", id, err)
		}
		if media.Path == "" {
			return fmt.Errorf("media ID %d was not found in the database", id)
		}

		regenConf := c
		regenConf.PreGenerateThumb = true
		count, err := HandleResize(true, media, regenConf)
		if err != nil {
			return fmt.Errorf("resizing media ID %d: %w", id, err)
		}
		if count == 0 {
			return fmt.Errorf("media ID %d has no valid thumbnail sizes", id)
		}
		c.Logger.Info("regenerated thumbnails", "id", id, "path", media.Path)
	}
	return nil
}

// ThumbnailSizes returns the cache sizes applicable to a media item's width.
// The final entry preserves the existing behavior of creating one thumbnail
// at the exact source width when it is below the next configured size.
func ThumbnailSizes(media Media) []int {
	var result []int
	final := false
	for _, size := range sizes.GetSizes() {
		if size <= media.Width {
			result = append(result, size)
		} else if !final {
			final = true
			result = append(result, media.Width)
		}
	}
	return result
}

// GenerateThumbs creates all requested thumbnails for one media item. Images
// are decoded once and each output is resized from that decoded source. Video
// frames are also decoded once, while the resize service keeps its existing
// request-per-size behavior.
func GenerateThumbs(path string, media Media, requested []int, c Conf) (int, error) {
	if len(requested) == 0 {
		return 0, nil
	}
	if c.ResizeService != "" {
		for _, size := range requested {
			if _, err := GenerateSingleThumb(path, media, size, c); err != nil {
				return len(requested), err
			}
		}
		return len(requested), nil
	}

	var img image.Image
	var err error
	switch media.Type {
	case "image":
		img, err = DecodeImage(path)
	case "video":
		var frame io.Reader
		frame, err = CreateVideoThumb(path)
		if err == nil {
			img, err = imaging.Decode(frame)
		}
	default:
		return 0, fmt.Errorf("file is not a video or image")
	}
	if err != nil {
		return 0, err
	}

	for _, size := range requested {
		if err := imageToThumb(img, media, size, c); err != nil {
			return len(requested), err
		}
	}
	return len(requested), nil
}

// GenerateThumbsFromImage reuses the decoded, oriented image from metadata
// extraction. This avoids a second decode during a normal ingest scan.
func GenerateThumbsFromImage(img image.Image, media Media, requested []int, c Conf) (int, error) {
	if len(requested) == 0 {
		return 0, nil
	}
	if c.ResizeService != "" {
		return 0, fmt.Errorf("decoded image cannot be sent to resize service")
	}
	for _, size := range requested {
		if err := imageToThumb(img, media, size, c); err != nil {
			return len(requested), err
		}
	}
	return len(requested), nil
}

// ThumbnailWorkerCount bounds both CPU use and the number of large decoded
// images retained concurrently. Four is an intentional memory ceiling for
// large HEIC/JPEG sources, while still scaling down on small machines.
func ThumbnailWorkerCount() int {
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > 4 {
		workers = 4
	}
	return workers
}

// HandleResize coordinates the parallel (go routine) generation of all non-existing thumbnails.
func HandleResize(regenThumb bool, media Media, c Conf) (int, error) {
	s := ThumbnailSizes(media)

	if len(s) == 0 || !c.PreGenerateThumb || !regenThumb {
		return 0, nil
	}

	if len(s) > 0 {
		path := filepath.Join(config.MediaPath(c), media.Path)
		generated, err := GenerateThumbs(path, media, s, c)
		if err != nil {
			return generated, err
		}
		return generated, nil
	}

	return 0, nil
}

// AddImageThumb creates a request to generate a single thumbnail from the original image.
func AddImageThumb(media Media, size int, c Conf, wg *sync.WaitGroup, errChan chan<- error) {
	defer wg.Done()

	path := filepath.Join(config.MediaPath(c), media.Path)
	_, err := GenerateSingleThumb(path, media, size, c)
	if err != nil {
		c.Logger.Error("error generating thumbnail",
			"path", media.Path,
			"size", size,
			"error", err)
		errChan <- err
		return
	}
	errChan <- nil
}
