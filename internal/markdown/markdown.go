// Package markdown turns stored post bodies into safe HTML.
//
// A body is either HTML produced by the block editor (it starts with
// "<") or Markdown (older posts, or pasted text). Whatever the source,
// the result always passes through an allow-list sanitizer, so nothing
// an author types, pastes or imports can ever inject script, event
// handlers, arbitrary iframes or styles into a published page.
package markdown

import (
	"bytes"
	stdhtml "html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

var converter = goldmark.New(
	// GFM: tables, ~~strikethrough~~, task lists and bare-URL linking.
	goldmark.WithExtensions(extension.GFM),
	// Raw HTML is allowed through goldmark on purpose: the sanitizer
	// below is the single place that decides what is safe.
	goldmark.WithRendererOptions(html.WithUnsafe()),
)

var (
	youtubeID = `([A-Za-z0-9_-]{5,20})`

	// A paragraph holding nothing but a YouTube link becomes a player.
	youtubeLink = regexp.MustCompile(
		`<p><a href="https?://(?:www\.)?(?:youtube\.com/(?:watch\?v=|shorts/)|youtu\.be/)` + youtubeID + `[^"]*"[^>]*>[^<]*</a></p>`)

	// ![clip](/media/clip.mp4) renders as a native video element.
	videoImage = regexp.MustCompile(`(?i)<img[^>]*\ssrc="(/media/[A-Za-z0-9._-]+\.(?:mp4|webm))"[^>]*>`)

	emptyCaption = regexp.MustCompile(`<figcaption>\s*</figcaption>`)

	htmlTags       = regexp.MustCompile(`<[^>]*>`)
	firstParagraph = regexp.MustCompile(`(?s)<p(?:\s[^>]*)?>(.*?)</p>`)
)

var policy = newPolicy()

func newPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()

	p.AllowElements(
		"p", "br", "hr", "h1", "h2", "h3", "h4",
		"blockquote", "pre", "code", "ul", "ol", "li",
		"strong", "em", "b", "i", "u", "s", "del", "mark", "sub", "sup",
		"figure", "figcaption", "aside",
		"table", "thead", "tbody", "tr", "th", "td",
		"details", "summary",
	)

	// Links: only http(s) and mailto, always safe to open.
	p.AllowURLSchemes("http", "https", "mailto")
	p.AllowRelativeURLs(true)
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("title").OnElements("a", "img")
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)

	// Images: uploaded files or https URLs. No data: URIs.
	p.AllowAttrs("src").Matching(regexp.MustCompile(`^(/media/[A-Za-z0-9._-]+|https://[^\s"'<>]+)$`)).OnElements("img")
	p.AllowAttrs("alt").OnElements("img")
	p.AllowAttrs("width", "height").Matching(regexp.MustCompile(`^[0-9]{1,5}$`)).OnElements("img", "video")

	// Video: only files uploaded through the admin.
	p.AllowElements("video")
	p.AllowAttrs("src").Matching(regexp.MustCompile(`^/media/[A-Za-z0-9._-]+\.(mp4|webm)$`)).OnElements("video")
	p.AllowAttrs("controls").Matching(regexp.MustCompile(`^(controls)?$`)).OnElements("video")
	p.AllowAttrs("preload").Matching(regexp.MustCompile(`^(none|metadata)$`)).OnElements("video")

	// YouTube embeds: the privacy-friendly domain and nothing else.
	p.AllowElements("iframe")
	p.AllowAttrs("src").Matching(regexp.MustCompile(`^https://www\.youtube-nocookie\.com/embed/` + youtubeID + `$`)).OnElements("iframe")
	p.AllowAttrs("title").OnElements("iframe")
	p.AllowAttrs("loading").Matching(regexp.MustCompile(`^(lazy|eager)$`)).OnElements("iframe")
	p.AllowAttrs("allowfullscreen").Matching(regexp.MustCompile(`^(allowfullscreen)?$`)).OnElements("iframe")

	// Presentation is class-based (never inline style), from a closed
	// vocabulary that the stylesheet defines for both light and dark.
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^((c|bg|f)-[a-z]+)( (c|bg|f)-[a-z]+)*$`)).OnElements("span")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^media( a-(left|center|right))?$`)).OnElements("figure")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^callout$`)).OnElements("aside")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^language-[A-Za-z0-9_+-]{1,30}$`)).OnElements("code")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^todo$`)).OnElements("ul")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^(done|f-(sans|serif|mono|vazir|sahel|shabnam))( (done|f-(sans|serif|mono|vazir|sahel|shabnam)))*$`)).OnElements("li")
	p.AllowAttrs("open").Matching(regexp.MustCompile(`^(open)?$`)).OnElements("details")
	p.AllowElements("div")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^(embed|gallery)$`)).OnElements("div")

	p.AllowAttrs("dir").Matching(regexp.MustCompile(`^(ltr|rtl|auto)$`)).OnElements(
		"p", "h1", "h2", "h3", "h4", "blockquote", "aside", "ul", "ol", "li",
		"figure", "figcaption", "table", "th", "td", "details", "summary", "div", "span",
	)
	p.AllowAttrs("lang").Matching(regexp.MustCompile(`^[a-zA-Z]{2,8}(-[a-zA-Z0-9]{1,8})*$`)).OnElements(
		"p", "h1", "h2", "h3", "h4", "blockquote", "aside", "ul", "ol", "li",
		"figure", "figcaption", "table", "th", "td", "details", "summary", "div", "span",
	)

	// Task-list checkboxes produced by GitHub-flavoured Markdown.
	p.AllowElements("input")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled").Matching(regexp.MustCompile(`^(checked|disabled)?$`)).OnElements("input")

	return p
}

// IsHTML reports whether a stored body is editor HTML rather than Markdown.
func IsHTML(body string) bool {
	return strings.HasPrefix(strings.TrimSpace(body), "<")
}

// Render converts a stored body into sanitized HTML ready to display.
func Render(body string) string {
	if IsHTML(body) {
		return finish(Sanitize(body))
	}
	return FromMarkdown(body)
}

// RenderEditable converts a stored body into sanitized HTML suitable for
// loading into the block editor (without Chroma syntax spans or responsive
// <picture> wrappers).
func RenderEditable(body string) string {
	if IsHTML(body) {
		return Sanitize(body)
	}
	return renderMarkdown(body)
}

// FromMarkdown renders Markdown source to sanitized HTML.
func FromMarkdown(source string) string {
	return finish(renderMarkdown(source))
}

// renderMarkdown is shared by the editor and published output; display-only
// transformations are applied separately by finish.
func renderMarkdown(source string) string {
	var buf bytes.Buffer
	if err := converter.Convert([]byte(source), &buf); err != nil {
		return "<p>" + stdhtml.EscapeString(source) + "</p>"
	}

	out := youtubeLink.ReplaceAllString(buf.String(),
		`<div class="embed"><iframe src="https://www.youtube-nocookie.com/embed/$1" title="Embedded video" loading="lazy" allowfullscreen></iframe></div>`)
	out = videoImage.ReplaceAllString(out,
		`<figure class="media a-center"><video controls preload="metadata" src="$1"></video></figure>`)
	return Sanitize(out)
}

// Sanitize strips everything that is not on the allow-list.
func Sanitize(h string) string {
	return policy.Sanitize(h)
}

// finish applies display-only tweaks to already sanitized HTML.
func finish(h string) string {
	h = emptyCaption.ReplaceAllString(h, "")
	h = autoRTLBlocks(h)
	h = highlightCodeBlocks(h)
	return strings.ReplaceAll(h, "<img ", `<img loading="lazy" decoding="async" `)
}

var firstImgSrcRe = regexp.MustCompile(`<img[^>]*\ssrc="([^"]+)"`)

// FirstImage returns the src of the first image in rendered HTML, or "".
func FirstImage(h string) string {
	m := firstImgSrcRe.FindStringSubmatch(h)
	if len(m) > 1 {
		return m[1]
	}
	return ""
}

var rtlBlockRe = regexp.MustCompile(`<(p|h[1-4]|ul|ol|blockquote|aside|figcaption|table|details)(?P<attrs>(?:\s+[^>]*)?)>(?P<body>.*?)</(?:p|h[1-4]|ul|ol|blockquote|aside|figcaption|table|details)>`)

// autoRTLBlocks sets dir="rtl" on blocks whose first strong directional
// letter is RTL (e.g. Persian/Arabic) when no explicit dir attribute exists.
func autoRTLBlocks(h string) string {
	// Fast path: skip regex work when there are no RTL-range runes at all.
	hasRTL := false
	for _, r := range h {
		if isRTLRune(r) {
			hasRTL = true
			break
		}
	}
	if !hasRTL {
		return h
	}

	return rtlBlockRe.ReplaceAllStringFunc(h, func(m string) string {
		openEnd := strings.IndexByte(m, '>')
		if openEnd < 0 {
			return m
		}
		openTag := m[:openEnd]
		if strings.Contains(openTag, "dir=") {
			return m
		}
		inner := m[openEnd+1:]
		if firstStrongIsRTL(inner) {
			return openTag + ` dir="rtl">` + inner
		}
		return m
	})
}

func isRTLRune(r rune) bool {
	return unicode.Is(unicode.Arabic, r) || unicode.Is(unicode.Hebrew, r) ||
		(r >= 0xFB50 && r <= 0xFDFF) || (r >= 0xFE70 && r <= 0xFEFF)
}

// FirstStrongIsRTL reports whether the first strongly directional
// letter in s is RTL (used to align metadata lines with the post's
// language even when the line starts with a neutral date).
func FirstStrongIsRTL(s string) bool { return firstStrongIsRTL(s) }

func firstStrongIsRTL(s string) bool {
	inTag := false
	for _, r := range s {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if inTag {
			continue
		}
		if isRTLRune(r) {
			return true
		}
		if unicode.IsLetter(r) {
			return false
		}
	}
	return false
}

// Text returns the readable text of a stored body, with all markup removed.
func Text(body string) string { return TextOfHTML(Render(body)) }

// Excerpt returns a plain-text teaser: the first paragraph, truncated.
func Excerpt(body string, max int) string { return ExcerptOfHTML(Render(body), max) }

// ReadingMinutes estimates reading time at 220 words per minute.
func ReadingMinutes(body string) int { return ReadingMinutesOfHTML(Render(body)) }

// TextOfHTML strips already rendered HTML down to its readable text.
func TextOfHTML(h string) string {
	h = strings.NewReplacer("</p>", " ", "</h1>", " ", "</h2>", " ", "</h3>", " ", "</h4>", " ",
		"</li>", " ", "</blockquote>", " ", "<br>", " ", "<br/>", " ").Replace(h)

	text := stdhtml.UnescapeString(htmlTags.ReplaceAllString(h, ""))
	text = strings.ReplaceAll(text, "\u200b", "")

	return strings.Join(strings.Fields(text), " ")
}

// ExcerptOfHTML returns the first paragraph of rendered HTML as plain text.
func ExcerptOfHTML(h string, max int) string {
	if m := firstParagraph.FindStringSubmatch(h); len(m) > 1 {
		h = m[1]
	}

	text := strings.Join(strings.Fields(stdhtml.UnescapeString(htmlTags.ReplaceAllString(h, ""))), " ")
	if utf8.RuneCountInString(text) > max {
		text = string([]rune(text)[:max]) + "…"
	}

	return text
}

// ReadingMinutesOfHTML estimates reading time from rendered HTML.
func ReadingMinutesOfHTML(h string) int {
	minutes := (len(strings.Fields(TextOfHTML(h))) + 219) / 220
	if minutes < 1 {
		minutes = 1
	}

	return minutes
}
