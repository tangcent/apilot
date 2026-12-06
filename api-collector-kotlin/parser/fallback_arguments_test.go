package parser

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const notRead = "the arguments of @%s were not read: the Kotlin grammar could only read this file without them"

// The grammar rejects the argument list that follows a property initialised to
// null when it is written like this. @Range is not read, so blanking it makes the
// file readable.
const rangeDamage = "    var first: String? = null\n\n" +
	"    @Range(min = Limits.ZERO.toLong() , max = Limits.ONE.toLong(), message = Messages.RANGE_ERROR)\n" +
	"    var second: Int? = null\n"

// The recovery blanks the arguments of every annotation outside argumentsRead, so
// each annotation the export reads arguments from must be in that list. Here an
// unrelated annotation damages the file, and each annotation reads as it does in
// the same file without the damage.
func TestFallbackKeepsTheArgumentsTheExportReads(t *testing.T) {
	for _, tc := range []struct {
		name       string
		annotation string
		onClass    bool // the annotation is on an annotation class, not on a property
	}{
		{name: "Deprecated", annotation: `@Deprecated("use v2")`},
		{name: "JsonFormat", annotation: `@JsonFormat(shape = JsonFormat.Shape.OBJECT)`},
		{name: "JsonSerialize", annotation: `@JsonSerialize(using = NumberSerializer::class, contentUsing = ItemSerializer::class)`},
		{name: "JsonValue", annotation: `@JsonValue(false)`},
		{name: "JsonRawValue", annotation: `@JsonRawValue(false)`},
		{name: "Retention", annotation: `@Retention(AnnotationRetention.RUNTIME)`, onClass: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			build := func(damaged bool) string {
				extra := ""
				if damaged {
					extra = rangeDamage
				}
				if tc.onClass {
					return "package p\n\nclass Holder {\n" + extra + "}\n\n" + tc.annotation + "\nannotation class Mark\n"
				}
				return "package p\n\nclass Holder {\n    " + tc.annotation + "\n    var target: Int = 0\n\n" + extra + "}\n"
			}
			annotationOf := func(source string) (Annotation, []string) {
				result := parseSource(t, "src/Holder.kt", source)
				var anns []Annotation
				if tc.onClass {
					anns = classNamed(t, result, "Mark").Annotations
				} else {
					for _, field := range classNamed(t, result, "Holder").Fields {
						if field.Name == "target" {
							anns = field.Annotations
						}
					}
				}
				for _, ann := range anns {
					if ann.Name == tc.name {
						return ann, result.Warnings
					}
				}
				t.Fatalf("no @%s read from:\n%s", tc.name, source)
				return Annotation{}, nil
			}

			p := newTestParser(t)
			for damaged, want := range map[bool]bool{false: false, true: true} {
				tree := p.parser.Parse([]byte(build(damaged)), nil)
				if got := tree.RootNode().HasError(); got != want {
					t.Fatalf("grammar error = %v, want %v for the source with damage = %v", got, want, damaged)
				}
				tree.Close()
			}

			clean, _ := annotationOf(build(false))
			recovered, warnings := annotationOf(build(true))
			if len(clean.Params) == 0 {
				t.Fatalf("@%s has no arguments in the clean source; the test checks nothing", tc.name)
			}
			if !reflect.DeepEqual(recovered.Params, clean.Params) {
				t.Errorf("@%s arguments after recovery = %v, want %v", tc.name, recovered.Params, clean.Params)
			}
			// Nothing was given up, so only the warning for the file is given.
			if len(warnings) != 1 || !strings.Contains(warnings[0], "could not parse this file as written") {
				t.Errorf("warnings = %q, want only the one for the file", warnings)
			}
		})
	}
}

// The arguments of some annotations are read, but a declaration is worth more
// than they are: when the grammar cannot parse the file with them in place, they
// are blanked as well, and the file is read without them. Each annotation that
// lost its arguments is named with its line.
func TestFallbackReadsAgainWithoutTheOptionalArguments(t *testing.T) {
	for _, tc := range []struct {
		name       string
		annotation string
		member     string // what the annotation is written on
	}{
		{name: "Deprecated", annotation: `@Deprecated(message = Messages.OLD.trim() , level = DeprecationLevel.WARNING)`, member: "var target: Int? = null"},
		{name: "JsonFormat", annotation: `@JsonFormat(pattern = Patterns.DATE.trim() , timezone = "GMT+8")`, member: "var target: Int? = null"},
		{name: "JsonSerialize", annotation: `@JsonSerialize(using = Names.ITEM.trim() , include = Include.ALWAYS)`, member: "var target: Int? = null"},
		{name: "JsonValue", annotation: `@JsonValue(value = Flags.ON.toBoolean() , )`, member: "var target: Int? = null"},
		{name: "JsonRawValue", annotation: `@JsonRawValue(value = Flags.ON.toBoolean() , )`, member: "var target: Int? = null"},
		{name: "Retention", annotation: `@Retention(value = Levels.RUNTIME.trim() , x = 1)`, member: "annotation class Mark"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "package p\n\nclass Holder {\n    var first: String? = null\n\n    " + tc.annotation + "\n    " + tc.member + "\n    var last: Int = 0\n}\n"
			result := parseSource(t, "src/File.kt", source)
			want := []string{
				"the Kotlin grammar could not parse this file as written",
				"src/File.kt:6: " + fmt.Sprintf(notRead, tc.name),
			}
			if len(result.Warnings) != len(want) {
				t.Fatalf("warnings = %q, want %d: %q", result.Warnings, len(want), want)
			}
			for i := range want {
				if !strings.Contains(result.Warnings[i], want[i]) {
					t.Errorf("warning %d = %q, want it to contain %q", i, result.Warnings[i], want[i])
				}
			}
			var fields []string
			for _, field := range classNamed(t, result, "Holder").Fields {
				fields = append(fields, field.Name)
			}
			wantFields := []string{"first", "target", "last"}
			if tc.name == "Retention" {
				wantFields = []string{"first", "last"}
				if !classNamed(t, result, "Mark").IsAnnotation {
					t.Errorf("Mark is not read as an annotation class")
				}
			}
			if !reflect.DeepEqual(fields, wantFields) {
				t.Errorf("fields of Holder = %v, want %v", fields, wantFields)
			}
		})
	}
}

// A file the first layer cannot read because of an annotation whose arguments are
// read is read the way it always was: every field of every class, a warning for
// each annotation that lost its arguments, and none for the annotations whose
// arguments are never read.
func TestFallbackKeepsEveryFieldOfClassesWithOptionalArguments(t *testing.T) {
	source := "package p\n\nimport java.util.Date\n\n" +
		"class RangeSpaceDto {\n    var a: String? = null\n\n" +
		"    @Range(min = Limits.ZERO.toLong() , max = Limits.ONE.toLong(), message = Messages.RANGE_ERROR)\n    var b: Int? = null\n    var c: Int = 0\n}\n\n" +
		"class FormatSpaceDto {\n    var a: String? = null\n\n" +
		"    @JsonFormat(pattern = Patterns.DATE.trim() , timezone = \"GMT+8\")\n    var b: Date? = null\n    var c: Int = 0\n}\n\n" +
		"class DeprecatedSpaceDto {\n    var a: String? = null\n\n" +
		"    @Deprecated(message = Messages.OLD.trim() , level = DeprecationLevel.WARNING)\n    var b: String? = null\n    var c: Int = 0\n}\n"
	result := parseSource(t, "src/File.kt", source)
	for _, name := range []string{"RangeSpaceDto", "FormatSpaceDto", "DeprecatedSpaceDto"} {
		var fields []string
		for _, field := range classNamed(t, result, name).Fields {
			fields = append(fields, field.Name)
		}
		if want := []string{"a", "b", "c"}; !reflect.DeepEqual(fields, want) {
			t.Errorf("fields of %s = %v, want %v", name, fields, want)
		}
	}
	want := []string{
		"the Kotlin grammar could not parse this file as written",
		"src/File.kt:16: " + fmt.Sprintf(notRead, "JsonFormat"),
		"src/File.kt:24: " + fmt.Sprintf(notRead, "Deprecated"),
	}
	if len(result.Warnings) != len(want) {
		t.Fatalf("warnings = %q, want %d: %q", result.Warnings, len(want), want)
	}
	for i := range want {
		if !strings.Contains(result.Warnings[i], want[i]) {
			t.Errorf("warning %d = %q, want it to contain %q", i, result.Warnings[i], want[i])
		}
	}
}

// Both texts can parse and still read differently: here the scanner takes the
// "@Deprecated(" inside the name of a function for an annotation, so blanking its
// arguments also blanks the property after it. The text with the arguments in
// place reads the property, the text without them does not, and the recovery
// keeps to the second, as it always did, naming the annotation that lost its
// arguments.
func TestFallbackReadsTheSecondTextWhenTheTwoTextsReadDifferently(t *testing.T) {
	source := "package g\n\nclass Z {\n    var a: String? = null\n    @Size(max = (1) , min = 0)\n    var b: String? = null\n}\n\n" +
		"class Spec {\n    fun `a @Deprecated( b`() = 1; var c: String? = null; fun `d )`() = 2\n}\n"
	fields := func(result *ParseResult, class string) []string {
		var names []string
		for _, field := range classNamed(t, result, class).Fields {
			names = append(names, field.Name)
		}
		return names
	}

	// Both texts parse, and the first reads the property that the second loses.
	p := newTestParser(t)
	kept := blankUnreadAnnotationArguments([]byte(source))
	blanked := blankOptionalAnnotationArguments(kept)
	keptTree, blankedTree := p.parser.Parse(kept, nil), p.parser.Parse(blanked, nil)
	defer keptTree.Close()
	defer blankedTree.Close()
	if keptTree.RootNode().HasError() || blankedTree.RootNode().HasError() {
		t.Fatal("both texts should parse")
	}
	if readsTheSame("src/Spec.kt", keptTree.RootNode(), kept, blankedTree.RootNode(), blanked) {
		t.Fatal("the two texts should read differently")
	}

	result := parseSource(t, "src/Spec.kt", source)
	if got, want := fields(result, "Z"), []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fields of Z = %v, want %v", got, want)
	}
	if got := fields(result, "Spec"); len(got) != 0 {
		t.Errorf("fields of Spec = %v, want none, as the text without the arguments reads it", got)
	}
	want := []string{
		"the Kotlin grammar could not parse this file as written",
		"src/Spec.kt:10: " + fmt.Sprintf(notRead, "Deprecated"),
	}
	if len(result.Warnings) != len(want) {
		t.Fatalf("warnings = %q, want %d: %q", result.Warnings, len(want), want)
	}
	for i := range want {
		if !strings.Contains(result.Warnings[i], want[i]) {
			t.Errorf("warning %d = %q, want it to contain %q", i, result.Warnings[i], want[i])
		}
	}
}

// The arguments of the optional annotations are blanked in a layer of their own,
// on top of the one that blanks the annotations nothing reads, and are listed
// with their lines when they are written with arguments.
func TestBlankOptionalAnnotationArguments(t *testing.T) {
	in := "@Size(max = 1) @JsonFormat(pattern = \"a\") @RequestParam(\"id\") @Deprecated(\"x\")\n@Retention() @Schema(description = \"d\")\n@JsonValue(false)"
	unread := blankUnreadAnnotationArguments([]byte(in))
	if got := string(unread); strings.Contains(got, "max = 1") || !strings.Contains(got, `pattern = "a"`) || !strings.Contains(got, `@Deprecated("x")`) {
		t.Fatalf("the first layer blanked %q", got)
	}
	var listed []string
	for _, o := range optionalArguments(unread) {
		listed = append(listed, fmt.Sprintf("%s:%d", o.name, o.line))
	}
	// @Retention() has no arguments to give up.
	if want := []string{"JsonFormat:1", "Deprecated:1", "JsonValue:3"}; !reflect.DeepEqual(listed, want) {
		t.Errorf("optional arguments = %v, want %v", listed, want)
	}
	got := string(blankOptionalAnnotationArguments(unread))
	for _, kept := range []string{`@RequestParam("id")`, `@Schema(description = "d")`, "@Retention()"} {
		if !strings.Contains(got, kept) {
			t.Errorf("the second layer blanked %q: %q", kept, got)
		}
	}
	for _, gone := range []string{`pattern = "a"`, `"x"`, "false"} {
		if strings.Contains(got, gone) {
			t.Errorf("the second layer kept %q: %q", gone, got)
		}
	}
	if len(got) != len(in) || strings.Count(got, "\n") != strings.Count(in, "\n") {
		t.Errorf("blanking must keep positions and line breaks: %q", got)
	}
}

// Two readings are the same when they hold the same classes, with the same
// fields, enum constants, functions, supertypes and annotation names, and the
// same type aliases. The arguments of the annotations do not count.
func TestSameReading(t *testing.T) {
	reading := func(mutate func(c *Class)) *ParseResult {
		c := Class{
			Name: "A", Package: "p", SuperClass: "Base", Interfaces: []string{"I"},
			EnumValues:  []string{"X"},
			Annotations: []Annotation{{Name: "Deprecated", Params: map[string]string{"value": "old"}}},
			Fields:      []Property{{Name: "f", Annotations: []Annotation{{Name: "JsonFormat", Params: map[string]string{"shape": "OBJECT"}}}}},
			Methods:     []Function{{Name: "m", Annotations: []Annotation{{Name: "GetMapping"}}}},
		}
		if mutate != nil {
			mutate(&c)
		}
		return &ParseResult{Classes: []Class{c}, TypeAliases: []TypeAlias{{Name: "T"}}}
	}
	for _, tc := range []struct {
		name   string
		mutate func(c *Class)
		want   bool
	}{
		{"identical", nil, true},
		{"the arguments of the annotations differ", func(c *Class) {
			c.Annotations = []Annotation{{Name: "Deprecated"}}
			c.Fields = []Property{{Name: "f", Annotations: []Annotation{{Name: "JsonFormat"}}}}
		}, true},
		{"a field is missing", func(c *Class) { c.Fields = nil }, false},
		{"a field is added", func(c *Class) { c.Fields = append(c.Fields, Property{Name: "g"}) }, false},
		{"a field loses an annotation", func(c *Class) { c.Fields[0].Annotations = nil }, false},
		{"an enum constant is missing", func(c *Class) { c.EnumValues = nil }, false},
		{"a function is missing", func(c *Class) { c.Methods = nil }, false},
		{"a function loses an annotation", func(c *Class) { c.Methods[0].Annotations = nil }, false},
		{"the supertype differs", func(c *Class) { c.SuperClass = "Other" }, false},
		{"an interface is missing", func(c *Class) { c.Interfaces = nil }, false},
		{"the class loses an annotation", func(c *Class) { c.Annotations = nil }, false},
		{"the class is renamed", func(c *Class) { c.Name = "B" }, false},
		{"the class is nested", func(c *Class) { c.Outer = "O" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameReading(reading(nil), reading(tc.mutate)); got != tc.want {
				t.Errorf("sameReading = %v, want %v", got, tc.want)
			}
			if got := sameReading(reading(tc.mutate), reading(nil)); got != tc.want {
				t.Errorf("sameReading, reversed = %v, want %v", got, tc.want)
			}
		})
	}
	t.Run("a class is missing", func(t *testing.T) {
		if sameReading(reading(nil), &ParseResult{TypeAliases: []TypeAlias{{Name: "T"}}}) {
			t.Error("a reading without the class is the same")
		}
	})
	t.Run("a type alias is missing", func(t *testing.T) {
		a := reading(nil)
		a.TypeAliases = nil
		if sameReading(a, reading(nil)) {
			t.Error("a reading without the alias is the same")
		}
	})
	t.Run("one of them failed", func(t *testing.T) {
		a := reading(nil)
		a.Error = fmt.Errorf("unsupported")
		if sameReading(a, reading(nil)) {
			t.Error("a reading that failed is the same as one that did not")
		}
	})
}

// Read from real trees, the text with the arguments in place and the text without
// them read the same when only the arguments differ, and not when the grammar
// makes a different structure of them.
func TestReadsTheSame(t *testing.T) {
	p := newTestParser(t)
	parse := func(source string) (*ParseResult, bool) {
		tree := p.parser.Parse([]byte(source), nil)
		defer tree.Close()
		result := &ParseResult{FilePath: "src/File.kt"}
		extractFile(tree.RootNode(), []byte(source), "src/File.kt", result, false)
		return result, tree.RootNode().HasError()
	}
	with := "package p\n\nclass A {\n    @JsonFormat(pattern = \"yyyy\")\n    var a: String = \"\"\n}\n"
	without := string(blankOptionalAnnotationArguments([]byte(with)))
	a, aErr := parse(with)
	b, bErr := parse(without)
	if aErr || bErr {
		t.Fatalf("the sources do not parse: %v %v", aErr, bErr)
	}
	if !sameReading(a, b) {
		t.Errorf("the arguments alone changed the reading:\n%v\n%v", readTokens(a), readTokens(b))
	}
	c, _ := parse("package p\n\nclass A {\n}\n")
	if sameReading(a, c) {
		t.Error("a class without the field reads the same")
	}
	tree := p.parser.Parse([]byte(with), nil)
	defer tree.Close()
	blankedTree := p.parser.Parse([]byte(without), nil)
	defer blankedTree.Close()
	if !readsTheSame("src/File.kt", tree.RootNode(), []byte(with), blankedTree.RootNode(), []byte(without)) {
		t.Error("readsTheSame says the two texts read differently")
	}
}

// Past the first step the recovery reads each declaration of the file on its own
// from the text with the arguments of the optional annotations blanked, as it
// always has: what is read and what is warned about is the same as before the
// optional annotations were listed.
func TestSecondStepReadsFromTheTextWithoutTheOptionalArguments(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		source string
		// warnings are what the file warns about, exactly.
		warnings []string
		// classes are the classes read, with their fields or constants.
		classes []string
	}{
		{
			// The first layer skips Holder, the second reads it in part.
			name: "a class with an optional annotation the grammar rejects",
			path: "src/Holder.kt",
			source: `package app

import com.fasterxml.jackson.annotation.JsonFormat

data class Holder(val id: Long, val code: String) {
    @JsonFormat(shape = JsonFormat.Shape.NUMBER, pattern = $$"$yyyy")
    var color: Color? = null
    val price: String = $$"price $x"
}

data class Other(
    val f0: String,
    val f1: String,
    val f2: String,
    val f3: String,
    val f4: String,
    val f5: String,
    val f6: String,
    val f7: String,
    val f8: String,
    val f9: String,
    val f10: String,
    val f11: String,
    val f12: String,
    val f13: String,
    val f14: String,
    val f15: String,
)

enum class Color { RED, GREEN }
`,
			warnings: []string{
				"src/Holder.kt:5: the Kotlin grammar reported a syntax error; each top-level declaration was read on its own",
				"src/Holder.kt:5: a declaration is skipped because the Kotlin grammar could not parse it",
			},
			classes: []string{
				"Holder[id code]",
				"Other[f0 f1 f2 f3 f4 f5 f6 f7 f8 f9 f10 f11 f12 f13 f14 f15]",
				"Color[RED GREEN]",
			},
		},
		{
			name: "a class whose members the grammar cannot read",
			path: "src/D.kt",
			source: `package c

class D {
    var a: String? = null
    @Deprecated($$"x$")
    var b: Map<String, List<Int>>? = mapOf()
    var c: Int = 0
    context(c: Ctx)
    fun f() = 1
}
`,
			warnings: []string{
				"src/D.kt:3: the Kotlin grammar reported a syntax error; each top-level declaration was read on its own",
				"src/D.kt:3: D is skipped because the Kotlin grammar could not parse it",
			},
		},
		{
			// A comment that names an annotation class is read back as one, and the
			// class is left empty, as it has always been.
			name: "a comment that names an annotation class",
			path: "src/Holder.kt",
			source: `package app

class Holder {
    // validated by the annotation class Checked below
    var name: String? = null
    var label: String = $$"cost in $"
}
`,
			warnings: []string{
				"src/Holder.kt:3: the Kotlin grammar reported a syntax error; each top-level declaration was read on its own",
			},
			classes: []string{"Holder[]", "Checked[]"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newTestParser(t)
			result, err := p.ParseSource(tc.path, []byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			if result.Error != nil {
				t.Fatal(result.Error)
			}
			if !reflect.DeepEqual(result.Warnings, tc.warnings) {
				t.Errorf("warnings = %q\nwant       %q", result.Warnings, tc.warnings)
			}
			var classes []string
			for _, c := range result.Classes {
				var members []string
				for _, f := range c.Fields {
					members = append(members, f.Name)
				}
				members = append(members, c.EnumValues...)
				classes = append(classes, c.Name+"["+strings.Join(members, " ")+"]")
			}
			if !reflect.DeepEqual(classes, tc.classes) {
				t.Errorf("classes = %q\nwant      %q", classes, tc.classes)
			}
		})
	}
}
