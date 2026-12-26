package parsed

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	east "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

// MarkdownPart is one piece of a Markdown document as goldmark reads it:
// prose, a code span, a code block, or raw HTML, with the line it starts on.
type MarkdownPart struct {
	Kind string // "text", "code-span", "code-block" or "html"
	Text string
	Line int
}

// The kinds of a MarkdownPart.
const (
	MarkdownText      = "text"
	MarkdownCodeSpan  = "code-span"
	MarkdownCodeBlock = "code-block"
	MarkdownHTML      = "html"
)

// Markdown is a Markdown file of the tree, as goldmark parses it, in the
// order it is written. Prose is given a run of text at a time, so a phrase
// broken by emphasis or a link is two parts.
func (r *Tree) Markdown(t testing.TB, rel string) []MarkdownPart {
	t.Helper()
	return MarkdownOf(r.read(t, rel))
}

// MarkdownOf parses Markdown a parse handed over as a value.
func MarkdownOf(src []byte) []MarkdownPart {
	doc := parser.New().Parse(src)
	line := func(offset int) int { return bytes.Count(src[:max(offset, 0)], []byte("\n")) + 1 }
	var out []MarkdownPart
	add := func(kind, body string, start int) { out = append(out, MarkdownPart{kind, body, line(start)}) }
	block := func(kind string, lines text.Lines) {
		start := 0
		if segments := lines.Segments(); len(segments) > 0 {
			start = segments[0].Start
		}
		add(kind, string(lines.Bytes(src)), start)
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Text:
			add(MarkdownText, string(n.Value.Bytes(src)), n.Value.Index().Start)
		case *ast.CodeSpan:
			add(MarkdownCodeSpan, string(n.Value.Bytes(src)), n.Value.Index().Start)
		case *ast.CodeBlock:
			block(MarkdownCodeBlock, n.Value)
		case *ast.HTMLBlock:
			block(MarkdownHTML, n.Value)
		case *ast.RawHTML:
			add(MarkdownHTML, string(n.Value.Bytes(src)), n.Value.Index().Start)
		}
		return ast.WalkContinue, nil
	})
	return out
}

// MarkdownTables is every table of a Markdown file, as GitHub's table
// extension reads it: each table its rows, the header first, and each row
// its cells. A cell is its text, with strong emphasis kept as ** so a table
// that marks a name in bold can be read for it.
func (r *Tree) MarkdownTables(t testing.TB, rel string) [][][]string {
	t.Helper()
	return MarkdownTablesOf(r.read(t, rel))
}

// MarkdownTablesOf reads the tables of Markdown a parse handed over.
func MarkdownTablesOf(src []byte) [][][]string {
	doc := parser.New(parser.WithExtensions(extension.TableParser)).Parse(src)
	var tables [][][]string
	var cellText func(n ast.Node) string
	cellText = func(n ast.Node) string {
		var b strings.Builder
		for c := range n.Children() {
			switch c := c.(type) {
			case *ast.Text:
				b.Write(c.Value.Bytes(src))
			case *ast.Strong:
				b.WriteString("**" + cellText(c) + "**")
			case *ast.CodeSpan:
				b.WriteString("`" + string(c.Value.Bytes(src)) + "`")
			default:
				b.WriteString(cellText(c))
			}
		}
		return b.String()
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		table, ok := n.(*east.Table)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		var rows [][]string
		add := func(row ast.Node) {
			var cells []string
			for cell := range row.Children() {
				cells = append(cells, strings.TrimSpace(cellText(cell)))
			}
			rows = append(rows, cells)
		}
		for part := range table.Children() {
			body, ok := part.(*east.TableBody)
			if !ok {
				add(part)
				continue
			}
			for row := range body.Children() {
				add(row)
			}
		}
		tables = append(tables, rows)
		return ast.WalkSkipChildren, nil
	})
	return tables
}
