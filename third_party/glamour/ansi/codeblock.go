package ansi

// Mysterion's copy of glamour v2.1.0 renders code blocks without syntax highlighting. The
// upstream file imports chroma, whose lexers and styles take about 18 ms to initialise at
// every process start, and Mysterion's theme draws code in plain ink (Chroma nil). See
// third_party/README.md. Nothing else in this module differs from upstream.

import "io"

// A CodeBlockElement is used to render code blocks.
type CodeBlockElement struct {
	Code     string
	Language string
}

// Render renders a CodeBlockElement in the code block's own style.
func (e *CodeBlockElement) Render(w io.Writer, ctx RenderContext) error {
	bs := ctx.blockStack
	var indentation, margin uint
	rules := ctx.options.Styles.CodeBlock
	if rules.Indent != nil {
		indentation = *rules.Indent
	}
	if rules.Margin != nil {
		margin = *rules.Margin
	}
	iw := NewIndentWriter(w, int(indentation+margin), func(_ io.Writer) {
		_, _ = renderText(w, bs.Current().Style.StylePrimitive, " ")
	})
	defer iw.Close() //nolint:errcheck
	el := &BaseElement{Token: e.Code, Style: rules.StylePrimitive}
	return el.Render(iw, ctx)
}
