package media

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os/exec"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// VariantWidths are the responsive image widths generated on upload.
var VariantWidths = []int{480, 800, 1200, 1600}

// Variant represents a generated resized or WebP copy of an uploaded image.
type Variant struct {
	Suffix string // e.g. "-800.jpg", ".webp", "-800.webp"
	Ext    string
	Width  int
	Data   []byte
}

var cwebpPath, _ = exec.LookPath("cwebp")

// HasWebPEncoder reports whether cwebp is available on PATH.
func HasWebPEncoder() bool {
	return cwebpPath != ""
}

// GenerateVariants produces responsive resized variants (480/800/1200/1600
// smaller than Orig) and WebP alternatives (when cwebp is installed).
func GenerateVariants(data []byte, ext string, width int) []Variant {
	ext = strings.ToLower(ext)
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" {
		return nil
	}
	if ext == ".jpeg" {
		ext = ".jpg"
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	if width <= 0 {
		width = w
	}

	var variants []Variant

	// WebP of the main size.
	if HasWebPEncoder() {
		if wp, err := encodeWebP(data); err == nil && len(wp) > 0 && len(wp) < len(data) {
			variants = append(variants, Variant{
				Suffix: ".webp",
				Ext:    ".webp",
				Width:  w,
				Data:   wp,
			})
		}
	}

	for _, targetW := range VariantWidths {
		if targetW >= w {
			continue
		}
		targetH := int(float64(h)*float64(targetW)/float64(w) + 0.5)
		if targetH < 1 {
			targetH = 1
		}

		dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)

		var buf bytes.Buffer
		if ext == ".png" {
			err = png.Encode(&buf, dst)
		} else {
			err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jpegQuality})
		}
		if err != nil {
			continue
		}

		vData := buf.Bytes()
		variants = append(variants, Variant{
			Suffix: fmt.Sprintf("-%d%s", targetW, ext),
			Ext:    ext,
			Width:  targetW,
			Data:   vData,
		})

		if HasWebPEncoder() {
			if wp, err := encodeWebP(vData); err == nil && len(wp) > 0 && len(wp) < len(vData) {
				variants = append(variants, Variant{
					Suffix: fmt.Sprintf("-%d.webp", targetW),
					Ext:    ".webp",
					Width:  targetW,
					Data:   wp,
				})
			}
		}
	}

	return variants
}

func encodeWebP(src []byte) ([]byte, error) {
	cmd := exec.Command(cwebpPath, "-quiet", "-q", "82", "-o", "-", "--", "-")
	cmd.Stdin = bytes.NewReader(src)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
