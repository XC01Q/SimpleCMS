package cms

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/simplecms/simplecms/internal/domain"
)

const (
	// MaxUploadBytes restricts uploaded images to 5 MB by default.
	MaxUploadBytes    = 5 << 20
	minUploadBytes    = 64 << 10
	maxUploadBytesCap = 50 << 20
	maxImageWidth     = 1600
	maxImageHeight    = 1600
	maxImageDim       = 8192
	maxImagePixels    = 25_000_000
)

// MediaService handles validated image uploads, resizing, and Floyd-Steinberg dithering.
type MediaService struct {
	repo           domain.MediaRepository
	mediaDir       string
	mu             sync.RWMutex
	maxUploadBytes int64
}

// NewMediaService creates a MediaService and ensures mediaDir exists.
func NewMediaService(repo domain.MediaRepository, mediaDir string) (*MediaService, error) {
	if mediaDir == "" {
		mediaDir = "./data/media"
	}
	if err := os.MkdirAll(mediaDir, 0o750); err != nil {
		return nil, fmt.Errorf("create media directory: %w", err)
	}
	return &MediaService{
		repo:           repo,
		mediaDir:       mediaDir,
		maxUploadBytes: MaxUploadBytes,
	}, nil
}

// SetMaxUploadBytes configures the maximum upload size in bytes, clamped to [64 KiB, 50 MiB].
func (s *MediaService) SetMaxUploadBytes(n int64) {
	if n < minUploadBytes {
		n = minUploadBytes
	}
	if n > maxUploadBytesCap {
		n = maxUploadBytesCap
	}
	s.mu.Lock()
	s.maxUploadBytes = n
	s.mu.Unlock()
}

// MaxUploadBytes returns the configured maximum upload size in bytes.
func (s *MediaService) MaxUploadBytes() int64 {
	s.mu.RLock()
	n := s.maxUploadBytes
	s.mu.RUnlock()
	if n <= 0 {
		return MaxUploadBytes
	}
	return n
}

// MediaDir returns the configured media storage directory.
func (s *MediaService) MediaDir() string {
	return s.mediaDir
}

// Upload validates magic bytes, decodes the image, resizes if oversized, and optionally generates a dithered PNG.
func (s *MediaService) Upload(ctx context.Context, originalName string, r io.Reader, applyDither bool) (*domain.Media, error) {
	return s.UploadForUser(ctx, originalName, r, applyDither, 0)
}

// UploadForUser records the authenticated uploader together with the file metadata.
func (s *MediaService) UploadForUser(ctx context.Context, originalName string, r io.Reader, applyDither bool, uploaderID int64) (*domain.Media, error) {
	limit := s.MaxUploadBytes()
	limited := io.LimitReader(r, limit+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read upload: %w", err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: empty file", domain.ErrValidation)
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%w: file exceeds %d-byte upload limit", domain.ErrValidation, limit)
	}

	mimeType := http.DetectContentType(raw)
	ext, ok := allowedImageExt(mimeType)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported file type %q (allowed: png, jpeg, gif)", domain.ErrValidation, mimeType)
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid image header: %v", domain.ErrValidation, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDim || cfg.Height > maxImageDim || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, fmt.Errorf("%w: image dimensions %dx%d exceed safety limits", domain.ErrValidation, cfg.Width, cfg.Height)
	}

	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid image payload: %v", domain.ErrValidation, err)
	}

	img = resizeToFit(img, maxImageWidth, maxImageHeight)
	bounds := img.Bounds()
	id := uuid.NewString()
	storedName := id + ext

	storedPath := filepath.Join(s.mediaDir, storedName)
	var encodedBuf bytes.Buffer
	switch ext {
	case ".jpg":
		if err := jpeg.Encode(&encodedBuf, img, &jpeg.Options{Quality: 88}); err != nil {
			return nil, fmt.Errorf("encode jpeg: %w", err)
		}
	default:
		// Normalize PNG and GIF stills as PNG after decoding to strip any trailing polyglot payloads.
		if ext == ".gif" {
			ext = ".png"
			storedName = id + ext
			storedPath = filepath.Join(s.mediaDir, storedName)
			mimeType = "image/png"
		}
		if err := png.Encode(&encodedBuf, img); err != nil {
			return nil, fmt.Errorf("encode png: %w", err)
		}
	}

	if err := os.WriteFile(storedPath, encodedBuf.Bytes(), 0o600); err != nil {
		return nil, fmt.Errorf("write media file: %w", err)
	}

	var ditheredName string
	if applyDither {
		dithered := ApplyFloydSteinbergDither(img)
		ditheredName = id + "_dither.png"
		ditheredPath := filepath.Join(s.mediaDir, ditheredName)
		var dBuf bytes.Buffer
		if err := png.Encode(&dBuf, dithered); err != nil {
			_ = os.Remove(storedPath)
			return nil, fmt.Errorf("encode dithered png: %w", err)
		}
		if err := os.WriteFile(ditheredPath, dBuf.Bytes(), 0o600); err != nil {
			_ = os.Remove(storedPath)
			return nil, fmt.Errorf("write dithered file: %w", err)
		}
	}

	media := &domain.Media{
		UploaderID:   uploaderID,
		ID:           id,
		OriginalName: filepath.Base(strings.TrimSpace(originalName)),
		StoredName:   storedName,
		DitheredName: ditheredName,
		MimeType:     mimeType,
		SizeBytes:    int64(encodedBuf.Len()),
		Width:        bounds.Dx(),
		Height:       bounds.Dy(),
		CreatedAt:    time.Now().UTC(),
	}
	if media.OriginalName == "." || media.OriginalName == "" {
		media.OriginalName = storedName
	}

	if err := s.repo.Create(ctx, media); err != nil {
		_ = os.Remove(storedPath)
		if ditheredName != "" {
			_ = os.Remove(filepath.Join(s.mediaDir, ditheredName))
		}
		return nil, err
	}

	return media, nil
}

// List returns all uploaded media metadata ordered newest first.
func (s *MediaService) List(ctx context.Context) ([]domain.Media, error) {
	return s.repo.List(ctx)
}

// ListByUploader limits the author picker to files uploaded by this account.
func (s *MediaService) ListByUploader(ctx context.Context, userID int64) ([]domain.Media, error) {
	if userID <= 0 {
		return nil, domain.ErrForbidden
	}
	return s.repo.ListByUploader(ctx, userID)
}

// GetByID retrieves a media record by ID.
func (s *MediaService) GetByID(ctx context.Context, id string) (*domain.Media, error) {
	return s.repo.GetByID(ctx, id)
}

// IsMediaPubliclyAccessible reports whether mediaID may be served to anonymous visitors.
func (s *MediaService) IsMediaPubliclyAccessible(ctx context.Context, mediaID string) (bool, error) {
	return s.repo.IsMediaPubliclyAccessible(ctx, mediaID)
}

// Delete removes the media record and its files from disk.
func (s *MediaService) Delete(ctx context.Context, id string) error {
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	if m.StoredName != "" {
		_ = os.Remove(filepath.Join(s.mediaDir, filepath.Base(m.StoredName)))
	}
	if m.DitheredName != "" {
		_ = os.Remove(filepath.Join(s.mediaDir, filepath.Base(m.DitheredName)))
	}
	return nil
}

// DeleteIfUnreferenced removes the media record and its disk files only when nothing references mediaID.
func (s *MediaService) DeleteIfUnreferenced(ctx context.Context, mediaID string) error {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" {
		return nil
	}
	referenced, err := s.repo.IsMediaReferenced(ctx, mediaID)
	if err != nil {
		return err
	}
	if referenced {
		return nil
	}
	if err := s.Delete(ctx, mediaID); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	return nil
}

// FilePath safely resolves a stored filename within mediaDir.
func (s *MediaService) FilePath(name string) (string, error) {
	clean := filepath.Base(name)
	if clean == "." || clean == ".." || clean == "" || clean != name {
		return "", fmt.Errorf("%w: invalid media filename", domain.ErrValidation)
	}
	return filepath.Join(s.mediaDir, clean), nil
}

func allowedImageExt(mimeType string) (string, bool) {
	switch mimeType {
	case "image/png":
		return ".png", true
	case "image/jpeg":
		return ".jpg", true
	case "image/gif":
		return ".gif", true
	default:
		return "", false
	}
}

func resizeToFit(src image.Image, maxW, maxH int) image.Image {
	b := src.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 || (w <= maxW && h <= maxH) {
		return src
	}
	var newW, newH int
	if int64(w)*int64(maxH) >= int64(h)*int64(maxW) {
		newW = maxW
		newH = int((int64(h) * int64(newW)) / int64(w))
	} else {
		newH = maxH
		newW = int((int64(w) * int64(newH)) / int64(h))
	}
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	for y := 0; y < newH; y++ {
		srcY := b.Min.Y + (y*h)/newH
		for x := 0; x < newW; x++ {
			srcX := b.Min.X + (x*w)/newW
			dst.Set(x, y, src.At(srcX, srcY))
		}
	}
	return dst
}

// ApplyFloydSteinbergDither converts an image into a 4-level crisp monochrome pixel-art PNG via Floyd-Steinberg error diffusion.
func ApplyFloydSteinbergDither(src image.Image) image.Image {
	b := src.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 {
		return image.NewGray(image.Rect(0, 0, 1, 1))
	}

	// Composite onto a dark #161618 background to handle alpha cleanly.
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), &image.Uniform{C: color.RGBA{R: 22, G: 22, B: 24, A: 255}}, image.Point{}, draw.Src)
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Over)

	lum := make([]float64, w*h)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			c := rgba.RGBAAt(x, y)
			lum[row+x] = 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
		}
	}

	out := image.NewGray(image.Rect(0, 0, w, h))
	palette := [4]float64{0, 85, 170, 255}

	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			idx := row + x
			oldVal := lum[idx]
			newVal := nearestLevel(oldVal, palette[:])
			out.SetGray(x, y, color.Gray{Y: uint8(newVal)})
			errVal := oldVal - newVal

			if x+1 < w {
				lum[idx+1] += errVal * (7.0 / 16.0)
			}
			if y+1 < h {
				nextRow := row + w
				if x-1 >= 0 {
					lum[nextRow+x-1] += errVal * (3.0 / 16.0)
				}
				lum[nextRow+x] += errVal * (5.0 / 16.0)
				if x+1 < w {
					lum[nextRow+x+1] += errVal * (1.0 / 16.0)
				}
			}
		}
	}
	return out
}

func nearestLevel(v float64, levels []float64) float64 {
	if v < 0 {
		v = 0
	}
	if v > 255 {
		v = 255
	}
	best := levels[0]
	bestDiff := absFloat(v - best)
	for _, lv := range levels[1:] {
		if d := absFloat(v - lv); d < bestDiff {
			best = lv
			bestDiff = d
		}
	}
	return best
}

func absFloat(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
