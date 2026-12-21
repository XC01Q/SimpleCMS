package cms_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func buildFakeHugePNG(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	_ = binary.Write(&buf, binary.BigEndian, uint32(13))
	buf.WriteString("IHDR")
	buf.Write(ihdr)
	crc := crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr...))
	_ = binary.Write(&buf, binary.BigEndian, crc)
	return buf.Bytes()
}

func TestMediaUploadRejectsOversizedHeaderAndCapsHeight(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	mediaSvc, err := cms.NewMediaService(sqlite.NewMediaRepo(db), t.TempDir())
	if err != nil {
		t.Fatalf("new media service: %v", err)
	}

	// 1. Decompression bomb header (9000x9000) must be rejected before image.Decode.
	huge := buildFakeHugePNG(9000, 9000)
	if _, err := mediaSvc.Upload(ctx, "bomb.png", bytes.NewReader(huge), true); err == nil {
		t.Fatal("expected 9000x9000 PNG upload to be rejected")
	}

	// 2. Ultra-tall image (1600x2400) must be resized so height <= 1600.
	tall := image.NewRGBA(image.Rect(0, 0, 1600, 2400))
	var tallBuf bytes.Buffer
	if err := png.Encode(&tallBuf, tall); err != nil {
		t.Fatalf("encode tall png: %v", err)
	}
	m, err := mediaSvc.Upload(ctx, "tall.png", bytes.NewReader(tallBuf.Bytes()), false)
	if err != nil {
		t.Fatalf("upload tall png: %v", err)
	}
	if m.Height > 1600 || m.Width > 1600 {
		t.Fatalf("expected resized dimensions <= 1600x1600, got %dx%d", m.Width, m.Height)
	}
}
