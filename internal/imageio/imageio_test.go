package imageio

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestProcess_AcceptsStandardFormats(t *testing.T) {
	cases := []struct {
		name string
		buf  []byte
	}{
		{"png", encodePNG(t, 320, 240)},
		{"jpeg", encodeJPEG(t, 320, 240)},
		{"gif", encodeGIF(t, 320, 240)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Process(bytes.NewReader(tc.buf), 0)
			if err != nil {
				t.Fatalf("Process: %v", err)
			}
			if out.MIME != "image/png" {
				t.Fatalf("output mime = %q, want image/png", out.MIME)
			}
			if out.Width != 320 || out.Height != 240 {
				t.Fatalf("dims = %dx%d, want 320x240", out.Width, out.Height)
			}
			if out.Size() == 0 {
				t.Fatal("empty output bytes")
			}
		})
	}
}

func TestProcess_DownscalesToMaxEdge(t *testing.T) {
	// 1200x600 → maxEdge 500 → 500x250 (preserves aspect, longest side wins)
	src := encodePNG(t, 1200, 600)
	out, err := Process(bytes.NewReader(src), 500)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if out.Width != 500 || out.Height != 250 {
		t.Fatalf("dims = %dx%d, want 500x250", out.Width, out.Height)
	}
}

func TestProcess_LeavesAlreadySmallImagesAlone(t *testing.T) {
	// 100x100 with maxEdge=500 → still 100x100.
	src := encodePNG(t, 100, 100)
	out, err := Process(bytes.NewReader(src), 500)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if out.Width != 100 || out.Height != 100 {
		t.Fatalf("dims = %dx%d, want 100x100", out.Width, out.Height)
	}
}

func TestProcess_TallerThanWideHonoursMaxEdge(t *testing.T) {
	// 200x800 → maxEdge 400 → 100x400.
	src := encodePNG(t, 200, 800)
	out, err := Process(bytes.NewReader(src), 400)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if out.Width != 100 || out.Height != 400 {
		t.Fatalf("dims = %dx%d, want 100x400", out.Width, out.Height)
	}
}

func TestProcess_RejectsOversize(t *testing.T) {
	big := bytes.Repeat([]byte{0x00}, MaxUploadBytes+1)
	_, err := Process(bytes.NewReader(big), 0)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestProcess_RejectsUnsupportedMIME(t *testing.T) {
	// Plain text gets sniffed as text/plain.
	_, err := Process(strings.NewReader("not an image, just text\n"), 0)
	if !errors.Is(err, ErrUnsupportedMIME) {
		t.Fatalf("err = %v, want ErrUnsupportedMIME", err)
	}
}

func TestProcess_RejectsCorruptPayload(t *testing.T) {
	// Valid PNG magic but truncated/garbage body — sniff passes, decode fails.
	buf := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 'g', 'a', 'r', 'b'}
	_, err := Process(bytes.NewReader(buf), 0)
	if !errors.Is(err, ErrDecode) {
		t.Fatalf("err = %v, want ErrDecode", err)
	}
}

func TestProcess_SHA256IsStableAcrossRuns(t *testing.T) {
	src := encodePNG(t, 200, 200)
	a, err := Process(bytes.NewReader(src), 100)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Process(bytes.NewReader(src), 100)
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 != b.SHA256 {
		t.Fatalf("sha256 differs across runs: %x vs %x", a.SHA256, b.SHA256)
	}
	if !bytes.Equal(a.Bytes, b.Bytes) {
		t.Fatal("encoded bytes differ across runs (encoder is non-deterministic?)")
	}
}

// --- fixtures -------------------------------------------------------------

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, color.RGBA{R: 200, G: 50, B: 100, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func encodeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, color.RGBA{R: 50, G: 100, B: 200, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	return buf.Bytes()
}

func encodeGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, color.RGBA{R: 100, G: 200, B: 50, A: 255})
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("gif encode: %v", err)
	}
	return buf.Bytes()
}

func fill(img *image.RGBA, c color.RGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}
