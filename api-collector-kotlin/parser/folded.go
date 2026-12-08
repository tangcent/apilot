package parser

import (
	"fmt"
	"regexp"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
)

// foldedDeclaration returns the expression a top-level declaration was folded
// into, or nil when node is not one. The grammar can read a class, an interface
// or an object whose annotations have arguments as an annotated expression: each
// annotation an annotated_expression, and `class Name { ... }` an infix of
// `class`, `Name` and the body read as a lambda. It reports no error. Modifiers
// and type parameters put the keyword further down the left operand:
// `abstract class Name { ... }` is an infix of `abstract`, `class` and a call,
// `public open class Name { ... }` an infix whose left operand is the infix of
// `public`, `open` and `class`, and `open class Name<T> { ... }` comparisons
// whose leftmost operand is the infix of `open`, `class` and `Name`. class,
// interface and object are hard keywords, never names, so an identifier spelled
// as one on that path shows the fold.
func foldedDeclaration(node *tree_sitter.Node, source []byte) *tree_sitter.Node {
	expr := node
	for expr != nil && expr.Kind() == "annotated_expression" {
		var next *tree_sitter.Node
		for i := uint(0); i < expr.ChildCount(); i++ {
			switch child := expr.Child(i); child.Kind() {
			case "annotation", "parenthesized_expression", "value_arguments",
				"line_comment", "block_comment":
			default:
				next = child
			}
		}
		expr = next
	}
	// Down the left operands, through infixes and comparisons only.
	for left := expr; left != nil; {
		switch left.Kind() {
		case "infix_expression", "binary_expression":
		default:
			return nil
		}
		for i := uint(0); i < left.ChildCount(); i++ {
			child := left.Child(i)
			if child.Kind() != "identifier" {
				continue
			}
			switch child.Utf8Text(source) {
			case "class", "interface", "object":
				return expr
			}
		}
		left = left.Child(0)
	}
	return nil
}

// readFoldedDeclaration reads the declaration node was folded from, decl being
// the expression foldedDeclaration found in it, and returns the byte the text it
// read reaches to. In the fold an annotation with arguments on its own line no
// longer belongs to the member under it, so the body cannot be read as it is.
// The declaration is parsed again on its own with its annotations blanked out,
// positions and line breaks kept, which the grammar reads as the declaration it
// is, and read as a file is; the annotations are read from the fold.
//
// A fold can also take in the KDoc and the annotations of the declaration after
// it, which then stand alone after the folded declaration when it is parsed
// again. That declaration is parsed together with it, so that they go to it, and
// the caller does not read it again: it reads nothing before the byte returned.
//
// A declaration that still does not read is not dropped silently. As in the
// recovery of a file the grammar rejects (parseDamaged), a file that declares a
// controller fails the run, since skipping part of it could drop endpoints, an
// interface's that a controller beside it inherits included; anything else is
// skipped with a warning, so that it shows up as an unresolved type wherever it
// is used.
func readFoldedDeclaration(node, decl *tree_sitter.Node, source []byte, filePath string, result *ParseResult) int {
	anns, err := collectAnnotatedExpression(node, source, filePath)
	if err != nil {
		result.Error = err
		return int(node.EndByte())
	}
	name := foldedName(decl.Utf8Text(source))
	start, end := int(node.StartByte()), int(node.EndByte())
	next := node.NextSibling()

	var read *ParseResult
	for read == nil {
		text := isolate(source, span{start, end})
		for k := start; k < int(decl.StartByte()); k++ {
			if text[k] != '\n' && text[k] != '\r' {
				text[k] = ' '
			}
		}
		tree := parseAlone(text)
		if tree == nil {
			break
		}
		root := tree.RootNode()
		switch {
		case root.HasError() || stillFolded(root, text, decl):
			tree.Close()
			read = &ParseResult{}
			continue
		case danglingAnnotations(root, text):
			// Take in the next declaration, and parse again.
			for next != nil && (int(next.EndByte()) <= end || isComment(next)) {
				next = next.NextSibling()
			}
			if next != nil {
				end = int(next.EndByte())
				tree.Close()
				continue
			}
		}
		read = &ParseResult{FilePath: filePath}
		extractFile(root, text, filePath, read, false)
		tree.Close()
	}

	found := false
	if read != nil && read.Error == nil {
		for i := range read.Classes {
			if c := &read.Classes[i]; !found && c.Outer == "" && c.Name == name {
				c.Annotations = mergeAnnotations(anns, c.Annotations)
				found = true
			}
		}
	}
	if found {
		result.Classes = append(result.Classes, read.Classes...)
		result.TypeAliases = append(result.TypeAliases, read.TypeAliases...)
		result.Warnings = append(result.Warnings, read.Warnings...)
		return end
	}
	if read != nil && read.Error != nil {
		result.Error = read.Error
		return end
	}

	line := node.StartPosition().Row + 1
	if declaresController(source) {
		result.Error = fmt.Errorf("%s:%d: failed to parse Kotlin source: the grammar read the declaration of %s as an expression",
			filePath, line, name)
		return int(node.EndByte())
	}
	result.Warnings = append(result.Warnings, fmt.Sprintf(
		"%s:%d: %s is skipped because the Kotlin grammar read it as an expression", filePath, line, name))
	return int(node.EndByte())
}

// stillFolded reports whether the declaration decl starts is folded again in
// the text parsed without its annotations, which would only read it once more.
func stillFolded(root *tree_sitter.Node, text []byte, decl *tree_sitter.Node) bool {
	for i := uint(0); i < root.ChildCount(); i++ {
		child := root.Child(i)
		if child.StartByte() <= decl.StartByte() && child.EndByte() > decl.StartByte() && foldedDeclaration(child, text) != nil {
			return true
		}
	}
	return false
}

// danglingAnnotations reports whether the last thing a parse holds, comments
// aside, is annotations of no declaration: those of the next one, taken into the
// fold.
func danglingAnnotations(root *tree_sitter.Node, text []byte) bool {
	for i := int(root.ChildCount()) - 1; i >= 0; i-- {
		child := root.Child(uint(i))
		if isComment(child) {
			continue
		}
		if child.Kind() != "annotated_expression" {
			return false
		}
		_, annotationClass := annotationClassName(child, text)
		return !annotationClass && foldedDeclaration(child, text) == nil
	}
	return false
}

func isComment(node *tree_sitter.Node) bool {
	return node.Kind() == "line_comment" || node.Kind() == "block_comment"
}

// foldedKeyword finds the name after the first class, interface or object
// keyword of a declaration's text, with its backticks when it is written in
// them, as the extractor names the class.
var foldedKeyword = regexp.MustCompile("\\b(?:class|interface|object)\\s+(`[^`\\r\\n]+`|[\\p{L}_][\\p{L}\\p{N}_]*)")

// foldedName names a folded declaration by the name its text gives it after the
// keyword, whatever shape the grammar folded it into.
func foldedName(text string) string {
	if m := foldedKeyword.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return "a declaration"
}

// parseAlone parses text with a parser of its own. extractFile has none at
// hand, and a folded declaration is rare enough that making one costs nothing
// that counts. It returns nil when the parser cannot be made or gives no tree.
func parseAlone(text []byte) *tree_sitter.Tree {
	p, err := NewParser()
	if err != nil {
		return nil
	}
	defer p.Close()
	return p.parser.Parse(text, nil)
}
