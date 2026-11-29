package markdown

import (
	"bytes"
	stdhtml "html"
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
)

var (
	codeBlockRe = regexp.MustCompile(`(?s)<pre><code class="language-([A-Za-z0-9_+-]{1,30})">(.*?)</code></pre>`)

	chromaFormatter = chromahtml.New(
		chromahtml.WithClasses(true),
		chromahtml.PreventSurroundingPre(true),
	)
	chromaFallbackStyle = styles.Fallback
)

// highlightCodeBlocks applies server-side Chroma syntax highlighting (CSS classes
// only, no inline styles) to <pre><code class="language-..."> blocks after
// sanitization.
func highlightCodeBlocks(h string) string {
	if !strings.Contains(h, `class="language-`) {
		return h
	}

	return codeBlockRe.ReplaceAllStringFunc(h, func(m string) string {
		sub := codeBlockRe.FindStringSubmatch(m)
		if len(sub) != 3 {
			return m
		}
		lang := sub[1]
		raw := stdhtml.UnescapeString(sub[2])

		lexer := lexers.Get(lang)
		if lexer == nil {
			return m
		}
		lexer = chroma.Coalesce(lexer)

		it, err := lexer.Tokenise(nil, raw)
		if err != nil {
			return m
		}

		var buf bytes.Buffer
		if err := chromaFormatter.Format(&buf, chromaFallbackStyle, it); err != nil {
			return m
		}

		return `<pre class="chroma"><code class="language-` + stdhtml.EscapeString(lang) + `">` + buf.String() + `</code></pre>`
	})
}
