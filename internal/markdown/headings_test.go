package markdown

import (
	"strings"
	"testing"
)

func TestWithHeadingsBilingualAndUnique(t *testing.T) {
	input := `<p>Unchanged &amp; safe.</p><h2>Start here</h2><h3>Start here</h3><h2>Start here-2</h2><h2 dir="rtl">سلام <em>دنیا</em></h2><pre><code>&lt;h2&gt;not a heading&lt;/h2&gt;</code></pre>`
	out, headings := WithHeadings(input)
	want := []string{"section-start-here", "section-start-here-2", "section-start-here-2-2", "section-سلام-دنیا"}
	if len(headings) != len(want) {
		t.Fatalf("headings=%+v", headings)
	}
	for i, id := range want {
		if headings[i].ID != id || !strings.Contains(out, `id="`+id+`"`) {
			t.Fatalf("heading %d: %+v; HTML: %s", i, headings[i], out)
		}
	}
	if headings[3].Text != "سلام دنیا" || headings[1].Level != 3 {
		t.Fatalf("wrong text/level: %+v", headings)
	}
	for _, unchanged := range []string{`<p>Unchanged &amp; safe.</p>`, `<em>دنیا</em>`, `<pre><code>&lt;h2&gt;not a heading&lt;/h2&gt;</code></pre>`} {
		if !strings.Contains(out, unchanged) {
			t.Errorf("changed surrounding HTML: %s", out)
		}
	}
}

func TestWithHeadingsEscapesAndEmptyTitles(t *testing.T) {
	out, headings := WithHeadings(`<h2>"Quoted" &amp; &lt;escaped&gt;</h2><h2></h2><h3>!!!</h3>`)
	if len(headings) != 2 || headings[0].Text != `"Quoted" & <escaped>` || headings[1].ID != "section-2" {
		t.Fatalf("headings=%+v", headings)
	}
	if strings.Contains(out, `id=""Quoted`) {
		t.Fatal("unsafe fragment ID")
	}
	plain := `<p>No sections.</p>`
	if out, h := WithHeadings(plain); out != plain || len(h) != 0 {
		t.Fatalf("plain output=%q headings=%v", out, h)
	}
}
