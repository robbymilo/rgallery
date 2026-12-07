package resize

import (
	"errors"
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
	c.PreGenerateThumb = true
	slots := make(chan struct{}, ThumbnailWorkerCount(c))
	errorsByID := make([]error, len(ids))
	started := make(map[uint32]bool, len(ids))
	var workers sync.WaitGroup
	for i, id := range ids {
		if started[id] {
			continue
		}
		started[id] = true
		slots <- struct{}{}
		workers.Go(func() {
			defer func() { <-slots }()
			errorsByID[i] = regenerateThumbnailsForID(id, c)
		})
	}
	workers.Wait()
	return errors.Join(errorsByID...)
}

func regenerateThumbnailsForID(id uint32, c Conf) error {
	media, err := queries.GetSingleMediaItem(id, c)
	if err != nil {
		return fmt.Errorf("getting media ID %d: %w", id, err)
	}
	if media.Path == "" {
		return fmt.Errorf("media ID %d was not found in the database", id)
	}

	count, err := HandleResize(true, media, c)
	if err != nil {
		return fmt.Errorf("resizing media ID %d: %w", id, err)
	}
	if count == 0 {
		return fmt.Errorf("media ID %d has no valid thumbnail sizes", id)
	}
	c.Logger.Info("regenerated thumbnails", "id", id, "path", media.Path)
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

// GenerateThumbs creates the requested widths for one media item in parallel.
// Local resizing shares one decoded image or video frame across widths.
// Remote image resizing sends one request per width to the resize service.
func GenerateThumbs(path string, media Media, requested []int, c Conf) (int, error) {
	if len(requested) == 0 {
		return 0, nil
	}
	if c.ResizeService != "" && media.Type == "image" {
		sourceProfile := sync.OnceValues(func() ([]byte, error) {
			return readSourceICCProfile(CreateOriginalFilePath(media.Path, c))
		})
		return generateWidths(requested, func(size int) error {
			if _, err := sizes.ValidThumbSize(size, media.Width); err != nil {
				return err
			}
			_, err := saveRemoteImageThumb(path, media, size, c, sourceProfile)
			return err
		})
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

	return generateWidths(requested, func(size int) error {
		return imageToThumb(img, media, size, c)
	})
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
	return generateWidths(requested, func(size int) error {
		return imageToThumb(img, media, size, c)
	})
}

func generateWidths(requested []int, generate func(int) error) (int, error) {
	var workers sync.WaitGroup
	errorsByRequest := make([]error, len(requested))
	started := make(map[int]bool, len(requested))
	for i, size := range requested {
		// A repeated width targets the same cache entry.
		if started[size] {
			continue
		}
		started[size] = true
		workers.Go(func() {
			if err := generate(size); err != nil {
				errorsByRequest[i] = fmt.Errorf("thumbnail width %d: %w", size, err)
			}
		})
	}
	workers.Wait()
	return len(requested), errors.Join(errorsByRequest...)
}

// ThumbnailWorkerCount limits concurrent media items. Local workers each hold
// a decoded source. Remote workers each send several requests to the resizer.
func ThumbnailWorkerCount(c Conf) int {
	if c.ResizeService != "" {
		return 2
	}
	return min(runtime.GOMAXPROCS(0), 4)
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
