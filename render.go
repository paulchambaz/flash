package flash

import (
	"bytes"
	"regexp"
	"strings"

	mathml "github.com/filippo-agent/goldmark-mathml"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// RenderReference turns a card reference into HTML for the browser: markdown,
// $math$ as MathML, and **keywords** marked as found or missed in the answer.
// Raw HTML is escaped, except <font color="..."> which decks may use.
func RenderReference(reference, answer string, threshold float64) (string, error) {
	// Without the HTML block parser, a line starting with a tag stays a
	// paragraph and goes through the RawHTML renderer below.
	var blocks []util.PrioritizedValue
	for _, b := range parser.DefaultBlockParsers() {
		if b.Value != parser.NewHTMLBlockParser() {
			blocks = append(blocks, b)
		}
	}
	md := goldmark.New(
		goldmark.WithParser(parser.NewParser(
			parser.WithBlockParsers(blocks...),
			parser.WithInlineParsers(parser.DefaultInlineParsers()...),
			parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		)),
		goldmark.WithExtensions(mathml.New(mathml.WithErrorFallback(nil))),
		goldmark.WithRendererOptions(
			html.WithHardWraps(),
			renderer.WithNodeRenderers(util.Prioritized(&cardRenderer{
				answer:    NormalizeText(answer),
				threshold: threshold,
			}, 100)),
		),
	)
	var out bytes.Buffer
	if err := md.Convert([]byte(reference), &out); err != nil {
		return "", err
	}
	return out.String(), nil
}

type cardRenderer struct {
	answer    string
	threshold float64
}

func (r *cardRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindEmphasis, r.emphasis)
	reg.Register(ast.KindRawHTML, r.rawHTML)
}

func (r *cardRenderer) emphasis(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	open, end := "<em>", "</em>"
	if n.(*ast.Emphasis).Level == 2 {
		class := "kw-ok"
		if PartialRatio(NormalizeText(plainText(n, source)), r.answer) < r.threshold {
			class = "kw-miss"
		}
		open, end = `<strong class="`+class+`">`, "</strong>"
	}
	if entering {
		_, _ = w.WriteString(open)
	} else {
		_, _ = w.WriteString(end)
	}
	return ast.WalkContinue, nil
}

// plainText is the source text under a node, as keywordsScore would see it.
func plainText(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *ast.Text:
			b.Write(c.Segment.Value(source))
			if c.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		case *mathml.Inline:
			b.Write(c.Equation)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

var fontOpenRe = regexp.MustCompile(`^<font color=["']?(#[0-9a-fA-F]{3,8}|[a-zA-Z]+)["']?>$`)

func (r *cardRenderer) rawHTML(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	raw := n.(*ast.RawHTML)
	var tag bytes.Buffer
	for i := range raw.Segments.Len() {
		segment := raw.Segments.At(i)
		tag.Write(segment.Value(source))
	}
	s := tag.String()
	if m := fontOpenRe.FindStringSubmatch(s); m != nil {
		_, _ = w.WriteString(`<span style="font-weight:700;color:` + m[1] + `">`)
	} else if s == "</font>" {
		_, _ = w.WriteString("</span>")
	} else {
		_, _ = w.Write(util.EscapeHTML(tag.Bytes()))
	}
	return ast.WalkSkipChildren, nil
}
