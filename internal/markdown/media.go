package markdown

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	imgTagRe   = regexp.MustCompile(`<img\b[^>]*>`)
	videoSrcRe = regexp.MustCompile(`(<video\b[^>]*\ssrc=")(/media/([^"]+))(")`)
	srcAttrRe  = regexp.MustCompile(`\ssrc="([^"]+)"`)
	widthAttr  = regexp.MustCompile(`\swidth="(\d+)"`)

	variantWidths = []int{480, 800, 1200, 1600}
)

// RewriteMedia rewrites /media/<name> URLs to publicURL (when configured) and
// upgrades eligible <img> tags into responsive <picture> elements with WebP and
// srcset variants when hasAsset reports that those variants exist in storage.
func RewriteMedia(h string, publicURL string, hasAsset func(name string) bool) string {
	publicURL = strings.TrimRight(publicURL, "/")
	return RewriteMediaURLs(h, func(name string) string {
		if publicURL != "" {
			return publicURL + "/" + name
		}
		return "/media/" + name
	}, hasAsset)
}

// RewriteMediaURLs resolves each object independently so draft files can be
// served locally while already published objects use a CDN.
func RewriteMediaURLs(h string, rewrite func(string) string, hasAsset func(string) bool) string {

	if strings.Contains(h, "<video") {
		h = videoSrcRe.ReplaceAllStringFunc(h, func(m string) string {
			sub := videoSrcRe.FindStringSubmatch(m)
			if len(sub) != 5 {
				return m
			}
			return sub[1] + rewrite(sub[3]) + sub[4]
		})
	}

	if !strings.Contains(h, "<img") {
		return h
	}

	return imgTagRe.ReplaceAllStringFunc(h, func(tag string) string {
		sm := srcAttrRe.FindStringSubmatch(tag)
		if len(sm) < 2 {
			return tag
		}
		src := sm[1]
		if !strings.HasPrefix(src, "/media/") {
			return tag
		}

		name := strings.TrimPrefix(src, "/media/")
		ext := strings.ToLower(path.Ext(name))
		base := strings.TrimSuffix(name, path.Ext(name))

		origW := 1600
		if wm := widthAttr.FindStringSubmatch(tag); len(wm) == 2 {
			if parsed, err := strconv.Atoi(wm[1]); err == nil && parsed > 0 {
				origW = parsed
			}
		}

		var fallbackParts []string
		var webpParts []string
		seenW := map[int]bool{}

		if hasAsset != nil && (ext == ".jpg" || ext == ".jpeg" || ext == ".png") {
			for _, w := range variantWidths {
				vName := fmt.Sprintf("%s-%d%s", base, w, ext)
				if hasAsset(vName) {
					fallbackParts = append(fallbackParts, fmt.Sprintf("%s %dw", rewrite(vName), w))
					seenW[w] = true
				}
				wName := fmt.Sprintf("%s-%d.webp", base, w)
				if hasAsset(wName) {
					webpParts = append(webpParts, fmt.Sprintf("%s %dw", rewrite(wName), w))
				}
			}

			if len(fallbackParts) > 0 && !seenW[origW] {
				fallbackParts = append(fallbackParts, fmt.Sprintf("%s %dw", rewrite(name), origW))
			}

			if hasAsset(base + ".webp") {
				webpParts = append(webpParts, fmt.Sprintf("%s %dw", rewrite(base+".webp"), origW))
			}
		}

		newTag := strings.Replace(tag, `src="`+src+`"`, `src="`+rewrite(name)+`"`, 1)

		if len(fallbackParts) == 0 && len(webpParts) == 0 {
			return newTag
		}

		const sizes = "(max-width: 720px) 100vw, 704px"
		if len(fallbackParts) > 1 {
			sortByWidth(fallbackParts)
			newTag = strings.Replace(newTag, "<img ", `<img srcset="`+strings.Join(fallbackParts, ", ")+`" sizes="`+sizes+`" `, 1)
		}

		if len(webpParts) > 0 {
			sortByWidth(webpParts)
			return `<picture><source type="image/webp" srcset="` + strings.Join(webpParts, ", ") + `" sizes="` + sizes + `">` + newTag + `</picture>`
		}

		return newTag
	})
}

func sortByWidth(entries []string) {
	sort.Slice(entries, func(i, j int) bool {
		return widthOfEntry(entries[i]) < widthOfEntry(entries[j])
	})
}

func widthOfEntry(e string) int {
	idx := strings.LastIndexByte(e, ' ')
	if idx < 0 {
		return 0
	}
	wStr := strings.TrimSuffix(e[idx+1:], "w")
	w, _ := strconv.Atoi(wStr)
	return w
}
