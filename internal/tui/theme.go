package tui

import (
	"hash/fnv"
	"image/color"
	"math"
	"strings"

	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
)

// Theme is every visual choice the terminal UI makes. Swapping the look means editing
// only this file: the model and views name roles, never colours.
type Theme struct {
	Markdown  ansi.StyleConfig
	Brand     lipgloss.Style // the spaced wordmark
	Title     lipgloss.Style // the open prompt's spaced title
	Meta      lipgloss.Style // facts under the title
	Summary   lipgloss.Style
	Rank      lipgloss.Style
	Row       lipgloss.Style
	Category  lipgloss.Style
	Votes     lipgloss.Style
	Selected  lipgloss.Style // the cursor row, ink pressed into paper
	Rule      lipgloss.Style
	PlateInk  lipgloss.Style
	PlateDim  lipgloss.Style
	Status    lipgloss.Style
	Error     lipgloss.Style
	Help      lipgloss.Style
	Key       lipgloss.Style
	Label     lipgloss.Style
	Focused   lipgloss.Style
	TriedMark string
	InstMark  string
	VoteMark  string
}

// Mezzotint: plates that come out of the dark. One warm ink, a dimmer ink, a rule colour;
// the terminal's own background stays, so nothing fights the user's terminal.
func Mezzotint(dark bool) Theme {
	ink, dim, rule, paper := lipgloss.Color("#CFC9BE"), lipgloss.Color("#918B80"), lipgloss.Color("#3A3732"), lipgloss.Color("#0C0B0A")
	if !dark {
		ink, dim, rule, paper = lipgloss.Color("#1D1A16"), lipgloss.Color("#5A544A"), lipgloss.Color("#B3ADA1"), lipgloss.Color("#E6E1D6")
	}
	s := lipgloss.NewStyle
	return Theme{
		Markdown:  markdown(dark, ink, dim, rule),
		Brand:     s().Foreground(ink).Bold(true),
		Title:     s().Foreground(ink).Bold(true),
		Meta:      s().Foreground(dim),
		Summary:   s().Foreground(ink).Italic(true),
		Rank:      s().Foreground(dim),
		Row:       s().Foreground(ink),
		Category:  s().Foreground(dim).Italic(true),
		Votes:     s().Foreground(ink),
		Selected:  s().Foreground(paper).Background(ink),
		Rule:      s().Foreground(rule),
		PlateInk:  s().Foreground(ink),
		PlateDim:  s().Foreground(dim),
		Status:    s().Foreground(ink).Italic(true),
		Error:     s().Foreground(ink).Bold(true).Underline(true),
		Help:      s().Foreground(dim),
		Key:       s().Foreground(ink).Bold(true),
		Label:     s().Foreground(dim),
		Focused:   s().Foreground(paper).Background(ink),
		TriedMark: "·",
		InstMark:  "↓",
		VoteMark:  "△",
	}
}

var theme = Mezzotint(true)

func hex(c color.Color) *string {
	r, g, b, _ := c.RGBA()
	v := "#" + hex2(r>>8) + hex2(g>>8) + hex2(b>>8)
	return &v
}

func hex2(v uint32) string {
	const d = "0123456789ABCDEF"
	return string([]byte{d[v>>4&15], d[v&15]})
}

// markdown is Glamour's own style with every colour replaced by the three inks.
func markdown(dark bool, ink, dim, rule color.Color) ansi.StyleConfig {
	c := styles.LightStyleConfig
	if dark {
		c = styles.DarkStyleConfig
	}
	t, f := true, false
	zero := uint(0)
	c.Document.Color, c.Document.Margin = hex(ink), &zero
	c.Heading.Color, c.Heading.BackgroundColor = hex(ink), nil
	c.H1.Color, c.H1.BackgroundColor, c.H1.Upper, c.H1.Prefix, c.H1.Suffix = hex(ink), nil, &t, "", ""
	c.H2.Prefix, c.H2.Upper = "", &t
	c.H3.Prefix, c.H4.Prefix, c.H5.Prefix = "", "", ""
	c.H6.Prefix, c.H6.Color = "", hex(dim)
	c.HorizontalRule.Color = hex(rule)
	c.HorizontalRule.Format = "\n────────◆────────\n"
	c.BlockQuote.Color, c.BlockQuote.Italic = hex(dim), &t
	c.Link.Color, c.Link.Underline = hex(dim), &t
	c.LinkText.Color, c.LinkText.Bold = hex(ink), &f
	c.Code.Color, c.Code.BackgroundColor = hex(ink), nil
	c.Code.Prefix, c.Code.Suffix = "", ""
	c.CodeBlock.Color, c.CodeBlock.Chroma, c.CodeBlock.Theme = hex(ink), nil, ""
	c.Enumeration.Color, c.Item.Color = hex(dim), hex(dim)
	c.Table.Color = hex(ink)
	c.ImageText.Color, c.Image.Color = hex(dim), hex(dim)
	c.Emph.Color, c.Strong.Color = hex(ink), hex(ink)
	return c
}

// spaced sets a line in letterspaced capitals, the way the plates are titled.
func spaced(s string) string {
	words := strings.Fields(strings.ToUpper(s))
	for i, w := range words {
		words[i] = strings.Join(strings.Split(w, ""), " ")
	}
	return strings.Join(words, "   ")
}

// plate draws a prompt's sigil in braille dots, w by h cells (each cell 2 by 4 dots): a
// star polygon in two rings, the same geometry as the web sigil, lit from the upper left so
// it comes out of the dark like a mezzotint.
func plate(id string, w, h int) []string {
	hh := fnv.New32a()
	hh.Write([]byte(id))
	hv := hh.Sum32()
	n := int(3 + hv%5)
	rot := float64((hv >> 5) % 360)
	step := 1
	if n >= 5 {
		step = 2
	}
	pts := make([][2]float64, n)
	for i := range pts {
		a := (rot + 360/float64(n)*float64(i)) * math.Pi / 180
		pts[i] = [2]float64{0.68 * math.Cos(a), 0.68 * math.Sin(a)}
	}
	seg := func(x, y float64, a, b [2]float64) float64 {
		dx, dy := b[0]-a[0], b[1]-a[1]
		t := math.Max(0, math.Min(1, ((x-a[0])*dx+(y-a[1])*dy)/(dx*dx+dy*dy)))
		return math.Hypot(x-a[0]-t*dx, y-a[1]-t*dy)
	}
	inner := 0.16 + float64((hv>>12)%9)*0.015
	// braille dot bits, indexed [row][col] within a cell
	bits := [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}
	dw, dh := w*2, h*4
	out := make([]string, h)
	for cy := 0; cy < h; cy++ {
		var b strings.Builder
		for cx := 0; cx < w; cx++ {
			var r rune
			lit := 0
			for j := 0; j < 4; j++ {
				for i := 0; i < 2; i++ {
					px, py := cx*2+i, cy*4+j
					x := (float64(px)+0.5)/float64(dw)*2 - 1
					y := (float64(py)+0.5)/float64(dh)*2 - 1
					rr := math.Hypot(x, y)
					d := math.Min(math.Abs(rr-0.86), math.Abs(rr-inner))
					for k := 0; k < n; k++ {
						d = math.Min(d, seg(x, y, pts[k], pts[(k+step)%n]))
					}
					grain := float64((uint32(px*73+py*151)+hv)*2654435761%1000) / 1000
					light := math.Max(0, 1-math.Hypot(x+0.3, y+0.35)/1.5)
					on := d < 0.045 || (rr < 0.86 && grain < 0.06*light)
					if on {
						r |= bits[j][i]
						if d < 0.045 {
							lit++
						}
					}
				}
			}
			switch {
			case r == 0:
				b.WriteByte(' ')
			case lit > 0:
				b.WriteString(theme.PlateInk.Render(string(0x2800 + r)))
			default:
				b.WriteString(theme.PlateDim.Render(string(0x2800 + r)))
			}
		}
		out[cy] = b.String()
	}
	return out
}
