package markdown

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Heading is a plain-text section title and a stable, URL-safe fragment ID.
type Heading struct {
	ID    string
	Text  string
	Level int
}

// WithHeadings adds unique IDs to sanitized article headings without changing
// the surrounding rendered HTML. Text inside code blocks isn't a heading.
func WithHeadings(source string) (string, []Heading) {
	if !strings.Contains(source, "<h") {
		return source, nil
	}
	tokens := html.NewTokenizer(strings.NewReader(source))
	var out, inner, text strings.Builder
	var headings []Heading
	used := make(map[string]bool)
	opening, closing := "", ""
	level, codeDepth := 0, 0
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			if tokens.Err() != io.EOF {
				return source, nil
			}
			if opening != "" {
				out.WriteString(opening)
				out.WriteString(inner.String())
			}
			return out.String(), headings
		}
		raw := string(tokens.Raw())
		token := tokens.Token()
		if kind == html.StartTagToken && (token.Data == "pre" || token.Data == "code") {
			codeDepth++
		}
		if kind == html.EndTagToken && (token.Data == "pre" || token.Data == "code") && codeDepth > 0 {
			codeDepth--
		}
		if opening == "" && codeDepth == 0 && kind == html.StartTagToken && len(token.Data) == 2 && token.Data[0] == 'h' && token.Data[1] >= '1' && token.Data[1] <= '4' {
			opening, closing, level = raw, token.Data, int(token.Data[1]-'0')
			inner.Reset()
			text.Reset()
			continue
		}
		if opening == "" {
			out.WriteString(raw)
			continue
		}
		if kind == html.EndTagToken && token.Data == closing {
			title := strings.Join(strings.Fields(text.String()), " ")
			id := headingSlug(title)
			base := id
			for n := 2; used[id]; n++ {
				id = fmt.Sprintf("%s-%d", base, n)
			}
			used[id] = true
			out.WriteString(strings.TrimSuffix(opening, ">"))
			out.WriteString(` id="` + id + `">`)
			out.WriteString(inner.String())
			out.WriteString(raw)
			if title != "" {
				headings = append(headings, Heading{ID: id, Text: title, Level: level})
			}
			opening = ""
			continue
		}
		inner.WriteString(raw)
		if kind == html.TextToken {
			text.WriteString(token.Data)
		}
		if (kind == html.StartTagToken || kind == html.SelfClosingTagToken) && token.Data == "br" {
			text.WriteByte(' ')
		}
	}
}

func headingSlug(text string) string {
	var out strings.Builder
	separator := false
	length := 0
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if length >= 80 {
				break
			}
			length++
			if separator && out.Len() > 0 {
				out.WriteByte('-')
			}
			out.WriteRune(r)
			separator = false
		} else {
			separator = true
		}
	}
	if out.Len() == 0 {
		return "section"
	}
	return "section-" + out.String()
}
