// Package imageio decodes uploaded images, downscales them to a bounded
// max-edge, and re-encodes them as PNG. Single entry point: Process.
//
// The output is always PNG. JPEG/WebP would compress photos better, but a
// pure-Go WebP encoder is not in the standard ecosystem and pulling CGO
// or a less-maintained encoder is not worth it for v1; brand logos and
// avatars are not photographic in practice.
//
// Input is restricted by MIME sniff (first 512 bytes) before decoding so
// the decoder is never asked to interpret an arbitrarily-typed blob.
// Decode itself uses the standard library plus golang.org/x/image/webp
// (blank-imported here so callers don't need to know).
package imageio

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"

	// Blank-imported decoders. image.Decode dispatches on magic bytes;
	// these imports register the formats it can recognise.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"

	"golang.org/x/image/draw"
)

// MaxUploadBytes is the hard ceiling on raw bytes accepted from the
// network. Anything larger is rejected without decoding.
const MaxUploadBytes = 2 << 20 // 2 MiB

// Recommended max-edge constants for the two use-cases.
const (
	AvatarMaxEdge = 512
	LogoMaxEdge   = 1024
)

// Allowed input MIME types. Output is always image/png regardless.
var allowedMIMEs = map[string]struct{}{
	"image/png":  {},
	"image/jpeg": {},
	"image/gif":  {},
	"image/webp": {},
}

// Sentinels. Handlers map these to HTTP status codes:
//
//	ErrTooLarge          → 413 Payload Too Large
//	ErrUnsupportedMIME   → 415 Unsupported Media Type
//	ErrDecode            → 422 Unprocessable Entity
var (
	ErrTooLarge        = errors.New("imageio: input exceeds size limit")
	ErrUnsupportedMIME = errors.New("imageio: unsupported image type")
	ErrDecode          = errors.New("imageio: decode failed")
)

// Result is the re-encoded image plus its metadata. The MIME is always
// "image/png" — callers may rely on that. SHA256 is over Bytes.
type Result struct {
	Bytes  []byte
	MIME   string
	Width  int
	Height int
	SHA256 [32]byte
}

// Size returns the byte length of the encoded payload.
func (r Result) Size() int { return len(r.Bytes) }

// Process reads up to MaxUploadBytes from r, validates the MIME, decodes
// the image, downscales it to fit within maxEdge×maxEdge while preserving
// aspect ratio, re-encodes as PNG, and returns the result. maxEdge ≤ 0 is
// treated as "no resize" (decode + re-encode only).
func Process(r io.Reader, maxEdge int) (Result, error) {
	raw, err := readCapped(r, MaxUploadBytes)
	if err != nil {
		return Result{}, err
	}

	mime := http.DetectContentType(raw)
	if _, ok := allowedMIMEs[mime]; !ok {
		return Result{}, fmt.Errorf("%w: %s", ErrUnsupportedMIME, mime)
	}

	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrDecode, err)
	}

	dst := scaleToMaxEdge(src, maxEdge)

	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, dst); err != nil {
		// Encoding a successfully-decoded image to PNG should not fail
		// under normal circumstances; surface as decode-class so the
		// caller still maps to 422.
		return Result{}, fmt.Errorf("%w: encode: %v", ErrDecode, err)
	}

	out := buf.Bytes()
	bounds := dst.Bounds()
	return Result{
		Bytes:  out,
		MIME:   "image/png",
		Width:  bounds.Dx(),
		Height: bounds.Dy(),
		SHA256: sha256.Sum256(out),
	}, nil
}

// readCapped reads up to max+1 bytes; if the (max+1)-th byte exists, the
// input is over the limit and ErrTooLarge is returned. Otherwise returns
// the bytes actually read.
func readCapped(r io.Reader, max int) ([]byte, error) {
	buf, err := io.ReadAll(io.LimitReader(r, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(buf) > max {
		return nil, ErrTooLarge
	}
	return buf, nil
}

// scaleToMaxEdge returns src itself when no resize is needed; otherwise an
// RGBA image scaled with Catmull-Rom interpolation. Aspect ratio preserved.
func scaleToMaxEdge(src image.Image, maxEdge int) image.Image {
	if maxEdge <= 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxEdge && h <= maxEdge {
		return src
	}
	var nw, nh int
	if w >= h {
		nw = maxEdge
		nh = int(float64(h) * float64(maxEdge) / float64(w))
		if nh < 1 {
			nh = 1
		}
	} else {
		nh = maxEdge
		nw = int(float64(w) * float64(maxEdge) / float64(h))
		if nw < 1 {
			nw = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}
