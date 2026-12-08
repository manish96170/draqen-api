package richtext

import (
	"bufio"
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	ghtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

// codeNorm compares code without trailing blanks per line and without trailing blank lines: goldmark empties a whitespace-only
// line of a fenced block, which is not a structural difference.
func codeNorm(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

// parseSig parses md as CommonMark with the GFM extensions (tables, strikethrough, linkify, task lists) and returns the
// structure and the text of the result; raw HTML and autolinks show as RAWHTML and AUTOLINK, which a document never contains.
// gfm is the GFM extension set. goldmark's default email pattern accepts a backtick in the local part, so "m`a@b.co`" is
// autolinked there but not by the GFM spec (alphanumerics and . - _ + only); the spec pattern is used.
var mdParser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList,
	extension.NewLinkify(extension.WithLinkifyEmailRegexp(regexp.MustCompile(`^[a-zA-Z0-9._+-]+@[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)+`)))))

func parseSig(md string) string {
	src := []byte(md)
	root := mdParser.Parser().Parse(text.NewReader(src))
	return (&rbWalk{src: src}).blocks(root)
}

type rbWalk struct{ src []byte }

func (w *rbWalk) blocks(n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		b.WriteString(w.block(c))
	}
	return b.String()
}

func (w *rbWalk) block(n ast.Node) string {
	switch n := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		if t := norm(w.inline(n)); t != "" {
			return "P(" + t + ")"
		}
		return ""
	case *ast.Heading:
		return fmt.Sprintf("H%d(%s)", n.Level, norm(w.inline(n)))
	case *ast.List:
		tag := "UL"
		if n.IsOrdered() {
			tag = fmt.Sprintf("OL%d", max(n.Start, 1))
		}
		return tag + "[" + w.blocks(n) + "]"
	case *ast.ListItem:
		return "LI[" + w.blocks(n) + "]"
	case *ast.Blockquote:
		return "BQ[" + w.blocks(n) + "]"
	case *ast.ThematicBreak:
		return "HR"
	case *ast.FencedCodeBlock:
		return "CODE(" + codeNorm(w.raw(n)) + ")"
	case *ast.HTMLBlock, *ast.CodeBlock:
		return "RAWHTML"
	case *east.Table:
		return "T[" + w.blocks(n) + "]"
	case *east.TableHeader, *east.TableRow:
		return "R[" + w.blocks(n) + "]"
	case *east.TableCell:
		return "C(" + norm(w.inline(n)) + ")"
	}
	return w.blocks(n)
}

func (w *rbWalk) raw(n ast.Node) string {
	var b strings.Builder
	for i := 0; i < n.Lines().Len(); i++ {
		s := n.Lines().At(i)
		b.Write(s.Value(w.src))
	}
	return b.String()
}

func (w *rbWalk) inline(n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			v := c.Segment.Value(w.src)
			b.WriteString(w.textOf(v))
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteString("\n")
			}
		case *ast.String:
			b.Write(c.Value)
		case *ast.CodeSpan:
			b.WriteString(strings.ReplaceAll(w.raw2(c), "\n", " "))
		case *ast.AutoLink:
			b.WriteString("AUTOLINK")
		case *ast.RawHTML:
			b.WriteString("RAWHTML")
		case *east.TaskCheckBox:
			b.WriteString(map[bool]string{false: "[ ] ", true: "[x] "}[c.IsChecked])
		default:
			b.WriteString(w.inline(c))
		}
	}
	return b.String()
}

func (w *rbWalk) raw2(n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			b.Write(t.Segment.Value(w.src))
		}
	}
	return b.String()
}

// textOf applies the escapes and entities of CommonMark the way the HTML renderer does, then decodes the HTML result.
func (w *rbWalk) textOf(v []byte) string {
	var buf bytes.Buffer
	bw := bufio.NewWriter(&buf)
	ghtml.DefaultWriter.Write(bw, v)
	_ = bw.Flush()
	return html.UnescapeString(buf.String())
}
