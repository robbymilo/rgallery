package transcode

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// advanceRun releases viewers of the finished segment and moves this worker
// to the next one. Yield at a segment boundary if playback needs the worker.
func (m *Manager) advanceRun(path, next string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[path]
	if j == nil || j.ctx.Err() != nil || m.jobs[next] != nil {
		return false
	}
	if pass := m.background[filepath.Dir(path)]; pass != nil && pass.seek >= 0 {
		return false
	}
	// Requeue long renders before the normal two-minute job deadline.
	if deadline, ok := j.ctx.Deadline(); ok && time.Until(deadline) < 30*time.Second {
		return false
	}
	for _, other := range m.jobs {
		if !other.started && other.priority < 2 {
			return false
		}
	}
	if j.published != nil {
		close(j.published)
		j.published = nil
	}
	delete(m.jobs, path)
	j.key, j.priority = next, 2
	m.jobs[next] = j
	return true
}

// encodeRun streams consecutive segments from one input seek. Only the current
// output is locked so a seek elsewhere can still run independently.
func (m *Manager) encodeRun(ctx context.Context, v *Video, p Profile, first, end int) error {
	dir := filepath.Join(v.Dir, p.ID)
	if validOutput(segmentPath(dir, first+1)) {
		return m.encodeFile(ctx, v, p, first, segmentPath(dir, first))
	}
	staging, err := os.MkdirTemp(dir, ".encoding-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	cap := m.encoder.detect(m.conf)
	hwDecode := cap.Encoder == "h264_vaapi" && !v.Source.HDR
	var stream *segmentStream
	defer func() {
		if stream != nil {
			stream.stop()
		}
	}()
	w, h := Dimensions(v.Source.Width, v.Source.Height, p.LongEdge)
	for i := first; i < end; {
		path := segmentPath(dir, i)
		unlock, err := fileLock(ctx, path+".lock", true, stream == nil)
		if err != nil {
			// Don't let FFmpeg keep filling staging while another process
			// owns the next segment. Reuse its result once it unlocks.
			if stream != nil {
				stream.stop()
				return m.encodeFile(ctx, v, p, i, path)
			}
			return err
		}
		if validOutput(path) {
			unlock()
			return nil
		}
		started := time.Now()
		if stream == nil {
			stream, err = m.startStream(ctx, v, p, first, end, staging, cap, hwDecode)
		}
		tmp := segmentPath(staging, i-first)
		duration := min(SegmentDuration, v.Source.Duration-float64(i)*SegmentDuration)
		if err == nil {
			err = stream.read(filepath.Base(tmp), duration, p.FrameRate(v.Source), i == end-1)
		}
		if err != nil {
			unlock()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if stream != nil {
				stream.stop()
				stream = nil
			}
			if hwDecode && i+1 < end {
				m.conf.Logger.Warn("continuous encode failed; retrying with software decoding", "media", v.Hash, "profile", p.ID, "segment", i, "error", err)
				hwDecode, first = false, i
				continue
			}
			m.conf.Logger.Warn("continuous encode failed; retrying segment independently", "media", v.Hash, "profile", p.ID, "segment", i, "error", err)
			return m.encodeFile(ctx, v, p, i, path)
		}
		err = ctx.Err()
		if err == nil {
			err = v.publish(tmp, path)
		}
		unlock()
		if err != nil {
			return err
		}
		if i == first {
			v.touch()
		}
		seconds := time.Since(started).Seconds()
		m.mu.Lock()
		m.lastEncodeSeconds = seconds
		m.lastEncodeSpeed = duration / seconds
		m.mu.Unlock()
		m.conf.Logger.Info("video encode completed", "media", v.Hash, "profile", p.ID, "segment", i, "resolution", fmt.Sprintf("%dx%d", w, h), "encoder", cap.Encoder, "continuous", true, "seconds", seconds, "speed", duration/seconds)
		i++
		next := segmentPath(dir, i)
		if i == end || validOutput(next) || !m.advanceRun(path, next) {
			break
		}
	}
	return nil
}

// FFmpeg writes a private HLS playlist to stdout. Only complete segments are
// renamed into the public cache. The existing VOD playlist stays unchanged.
type segmentStream struct {
	cmd    *exec.Cmd
	list   *bufio.Scanner
	stderr tailWriter
	cancel context.CancelFunc
}

func (m *Manager) startStream(ctx context.Context, v *Video, p Profile, first, end int, dir string, cap Capability, hwDecode bool) (*segmentStream, error) {
	start := float64(first) * SegmentDuration
	duration := min(v.Source.Duration, float64(end)*SegmentDuration) - start
	pattern := filepath.Join(strings.ReplaceAll(dir, "%", "%%"), "%06d.ts")
	args := encodeArgs(v.Source, p, start, duration, pattern, Settings(m.conf).Preset, cap, hwDecode, false)
	runCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(runCtx, "ffmpeg", args...)
	s := &segmentStream{cmd: cmd, cancel: cancel}
	cmd.Stderr = &s.stderr
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	s.list = bufio.NewScanner(out)
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	m.conf.Logger.Info("continuous video encode started", "media", v.Hash, "profile", p.ID, "first", first, "last", end-1, "encoder", cap.Encoder, "hardware_decode", hwDecode)
	return s, nil
}

func (s *segmentStream) stop() {
	s.cancel()
	if s.cmd.ProcessState == nil {
		_ = s.cmd.Wait()
	}
}

func (s *segmentStream) read(name string, duration, fps float64, last bool) error {
	var length float64
	for s.list.Scan() {
		line := s.list.Text()
		if value, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			length, _ = strconv.ParseFloat(strings.TrimSuffix(value, ","), 64)
		}
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		if line != name || length <= 0 || math.Abs(length-duration) > 1/fps+.001 {
			return fmt.Errorf("unexpected HLS segment %q (%.6fs), expected %s (%.6fs)", line, length, name, duration)
		}
		if !last {
			return nil
		}
		// The last file can also be emitted while FFmpeg is exiting on error.
		for s.list.Scan() {
			if s.list.Text() == "#EXTM3U" {
				return fmt.Errorf("unexpected extra HLS segment")
			}
		}
		break
	}
	if err := s.list.Err(); err != nil {
		return err
	}
	if err := s.cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(s.stderr.data)))
	}
	if length == 0 || !last {
		return fmt.Errorf("ffmpeg ended before segment %s", name)
	}
	return nil
}
