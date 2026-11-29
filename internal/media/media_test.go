package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func makePNG(w, h int, alpha uint8) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 120, A: alpha})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestProcessImageAndVariants(t *testing.T) {
	// 1800x1200 opaque PNG -> downscaled to 1600x1067 JPEG
	raw := makePNG(1800, 1200, 255)
	res, err := ProcessImage(raw, ".png")
	if err != nil {
		t.Fatalf("ProcessImage failed: %v", err)
	}
	if res.Ext != ".jpg" || res.NewW != 1600 || res.NewH != 1067 || !res.Resized {
		t.Fatalf("unexpected result: ext=%s %dx%d resized=%v", res.Ext, res.NewW, res.NewH, res.Resized)
	}

	variants := GenerateVariants(res.Data, res.Ext, res.NewW)
	seen := map[string]bool{}
	for _, v := range variants {
		seen[v.Suffix] = true
	}
	for _, want := range []string{"-480.jpg", "-800.jpg", "-1200.jpg"} {
		if !seen[want] {
			t.Errorf("missing variant %s (got %+v)", want, seen)
		}
	}
	if seen["-1600.jpg"] {
		t.Error("should not duplicate 1600 variant when main image is already 1600px wide")
	}
	if HasWebPEncoder() && !seen[".webp"] {
		t.Log("webp variant skipped (might be larger than tiny synthetic image)")
	}
}

func TestTransparentPNGPreserved(t *testing.T) {
	raw := makePNG(100, 100, 128)
	res, err := ProcessImage(raw, ".png")
	if err != nil {
		t.Fatal(err)
	}
	if res.Ext == ".jpg" {
		t.Fatal("transparent PNG should not become JPEG")
	}
}

func TestProcessAvatarAndVideoKind(t *testing.T) {
	raw := makePNG(400, 200, 255)
	av, err := ProcessAvatar(raw)
	if err != nil {
		t.Fatal(err)
	}
	cfg, fmtName, err := image.DecodeConfig(bytes.NewReader(av))
	if err != nil || fmtName != "jpeg" || cfg.Width != avatarSize || cfg.Height != avatarSize {
		t.Fatalf("avatar = %dx%d %s (%v)", cfg.Width, cfg.Height, fmtName, err)
	}

	if VideoKind([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}) != "mp4" {
		t.Fatal("failed mp4 detection")
	}
	if VideoKind([]byte{0x1A, 0x45, 0xDF, 0xA3, 0, 0, 0, 0}) != "webm" {
		t.Fatal("failed webm detection")
	}
	if VideoKind([]byte("#!/bin/sh")) != "" {
		t.Fatal("accepted non-video")
	}
}
