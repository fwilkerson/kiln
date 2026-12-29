package board

import (
	"reflect"
	"slices"
	"strings"

	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// lineParser finds the marks that line leaves out. It knows no other, so that anything else stays as it was written.
var lineParser = parser.NewParser(
	parser.WithBlockParsers(
		util.Prioritized(parser.NewATXHeadingParser(), 1),
		util.Prioritized(parser.NewParagraphParser(), 2),
	),
	parser.WithInlineParsers(
		util.Prioritized(parser.NewCodeSpanParser(), 1),
		util.Prioritized(boldParser{}, 2),
	),
)

// deepest is how many quotes and lists the board draws within each other. Glamour draws all that one holds anew for
// each around it, so a line of a thousand marks would hold up the board.
const deepest = 8

// boldParser finds words between two pairs of asterisks. Other marks of emphasis stay as they are, since a name such as
// __init__.py holds them too.
type boldParser struct{}

// page is a text, drawn in lines of w columns.
type page struct {
	text   string
	screen bool // whether the text is what a tab shows, and no Markdown
	w      int
	lines  []string
}

// paragraphs breaks the line after each paragraph of a list's item that another one follows. Glamour would draw them as
// one word.
type paragraphs struct{}

// shallow is a parser of quotes or lists that opens none within the deepest one. What is written there stays as text,
// with its marks.
type shallow struct{ parser.BlockParser }

// theme holds the board's colors: those of Rex's themes Merino Dark and Merino Light, some darkened so that they read
// on their background.
type theme struct {
	you    lipgloss.Style // what waits on the developer, and each key they can press
	agent  lipgloss.Style // a session at work
	good   lipgloss.Style
	found  lipgloss.Style // a monitor that found work
	bad    lipgloss.Style
	dim    lipgloss.Style
	frame  lipgloss.Style
	code   lipgloss.Style
	bold   lipgloss.Style
	picked lipgloss.Style // the selected row
	bar    lipgloss.Style // the title of a file in a diff
	dark   bool           // whether the terminal is

	// The lines of a diff that delta does not draw: added, deleted, and the same as before.
	added, deleted, same lipgloss.Style

	prose ansi.StyleConfig // Markdown
	last  *page            // what page drew last, in these colors
}

// CanOpenCloser implements [parser.DelimiterProcessor].
func (boldParser) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}

// IsDelimiter implements [parser.DelimiterProcessor].
func (boldParser) IsDelimiter(b byte) bool { return b == '*' }

// OnMatch implements [parser.DelimiterProcessor].
func (boldParser) OnMatch(consumes int) ast.Node { return ast.NewEmphasis(consumes) }

// Parse implements [parser.InlineParser].
func (b boldParser) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, segment := block.PeekLine()

	mark := parser.ScanDelimiter(line, block.PrecendingCharacter(), 2, b)
	if mark == nil {
		return nil
	}

	mark.Segment = segment.WithStop(segment.Start + mark.OriginalLength)
	block.Advance(mark.OriginalLength)
	pc.PushDelimiter(mark)

	return mark
}

// Trigger implements [parser.InlineParser].
func (boldParser) Trigger() []byte { return []byte{'*'} }

// Transform implements [parser.ASTTransformer].
func (paragraphs) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	// The walk ends with an error only where the function returns one.
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		next := n.NextSibling()
		if entering && n.Kind() == ast.KindParagraph && n.Parent().Kind() == ast.KindListItem &&
			next != nil && next.Kind() == ast.KindParagraph {
			end := ast.NewText()
			end.SetHardLineBreak(true)
			n.AppendChild(n, end)
		}

		return ast.WalkContinue, nil
	})
}

// Open implements [parser.BlockParser].
func (s shallow) Open(parent ast.Node, block text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, start := block.Position()

	// The parser of lists has to hear of each line, since it keeps notes in pc.
	opened, state := s.BlockParser.Open(parent, block, pc)
	if opened == nil {
		return nil, state
	}

	depth := 0

	for n := parent; n != nil; n = n.Parent() {
		if n.Kind() == ast.KindBlockquote || n.Kind() == ast.KindList {
			depth++
		}
	}

	if depth >= deepest {
		block.SetPosition(line, start)

		return nil, parser.NoChildren
	}

	return opened, state
}

// highlight puts the selected row's background behind text that has colors of its own. Each of them ends with a reset,
// which ends the background too.
func (t theme) highlight(text string) string {
	const reset = "\x1b[m"

	start, _, _ := strings.Cut(t.picked.Render(" "), " ")

	return start + strings.ReplaceAll(text, reset, reset+start) + reset
}

// line draws the first line of a Markdown text, for a place that has room for one line. It ends with a sign where more
// follows, and leaves out the marks of headings, code and bold words.
func (t theme) line(markdown string, plain lipgloss.Style) string {
	first, _, more := strings.Cut(strings.TrimSpace(markdown), "\n")
	source := []byte(flat(first))

	var drawn strings.Builder
	// The walk ends with an error only where the function returns one.
	_ = ast.Walk(lineParser.Parse(text.NewReader(source)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if part, ok := n.(*ast.Text); ok && entering {
			style := plain
			if n.Parent().Kind() == ast.KindCodeSpan {
				style = t.code
			}

			drawn.WriteString(style.Render(string(part.Segment.Value(source))))
		}

		return ast.WalkContinue, nil
	})

	if more {
		drawn.WriteString(plain.Render(" …"))
	}

	return drawn.String()
}

// markdown draws a Markdown text in w columns.
func (t theme) markdown(text string, w int) string {
	draw := goldmark.New(
		goldmark.WithParser(textParser()),
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRenderer(renderer.NewRenderer(renderer.WithNodeRenderers(
			util.Prioritized(ansi.NewRenderer(ansi.Options{WordWrap: w, Styles: t.prose}), 1)))),
	)

	var drawn strings.Builder
	if err := draw.Convert([]byte(untabbed(text)), &drawn); err != nil {
		return text
	}

	return strings.Trim(drawn.String(), "\n")
}

// page draws what a tab shows, or a Markdown text, in lines of w columns. It keeps the last one, since the board draws
// the same text for each key, event of the wheel and look. The caller must not change the lines.
func (t theme) page(text string, screen bool, w int) []string {
	if t.last.lines == nil || t.last.text != text || t.last.screen != screen || t.last.w != w {
		drawn := text
		if !screen {
			drawn = t.markdown(text, w)
		}

		*t.last = page{text: text, screen: screen, w: w, lines: folded(drawn, w)}
	}

	return t.last.lines
}

func newTheme(dark bool) theme {
	pick := func(light, dim string) string {
		if dark {
			return dim
		}

		return light
	}

	ink := func(light, dim string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(pick(light, dim)))
	}

	plainStyle := styles.LightStyleConfig
	if dark {
		plainStyle = styles.DarkStyleConfig
	}

	code := plainStyle.CodeBlock.Chroma
	of := func(p ansi.StylePrimitive) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(*p.Color))
	}

	return theme{
		dark:    dark,
		bar:     lipgloss.NewStyle().Background(lipgloss.Color(pick("#e4e9f0", "#1f2a3a"))),
		added:   of(code.GenericInserted),
		deleted: of(code.GenericDeleted),
		same:    of(code.Text),

		you:    ink("#0667d8", "#58a6ff"),
		agent:  ink("#7a48d6", "#bc8cff"),
		good:   ink("#116329", "#3fb950"),
		found:  ink("#9d5c00", "#e3b341"),
		bad:    ink("#cf222e", "#ff7b72"),
		dim:    ink("#57606a", "#8b949e"),
		frame:  ink("#6e7781", "#6e7681"),
		code:   ink("#0a6e7c", "#76d9e6"),
		bold:   lipgloss.NewStyle().Bold(true),
		picked: lipgloss.NewStyle().Background(lipgloss.Color(pick("#e6effc", "#17335a"))),
		prose:  prose(dark, pick("#0667d8", "#58a6ff"), pick("#0a6e7c", "#76d9e6"), pick("#57606a", "#8b949e")),
		last:   &page{},
	}
}

// prose is how Markdown looks: headings and code stand out by color alone, and nothing is indented but lists and code.
func prose(dark bool, heading, code, dim string) ansi.StyleConfig {
	c := styles.LightStyleConfig
	if dark {
		c = styles.DarkStyleConfig
	}

	none, one, two, bold := uint(0), uint(1), uint(2), true
	bar := "│ "
	c.Document = ansi.StyleBlock{Margin: &none}
	// Glamour takes a margin off both sides, and draws it on the left alone: the two columns of the bar. As an indent,
	// the bar would count for one, and each line that fills the width would break twice.
	c.BlockQuote = ansi.StyleBlock{Margin: &one, IndentToken: &bar}
	c.Heading = ansi.StyleBlock{BlockSuffix: "\n", Color: &heading, Bold: &bold}
	c.H1, c.H2, c.H3 = ansi.StyleBlock{}, ansi.StyleBlock{}, ansi.StyleBlock{}
	c.H4, c.H5, c.H6 = ansi.StyleBlock{}, ansi.StyleBlock{}, ansi.StyleBlock{}
	c.Code = ansi.StyleBlock{Color: &code}
	c.CodeBlock.StyleBlock = ansi.StyleBlock{Color: &dim, Margin: &two}
	c.HorizontalRule = ansi.StylePrimitive{Color: &dim, Format: "\n────────\n"}

	return c
}

// textParser reads Markdown that a person or a session wrote. Glamour would drop an HTML tag, and the address of a link
// where it stands apart from the link. So this parser knows neither, and both stay as they were written.
func textParser() parser.Parser {
	blocks := without(parser.DefaultBlockParsers(), parser.NewHTMLBlockParser())
	for i, b := range blocks {
		switch b.Value {
		case parser.NewBlockquoteParser(), parser.NewListParser():
			blocks[i].Value = shallow{b.Value.(parser.BlockParser)}
		}
	}

	return parser.NewParser(
		parser.WithBlockParsers(blocks...),
		parser.WithInlineParsers(without(parser.DefaultInlineParsers(), parser.NewRawHTMLParser())...),
		parser.WithASTTransformers(util.Prioritized(paragraphs{}, 1)),
	)
}

// untabbed fills each tab with spaces up to the next multiple of four columns, as Markdown reads it. A tab has no width
// of its own on the board.
func untabbed(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		parts := strings.Split(l, "\t")
		for k, part := range parts[:len(parts)-1] {
			parts[k] = part + strings.Repeat(" ", 4-lipgloss.Width(part)%4)
		}

		lines[i] = strings.Join(parts, "")
	}

	return strings.Join(lines, "\n")
}

// without leaves a parser out of parsers.
func without(parsers []util.PrioritizedValue, out any) []util.PrioritizedValue {
	return slices.DeleteFunc(parsers, func(p util.PrioritizedValue) bool {
		return reflect.TypeOf(p.Value) == reflect.TypeOf(out)
	})
}
