package markdown

import (
	"strings"
	"testing"
)

func TestSanitizeBlocksAttacks(t *testing.T) {
	attacks := map[string]string{
		"script tag":        `<p>hi</p><script>alert(1)</script>`,
		"img onerror":       `<img src="/media/a.jpg" onerror="alert(1)">`,
		"img bad src":       `<img src="javascript:alert(1)">`,
		"img data uri":      `<img src="data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=">`,
		"link javascript":   `<a href="javascript:alert(1)">x</a>`,
		"link js mixedcase": `<a href="JaVaScRiPt:alert(1)">x</a>`,
		"link vbscript":     `<a href="vbscript:msgbox(1)">x</a>`,
		"link data":         `<a href="data:text/html;base64,PHNjcmlwdD4=">x</a>`,
		"foreign iframe":    `<iframe src="https://evil.example/x"></iframe>`,
		"js iframe":         `<iframe src="javascript:alert(1)"></iframe>`,
		"srcdoc iframe":     `<iframe srcdoc="<script>alert(1)</script>"></iframe>`,
		"youtube lookalike": `<iframe src="https://www.youtube-nocookie.com.evil.example/embed/abcdefg"></iframe>`,
		"inline style":      `<p style="background:url(javascript:alert(1))">x</p>`,
		"svg":               `<svg onload="alert(1)"><circle/></svg>`,
		"object":            `<object data="x.swf"></object>`,
		"embed tag":         `<embed src="x.swf">`,
		"form":              `<form action="https://evil.example"><input name="p"></form>`,
		"event on p":        `<p onmouseover="alert(1)">x</p>`,
		"meta refresh":      `<meta http-equiv="refresh" content="0;url=https://evil.example">`,
		"base tag":          `<base href="https://evil.example/">`,
		"video bad src":     `<video src="https://evil.example/a.mp4"></video>`,
		"video onerror":     `<video src="/media/a.mp4" onerror="alert(1)"></video>`,
		"class injection":   `<span class="c-red" onclick="alert(1)">x</span>`,
		"style tag":         `<style>body{display:none}</style>`,
		"markdown js link":  `[x](javascript:alert(1))`,
		"markdown raw html": "hello\n\n<script>alert(1)</script>",
	}

	banned := []string{"<script", "onerror", "onclick", "onmouseover", "onload", "javascript:", "vbscript:",
		"evil.example", "srcdoc", "<svg", "<object", "<embed", "<form", "<meta", "<base", "<style", "style=", "data:"}

	for name, in := range attacks {
		out := strings.ToLower(Render(in))
		for _, b := range banned {
			if strings.Contains(out, b) {
				t.Errorf("%s: output still contains %q\n  in:  %s\n  out: %s", name, b, in, out)
			}
		}
	}
}

func TestSanitizeKeepsLegitimateContent(t *testing.T) {
	cases := map[string]string{
		"heading":      `<h2>Title</h2>`,
		"bold italic":  `<p><strong>a</strong> <em>b</em> <u>c</u> <s>d</s></p>`,
		"mark":         `<mark>hi</mark>`,
		"colour class": `<span class="c-red">x</span>`,
		"bg class":     `<span class="bg-yellow">x</span>`,
		"font class":   `<span class="f-mono">x</span>`,
		"link":         `<a href="https://go.dev"`,
		"image":        `src="/media/abc123.jpg"`,
		"image size":   `width="320"`,
		"figure":       `<figure class="media a-center">`,
		"caption":      `<figcaption>A caption</figcaption>`,
		"callout":      `<aside class="callout">`,
		"quote":        `<blockquote>`,
		"code block":   `<pre><code>x := 1</code></pre>`,
		"list":         `<ul><li>one</li></ul>`,
		"hr":           `<hr>`,
		"youtube":      `<iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ"`,
		"video":        `<video controls="" src="/media/clip.mp4"`,
		"table":        `<table>`,
	}

	input := `<h2>Title</h2>
<p><strong>a</strong> <em>b</em> <u>c</u> <s>d</s></p>
<p><mark>hi</mark> <span class="c-red">x</span> <span class="bg-yellow">x</span> <span class="f-mono">x</span></p>
<p><a href="https://go.dev">go</a></p>
<figure class="media a-center"><img src="/media/abc123.jpg" alt="a" width="320" height="200"><figcaption>A caption</figcaption></figure>
<aside class="callout"><p>note</p></aside>
<blockquote><p>q</p></blockquote>
<pre><code>x := 1</code></pre>
<ul><li>one</li></ul>
<hr>
<div class="embed"><iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ" allowfullscreen></iframe></div>
<figure class="media a-left"><video controls src="/media/clip.mp4"></video></figure>
<table><tbody><tr><td>c</td></tr></tbody></table>`

	out := Render(input)
	for name, want := range cases {
		if !strings.Contains(out, want) {
			t.Errorf("%s: expected %q in output:\n%s", name, want, out)
		}
	}
}

func TestExternalLinksAreHardened(t *testing.T) {
	out := Render(`<p><a href="https://example.com">x</a></p>`)
	if !strings.Contains(out, `target="_blank"`) || !strings.Contains(out, "noopener") {
		t.Errorf("external link not hardened: %s", out)
	}
}

func TestEmptyCaptionRemovedAndImagesLazy(t *testing.T) {
	out := Render(`<figure class="media"><img src="/media/a.jpg"><figcaption></figcaption></figure>`)
	if strings.Contains(out, "figcaption") {
		t.Errorf("empty caption kept: %s", out)
	}
	if !strings.Contains(out, `loading="lazy"`) {
		t.Errorf("image is not lazy-loaded: %s", out)
	}
}

func TestMarkdownStillWorks(t *testing.T) {
	out := Render("## Hi\n\nThis is **bold** and `code`.\n\n- a\n- b\n\nhttps://www.youtube.com/watch?v=dQw4w9WgXcQ\n\n![clip](/media/clip.mp4)\n")
	for _, want := range []string{"<h2>Hi</h2>", "<strong>bold</strong>", "<code>code</code>", "<li>a</li>",
		"youtube-nocookie.com/embed/dQw4w9WgXcQ", "<video"} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown output missing %q:\n%s", want, out)
		}
	}
}

func TestIsHTML(t *testing.T) {
	if !IsHTML("  \n<p>x</p>") || IsHTML("# heading") || IsHTML("") {
		t.Error("IsHTML misclassifies bodies")
	}
}

func TestReadingMinutesUsesWholePost(t *testing.T) {
	// 5 paragraphs of 100 words each = 500 words ≈ 3 minutes. The old
	// implementation only counted the first paragraph and said 1.
	para := "<p>" + strings.Repeat("word ", 100) + "</p>"
	body := strings.Repeat(para, 5)

	if got := ReadingMinutes(body); got != 3 {
		t.Errorf("ReadingMinutes = %d, want 3", got)
	}
	if got := ReadingMinutes(""); got != 1 {
		t.Errorf("empty post = %d, want 1", got)
	}
}

func TestExcerptAndText(t *testing.T) {
	body := `<h2>Heading</h2><p>First <strong>para</strong> here.</p><p>Second.</p>`

	if got := Excerpt(body, 100); got != "First para here." {
		t.Errorf("Excerpt = %q", got)
	}
	if got := Text(body); got != "Heading First para here. Second." {
		t.Errorf("Text = %q", got)
	}
	if got := Excerpt(strings.Repeat("a", 50), 10); got != "aaaaaaaaaa…" {
		t.Errorf("truncated excerpt = %q", got)
	}
}

func TestPersianRTLAndFontsAndNewBlocks(t *testing.T) {
	in := `<p>سلام دنیا</p><p>Hello world</p><p dir="ltr">سلام forced ltr</p>` +
		`<p><span class="f-vazir">متن</span> <span class="f-sahel">ساحل</span> <span class="f-shabnam">شبنم</span></p>` +
		`<ul class="todo"><li class="done">Done</li><li>Open</li></ul>` +
		`<details><summary>More</summary><p>Inside</p></details>` +
		`<div class="gallery"><figure class="media"><img src="/media/a.jpg" width="800" height="600"></figure></div>`

	out := Render(in)
	for _, want := range []string{
		`<p dir="rtl">سلام دنیا</p>`,
		`<p>Hello world</p>`,
		`<p dir="ltr">سلام forced ltr</p>`,
		`class="f-vazir"`,
		`class="f-sahel"`,
		`class="f-shabnam"`,
		`<ul class="todo">`,
		`<li class="done">Done</li>`,
		`<details><summary>More</summary>`,
		`<div class="gallery">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestChromaSyntaxHighlightingAndMediaRewrite(t *testing.T) {
	out := Render("<pre><code class=\"language-go\">func main() {}</code></pre><figure class=\"media\"><img src=\"/media/abc.jpg\" width=\"1200\" height=\"800\"></figure>")
	if !strings.Contains(out, `<pre class="chroma"><code class="language-go">`) || !strings.Contains(out, `class="kd"`) {
		t.Errorf("expected chroma highlighted code block, got:\n%s", out)
	}

	have := map[string]bool{"abc.jpg": true, "abc-480.jpg": true, "abc-800.jpg": true, "abc.webp": true, "abc-480.webp": true}
	rewritten := RewriteMedia(out, "https://cdn.example.com", func(k string) bool { return have[k] })
	for _, want := range []string{
		`<picture>`,
		`<source type="image/webp"`,
		`https://cdn.example.com/abc-480.webp 480w`,
		`srcset="https://cdn.example.com/abc-480.jpg 480w, https://cdn.example.com/abc-800.jpg 800w, https://cdn.example.com/abc.jpg 1200w"`,
		`src="https://cdn.example.com/abc.jpg"`,
	} {
		if !strings.Contains(rewritten, want) {
			t.Errorf("RewriteMedia missing %q in:\n%s", want, rewritten)
		}
	}
}

func TestEditableMarkdownPreservesEditorStructure(t *testing.T) {
	source := "```go\nfunc main() {}\n```\n\n![photo](/media/photo.jpg)\n\nhttps://youtu.be/dQw4w9WgXcQ\n\n<script>alert(1)</script>"
	out := RenderEditable(source)
	for _, want := range []string{`<code class="language-go">`, `src="/media/photo.jpg"`, `youtube-nocookie.com/embed/dQw4w9WgXcQ`} {
		if !strings.Contains(out, want) {
			t.Errorf("editable output missing %q: %s", want, out)
		}
	}
	for _, banned := range []string{`class="chroma"`, `loading="lazy" decoding=`, "<script"} {
		if strings.Contains(out, banned) {
			t.Errorf("editable output contains display markup or script %q: %s", banned, out)
		}
	}
}

func TestPersianListFontsSurviveSanitizing(t *testing.T) {
	body := `<ol dir="rtl"><li class="f-sahel">فارسی</li><li class="f-shabnam">دوم</li></ol><ul class="todo"><li class="done f-vazir">تمام</li></ul>`
	out := Render(body)
	for _, want := range []string{`dir="rtl"`, `class="f-sahel"`, `class="f-shabnam"`, `class="done f-vazir"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q: %s", want, out)
		}
	}
	if out := Sanitize(`<li class="f-sahel evil" onclick="alert(1)">x</li>`); strings.Contains(out, "evil") || strings.Contains(out, "onclick") {
		t.Fatal(out)
	}
}

func TestExcerptUsesFirstPersianParagraph(t *testing.T) {
	if got := ExcerptOfHTML(`<h2>عنوان</h2><p dir="rtl">پاراگراف نخست</p><p>Second paragraph.</p>`, 180); got != "پاراگراف نخست" {
		t.Fatalf("excerpt=%q", got)
	}
}
