package resize

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/disintegration/imageorient"
	"github.com/disintegration/imaging"
	"github.com/robbymilo/rgallery/pkg/config"
	"github.com/robbymilo/rgallery/pkg/sizes"

	"github.com/robbymilo/rgallery/pkg/types"
	ffmpeg "github.com/u2takey/ffmpeg-go"
)

type Conf = types.Conf
type Media = types.Media

// profiledImage carries an embedded source ICC profile alongside decoded
// pixels, since Go's image decoders discard JPEG APP2 metadata.
type profiledImage struct {
	image.Image
	profile []byte
}

// ImagePixels returns the decoded image for consumers that use its concrete pixel format.
func ImagePixels(img image.Image) image.Image {
	if profiled, ok := img.(profiledImage); ok {
		return profiled.Image
	}
	return img
}

var externalProcessObserver struct {
	sync.RWMutex
	fn func()
}

// SetExternalProcessObserver installs a scan-local observer for helper
// processes started by image and video processing. The scanner is single
// flight, so one observer is sufficient and it is cleared when the scan ends.
func SetExternalProcessObserver(fn func()) {
	externalProcessObserver.Lock()
	externalProcessObserver.fn = fn
	externalProcessObserver.Unlock()
}

func observeExternalProcess() {
	externalProcessObserver.RLock()
	fn := externalProcessObserver.fn
	externalProcessObserver.RUnlock()
	if fn != nil {
		fn()
	}
}

// GenerateSingleThumb serves a generated thumbnail from the original media.
func GenerateSingleThumb(path string, media Media, size int, c Conf) ([]byte, error) {
	var file []byte
	var err error

	// do not create if request is larger than the original image
	validSize, err := sizes.ValidThumbSize(size, media.Width)
	if err != nil {
		return nil, err
	}

	if validSize {
		switch media.Type {
		case "video":
			file, err = CreateSaveVideoThumb(path, media, size, c)
			if err != nil {
				return nil, fmt.Errorf("error creating and saving video thumb: %v", err)
			}
		case "image":
			file, err = CreateSaveImageThumb(path, media, size, c)
			if err != nil {
				return nil, fmt.Errorf("error creating and saving image thumb: %v", err)
			}
		default:
			return nil, fmt.Errorf("file is not a video or image")
		}
	} else {
		return nil, fmt.Errorf("thumb request is out of range")
	}

	return file, err
}

// RenderThumbnail renders one thumbnail without writing it to the thumbnail
// cache. It is used when pixels are needed but no cache artifact should be
// created.
func RenderThumbnailFromPath(path string, media Media, size int, c Conf) ([]byte, error) {
	validSize, err := sizes.ValidThumbSize(size, media.Width)
	if err != nil {
		return nil, err
	}
	if !validSize {
		return nil, fmt.Errorf("thumb request is out of range")
	}
	if c.ResizeService != "" {
		return getThumbFromResizeService(media, size, c, false, nil)
	}

	var img image.Image
	switch media.Type {
	case "video":
		frame, frameErr := CreateVideoThumb(path)
		if frameErr != nil {
			return nil, frameErr
		}
		img, err = imaging.Decode(frame)
	case "image":
		originalPath := path
		path, pathErr := saveTempHeic(path)
		if pathErr != nil {
			return nil, pathErr
		}
		if path != originalPath {
			defer func() { _ = os.RemoveAll(filepath.Dir(path)) }()
		}
		img, err = imaging.Open(path, imaging.AutoOrientation(true))
		if err == nil {
			img = withICCProfile(path, img)
		}
	default:
		return nil, fmt.Errorf("file is not a video or image")
	}
	if err != nil {
		return nil, fmt.Errorf("error decoding original media: %v", err)
	}

	var sourceProfile []byte
	if profiled, ok := img.(profiledImage); ok {
		sourceProfile = profiled.profile
		img = profiled.Image
	}
	img = imaging.Resize(img, size, 0, imaging.Lanczos)
	quality := c.Quality
	if quality < 1 || quality > 100 {
		quality = 75
	}
	var output bytes.Buffer
	if err := jpeg.Encode(&output, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	if len(sourceProfile) > 0 {
		return addJPEGICCProfile(output.Bytes(), sourceProfile)
	}
	return output.Bytes(), nil
}

// CreateSaveImageThumb opens the original file for image media types.
func CreateSaveImageThumb(path string, media Media, size int, c Conf) ([]byte, error) {
	if c.ResizeService != "" {
		return saveRemoteImageThumb(path, media, size, c, nil)
	}

	originalPath := path
	path, err := saveTempHeic(path)
	if err != nil {
		return nil, fmt.Errorf("error converting heic to temp jpg file: %v", err)
	}
	if path != originalPath {
		defer func() { _ = os.RemoveAll(filepath.Dir(path)) }()
	}

	img, err := imaging.Open(path, imaging.AutoOrientation(true))
	if err != nil {
		return nil, fmt.Errorf("error decoding original image: %v", err)
	}
	img = withICCProfile(path, img)

	if err := imageToThumb(img, media, size, c); err != nil {
		return nil, fmt.Errorf("error generating thumb from image: %v", err)
	}

	file, err := os.ReadFile(CreateThumbFilePath(media.Hash, size, c))
	if err != nil {
		return nil, fmt.Errorf("error loading generated thumb: %v", err)
	}

	c.Logger.Info("resized image", "path", path, "size", size, "hash", media.Hash)

	return file, nil
}

func saveRemoteImageThumb(path string, media Media, size int, c Conf, sourceProfile func() ([]byte, error)) ([]byte, error) {
	file, err := getThumbFromResizeService(media, size, c, true, sourceProfile)
	if err != nil {
		return nil, fmt.Errorf("error getting thumb from resizer: %w", err)
	}
	c.Logger.Info("resized image", "path", path, "size", size, "hash", media.Hash)
	return file, nil
}

// CreateVideoThumb creates a thumbnail for video media types.
func CreateVideoThumb(path string) (io.Reader, error) {
	// get frame from the video to use as thumbnail
	video, err := GetFFMPEGThumb(path, 1)
	if err != nil {
		return nil, err
	}

	return video, nil
}

// CreateSaveVideoThumb saves and returns a thumbnail for video media types.
func CreateSaveVideoThumb(path string, media Media, size int, c Conf) ([]byte, error) {

	video, err := CreateVideoThumb(path)
	if err != nil {
		return nil, fmt.Errorf("error getting thumb from video: %v", err)
	}

	// convert frame to image
	img, err := imaging.Decode(video)
	if err != nil {
		return nil, fmt.Errorf("error decoding video thumb: %v", err)
	}

	// resize and save image
	err = imageToThumb(img, media, size, c)
	if err != nil {
		return nil, fmt.Errorf("error converting thumb from image: %v", err)
	}

	// load saved file
	file, err := os.ReadFile(filepath.Join(config.CachePath(c), fmt.Sprint(size), fmt.Sprint(media.Hash)+".jpg"))
	if err != nil {
		return nil, fmt.Errorf("error loading generated thumb: %v", err)
	}

	return file, nil
}

// GetFFMPEGThumb serves a frame from a video.
func GetFFMPEGThumb(video string, frameNum int) (io.Reader, error) {

	buf := bytes.NewBuffer(nil)
	observeExternalProcess()
	err := ffmpeg.Input(video).
		Filter("select", ffmpeg.Args{fmt.Sprintf("gte(n,%d)", frameNum)}).
		Output("pipe:", ffmpeg.KwArgs{"vframes": 1, "format": "image2", "vcodec": "mjpeg"}).
		WithOutput(buf).
		Run()
	return buf, err
}

// convert image to file
func imageToThumb(img image.Image, media Media, size int, c Conf) error {
	var profile []byte
	if profiled, ok := img.(profiledImage); ok {
		profile = profiled.profile
		img = profiled.Image
	}

	// resize the image
	img = imaging.Resize(img, size, 0, imaging.Lanczos)
	if len(profile) > 0 {
		img = profiledImage{Image: img, profile: profile}
	}

	// AutoOrientation does not work with heic https://github.com/disintegration/imaging/issues/157
	// if media.Rotation != 0 {
	// 	img = imaging.Rotate(img, media.Rotation, color.Transparent)
	// }

	// build dir string
	dir := filepath.Join(config.CachePath(c), fmt.Sprint(size))

	// create the thumb dir
	err := os.MkdirAll(dir, os.ModePerm)
	if err != nil {
		return fmt.Errorf("error making cache dir: %v", err)
	}

	// Save to a temporary file in the destination directory, then rename it
	// into place. A scanner interruption must not leave a valid-looking but
	// truncated thumbnail behind.
	err = saveImageAtomically(img, filepath.Join(dir, fmt.Sprint(media.Hash)+".jpg"), c)
	if err != nil {
		return fmt.Errorf("error saving resized image: %v", err)
	}

	return nil

}

// SaveImageToDisk saves an image to disk at a specified location after confirming the dir exists.
func SaveImageToDisk(path string, image image.Image, c Conf) error {

	// create dir if it does not exist
	err := os.MkdirAll(filepath.Dir(path), os.ModePerm)
	if err != nil {
		return fmt.Errorf("error making dir: %v", err)
	}

	// save the image to disk atomically
	err = saveImageAtomically(image, filepath.Join(path), c)
	if err != nil {
		return fmt.Errorf("failed to save thumbnail: %v", err)
	}
	return nil
}

func saveImageAtomically(img image.Image, path string, c Conf) error {
	var profile []byte
	if profiled, ok := img.(profiledImage); ok {
		profile = profiled.profile
		img = profiled.Image
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rgallery-thumb-*.jpg")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		_ = tmp.Close()
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := imaging.Save(img, tmpPath, imaging.JPEGQuality(c.Quality)); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if len(profile) > 0 {
		encoded, err := os.ReadFile(tmpPath)
		if err != nil {
			return err
		}
		encoded, err = addJPEGICCProfile(encoded, profile)
		if err != nil {
			return err
		}
		if err := os.WriteFile(tmpPath, encoded, 0600); err != nil {
			return err
		}
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	keep = true
	return nil
}

// saveTempHeic converts a HEIF/HEIC file to a temporary JPEG for image decoding.
func saveTempHeic(path string) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".heic" || ext == ".heif" {

		// make temp dir
		tmpDir, err := os.MkdirTemp("", "rgallery_temp_*")
		if err != nil {
			return "", fmt.Errorf("failed to create temporary directory: %v", err)
		}
		keep := false
		defer func() {
			if !keep {
				_ = os.RemoveAll(tmpDir)
			}
		}()
		tmpFile := filepath.Join(tmpDir, filepath.Base(path)+".jpg")
		cmd := exec.Command("vips", "resize", path, tmpFile, "1")
		observeExternalProcess()
		_, err = cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("error calling vips command: %v", err)
		}

		path = tmpFile
		keep = true
	}
	return path, nil
}

func DecodeImage(path string) (image.Image, error) {

	var img image.Image
	originalPath := path
	path, err := saveTempHeic(path)
	if err != nil {
		return nil, fmt.Errorf("error converting heic to temp jpg file: %v", err)
	}
	if path != originalPath {
		defer func() { _ = os.RemoveAll(filepath.Dir(path)) }()
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("os.Open failed: %v", err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			fmt.Printf("file.Close error: %v", err)
		}
	}()

	img, _, err = imageorient.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("imageorient.Decode failed: %v", err)
	}

	return withICCProfile(path, img), nil
}

func withICCProfile(path string, img image.Image) image.Image {
	profile, err := readJPEGICCProfile(path)
	if err != nil || len(profile) == 0 {
		return img
	}
	return profiledImage{Image: img, profile: profile}
}

func readJPEGICCProfile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return extractJPEGICCProfile(data), nil
}

func readSourceICCProfile(path string) ([]byte, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".heic" || ext == ".heif" {
		converted, err := saveTempHeic(path)
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(filepath.Dir(converted)) }()
		return readJPEGICCProfile(converted)
	}
	return readJPEGICCProfile(path)
}

func extractJPEGICCProfile(data []byte) []byte {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return nil
	}
	var chunks [][]byte
	total := 0
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xff; {
		marker := data[pos+1]
		if marker == 0xda || marker == 0xd9 {
			break
		}
		length := int(data[pos+2])<<8 | int(data[pos+3])
		if length < 2 || pos+2+length > len(data) {
			break
		}
		segment := data[pos+4 : pos+2+length]
		const signature = "ICC_PROFILE\x00"
		if marker == 0xe2 && len(segment) >= len(signature)+2 && string(segment[:len(signature)]) == signature {
			seq, count := int(segment[len(signature)]), int(segment[len(signature)+1])
			if count > total {
				total = count
			}
			for len(chunks) < count {
				chunks = append(chunks, nil)
			}
			if seq > 0 && seq <= count {
				chunks[seq-1] = append([]byte(nil), segment[len(signature)+2:]...)
			}
		}
		pos += 2 + length
	}
	if total == 0 || len(chunks) < total {
		return nil
	}
	var profile []byte
	for _, chunk := range chunks[:total] {
		if chunk == nil {
			return nil
		}
		profile = append(profile, chunk...)
	}
	return profile
}

func jpegHasICCProfile(data []byte) bool { return len(extractJPEGICCProfile(data)) > 0 }

func addJPEGICCProfile(data, profile []byte) ([]byte, error) {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return nil, fmt.Errorf("invalid JPEG data")
	}
	const signature = "ICC_PROFILE\x00"
	chunkSize := 65519 - len(signature) - 2
	count := (len(profile) + chunkSize - 1) / chunkSize
	if count > 255 {
		return nil, fmt.Errorf("ICC profile is too large")
	}
	var out bytes.Buffer
	out.Write(data[:2])
	for i := 0; i < count; i++ {
		start, end := i*chunkSize, (i+1)*chunkSize
		if end > len(profile) {
			end = len(profile)
		}
		payload := append([]byte(signature), byte(i+1), byte(count))
		payload = append(payload, profile[start:end]...)
		length := len(payload) + 2
		out.Write([]byte{0xff, 0xe2, byte(length >> 8), byte(length)})
		out.Write(payload)
	}
	out.Write(data[2:])
	return out.Bytes(), nil
}
