package parser

import (
	"fmt"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
)

// foldedDeclaration returns the expression a top-level declaration was folded
// into, or nil when node is not one. The grammar can read a class, an interface
// or an object whose annotations have arguments as an annotated expression: each
// annotation an annotated_expression, and `class Name { ... }` an infix of
// `class`, `Name` and the body read as a lambda (`abstract class Name(...)`, an
// infix of `abstract`, `class` and a call). It reports no error. class,
// interface and object are hard keywords, never names, so an identifier spelled
// as one shows the fold.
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
	if expr == nil || expr.Kind() != "infix_expression" {
		return nil
	}
	for i := uint(0); i < expr.ChildCount(); i++ {
		child := expr.Child(i)
		if child.Kind() != "identifier" {
			continue
		}
		switch child.Utf8Text(source) {
		case "class", "interface", "object":
			return expr
		}
	}
	return nil
}

// readFoldedDeclaration reads the declaration node was folded from, decl being
// the expression foldedDeclaration found in it. In the fold an annotation with
// arguments on its own line no longer belongs to the member under it, so the
// body cannot be read as it is. The declaration is parsed again on its own with
// its annotations blanked out, positions and line breaks kept, which the grammar
// reads as the declaration it is; the annotations are read from the fold.
//
// A declaration that still does not read is not dropped silently: a controller
// fails the run, as a controller file the recovery cannot read does, and
// anything else is skipped with a warning, so that it shows up as an unresolved
// type wherever it is used.
func readFoldedDeclaration(node, decl *tree_sitter.Node, source []byte, packageName, filePath string, imports []Import, result *ParseResult) {
	anns, err := collectAnnotatedExpression(node, source, filePath)
	if err != nil {
		result.Error = err
		return
	}
	start, end := int(node.StartByte()), int(node.EndByte())
	text := isolate(source, span{start, end})
	for k := start; k < int(decl.StartByte()); k++ {
		if text[k] != '\n' && text[k] != '\r' {
			text[k] = ' '
		}
	}

	read := &ParseResult{FilePath: filePath}
	found := false
	if tree := parseAlone(text); tree != nil {
		root := tree.RootNode()
		if !root.HasError() {
			for i := uint(0); i < root.ChildCount(); i++ {
				child := root.Child(i)
				if child.Kind() != "class_declaration" && child.Kind() != "object_declaration" {
					continue
				}
				if int(child.StartByte()) < int(decl.StartByte()) || int(child.EndByte()) > end {
					continue
				}
				before := len(read.Classes)
				if err := extractClass(child, text, packageName, filePath, imports, "", read); err != nil {
					result.Error = err
					tree.Close()
					return
				}
				// The class itself is appended after the classes nested in it.
				if !found && len(read.Classes) > before {
					own := &read.Classes[len(read.Classes)-1]
					own.Annotations = mergeAnnotations(anns, own.Annotations)
					found = true
				}
			}
		}
		tree.Close()
	}
	if found {
		result.Classes = append(result.Classes, read.Classes...)
		return
	}

	name := foldedName(decl, source)
	line := node.StartPosition().Row + 1
	for _, ann := range anns {
		if IsControllerAnnotation(ann.Name) {
			result.Error = fmt.Errorf("%s:%d: failed to parse Kotlin source: the grammar read the declaration of %s as an expression",
				filePath, line, name)
			return
		}
	}
	result.Warnings = append(result.Warnings, fmt.Sprintf(
		"%s:%d: %s is skipped because the Kotlin grammar read it as an expression", filePath, line, name))
}

// foldedName names a folded declaration: the identifier after its keyword, or
// the callee of the call that follows it when it has a constructor.
func foldedName(decl *tree_sitter.Node, source []byte) string {
	keyword := false
	for i := uint(0); i < decl.ChildCount(); i++ {
		child := decl.Child(i)
		switch child.Kind() {
		case "identifier":
			text := child.Utf8Text(source)
			if keyword {
				return text
			}
			keyword = text == "class" || text == "interface" || text == "object"
		case "call_expression":
			if keyword {
				if callee := firstChildOfKind(child, "identifier"); callee != nil {
					return callee.Utf8Text(source)
				}
			}
		}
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
