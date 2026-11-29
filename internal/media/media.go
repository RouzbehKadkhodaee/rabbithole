// Package media processes uploaded images before they are stored:
// oversized images are downscaled, photographs are recompressed, and
// opaque PNGs are converted to JPEG. This keeps the blog light for
// readers without the admin having to think about it.
package media

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // register GIF for DecodeConfig (validation)
	"image/jpeg"
	"image/png"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // register WebP for DecodeConfig (validation)
)

const (
	// Longest allowed edge for content images.
	maxDimension = 1600

	// JPEG quality for recompressed content images and avatars.
	jpegQuality = 82
	avatarSize  = 256

	// Refuse to decode images above this pixel count into memory.
	maxPixels = 40_000_000 // 40 megapixels
)

var formatForExt = map[string]string{
	".jpg": "jpeg", ".jpeg": "jpeg", ".png": "png", ".gif": "gif", ".webp": "webp",
}

// VideoKind reports whether the first bytes of a file look like an MP4
// or WebM container, so a renamed file cannot masquerade as a video.
func VideoKind(head []byte) string {
	switch {
	case len(head) >= 8 && string(head[4:8]) == "ftyp":
		return "mp4"
	case len(head) >= 4 && head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3:
		return "webm"
	}
	return ""
}

// Result describes what ProcessImage decided to do with an upload.
type Result struct {
	// Data is the bytes to store; Ext is the file extension to use
	// ("" means "same as the original file").
	Data               []byte
	Ext                string
	OrigW, OrigH       int
	NewW, NewH         int
	Resized, Reencoded bool
}

// ProcessImage takes raw image bytes (plus their original extension)
// and returns the bytes to store.
//
//   - GIFs and WebPs are passed through untouched (animation, and no
//     stdlib encoder for WebP).
//   - Anything larger than maxDimension on its long edge is downscaled
//     with a high-quality filter.
//   - JPEGs are re-encoded at jpegQuality when that saves space.
//   - Opaque PNGs (typically photos that were saved as PNG) become
//     JPEG, which is far smaller. PNGs with transparency stay PNG.
func ProcessImage(data []byte, ext string) (Result, error) {
	res := Result{}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return res, fmt.Errorf("cannot decode image: %w", err)
	}
	res.OrigW, res.OrigH = cfg.Width, cfg.Height
	res.NewW, res.NewH = cfg.Width, cfg.Height

	// The bytes must really be the image type the extension claims.
	if formatForExt[strings.ToLower(ext)] != format {
		return res, fmt.Errorf("file content (%s) does not match its extension (%s)", format, ext)
	}

	// Guard against decompression bombs: refuse to decode absurdly
	// large images into memory.
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return res, fmt.Errorf("image is too large (%d megapixels)", cfg.Width*cfg.Height/1_000_000)
	}

	// Pass-through formats (animation, and no stdlib WebP encoder): they
	// are validated above but stored exactly as uploaded.
	if format == "gif" || format == "webp" {
		res.Data = data
		return res, nil
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return res, fmt.Errorf("cannot decode image: %w", err)
	}

	if resized, ok := resizeDown(img); ok {
		img = resized
		res.Resized = true
		b := img.Bounds()
		res.NewW, res.NewH = b.Dx(), b.Dy()
	}

	// An opaque PNG is almost always a photo that got saved in the
	// wrong format; JPEG is dramatically smaller for those. Images
	// with real transparency must stay PNG.
	var (
		buf    bytes.Buffer
		outExt string
	)
	switch {
	case format == "png" && opaque(img):
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality})
		outExt = ".jpg"
	case format == "png":
		err = png.Encode(&buf, img)
		outExt = ".png"
	default:
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality})
		outExt = ".jpg"
	}
	if err != nil {
		return res, err
	}

	// Only swap in the re-encoded version when it actually helps.
	if res.Resized || len(buf.Bytes()) < len(data) {
		res.Data, res.Ext, res.Reencoded = buf.Bytes(), outExt, true
	} else {
		res.Data = data
	}

	return res, nil
}

// ProcessAvatar center-crops an image to a square and scales it down
// to a small JPEG suitable for the navigation bar.
func ProcessAvatar(data []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot decode image: %w", err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, fmt.Errorf("image is too large (%d megapixels)", cfg.Width*cfg.Height/1_000_000)
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot decode image: %w", err)
	}

	// Center square crop.
	b := img.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	square := image.NewRGBA(image.Rect(0, 0, side, side))
	white := image.NewUniform(color.White)
	draw.Draw(square, square.Bounds(), white, image.Point{}, draw.Src)
	draw.Draw(square, square.Bounds(), img,
		image.Point{X: b.Min.X + (b.Dx()-side)/2, Y: b.Min.Y + (b.Dy()-side)/2}, draw.Over)

	// Scale to avatarSize.
	small := image.NewRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	xdraw.CatmullRom.Scale(small, small.Bounds(), square, square.Bounds(), xdraw.Over, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// resizeDown scales an image so its long edge is at most maxDimension.
// The second return value reports whether a resize happened.
func resizeDown(m image.Image) (image.Image, bool) {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()

	long := w
	if h > long {
		long = h
	}
	if long <= maxDimension {
		return m, false
	}

	scale := float64(maxDimension) / float64(long)
	nw := int(float64(w)*scale + 0.5)
	nh := int(float64(h)*scale + 0.5)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), m, b, xdraw.Over, nil)

	return dst, true
}

// opaque reports whether every pixel is fully opaque.
func opaque(m image.Image) bool {
	b := m.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := m.At(x, y).RGBA(); a < 0xffff {
				return false
			}
		}
	}
	return true
}
