package parser

import (
	"reflect"
	"strings"
	"testing"
)

func TestBlankTypeListTrailingCommas(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{"a type argument list",
			`val x: Map<String, Int,> = mapOf()`,
			`val x: Map<String, Int > = mapOf()`},
		{"a type parameter list",
			`class Page<T,>(val items: List<T>)`,
			`class Page<T >(val items: List<T>)`},
		{"nested lists",
			`val x: Map<String, List<Int,>,> = mapOf()`,
			`val x: Map<String, List<Int > > = mapOf()`},
		{"line breaks before the >",
			"val x: Map<\n    String,\n    Int,\n> = mapOf()",
			"val x: Map<\n    String,\n    Int \n> = mapOf()"},
		{"a line comment before the >",
			"fun f(x: Set<String, // the names\n>) {}",
			"fun f(x: Set<String  // the names\n>) {}"},
		{"a block comment before the >",
			`fun f(x: Set<String, /* the names */>) {}`,
			`fun f(x: Set<String  /* the names */>) {}`},
		{"a comma in a string is not code",
			`val s = "a,>" + """b,>"""`,
			`val s = "a,>" + """b,>"""`},
		{"a comma in a character literal is not code",
			`val c = ','`,
			`val c = ','`},
		{"a comma in a comment is not code",
			"// a,>\n/* b, > */ val x = 1",
			"// a,>\n/* b, > */ val x = 1"},
		{"the trailing comma of value arguments",
			`val x = f(1, 2,)`,
			`val x = f(1, 2,)`},
		{"the trailing comma of a when condition",
			"val y = when (x) { 1, 2, -> 0\n else -> 1 }",
			"val y = when (x) { 1, 2, -> 0\n else -> 1 }"},
		{"the trailing comma of lambda parameters",
			`val f = { a: Int, b: Int, -> a + b }`,
			`val f = { a: Int, b: Int, -> a + b }`},
		{"a comparison after a comma",
			`val b = listOf(a, b > c)`,
			`val b = listOf(a, b > c)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := string(blankTypeListTrailingCommas([]byte(tc.in)))
			if got != tc.want {
				t.Fatalf("\n got  %q\n want %q", got, tc.want)
			}
			if len(got) != len(tc.in) {
				t.Fatalf("length changed: %d -> %d", len(tc.in), len(got))
			}
		})
	}
}

// The grammar rejects a trailing comma in every type argument and type
// parameter list. Kotlin allows one, and it means nothing, so a file written
// with it reads as the same file written without it, which the grammar parses.
// In each case ^ marks a trailing comma.
func TestTrailingCommaInATypeListReadsAsWithout(t *testing.T) {
	for _, tc := range []struct {
		name, body string
	}{
		{"property type", "class A {\n    val x: Set<String^> = setOf()\n}\n"},
		{"property type on lines of its own", "class A {\n    val x: Map<\n        String,\n        Int^\n    > = mapOf()\n}\n"},
		{"nullable type", "class A {\n    val x: Set<String^>? = null\n}\n"},
		{"function type", "class A {\n    val x: (Set<String^>) -> Unit = {}\n}\n"},
		{"star projection", "class A {\n    val x: Map<String, *^> = mapOf()\n}\n"},
		{"variance", "class A {\n    val x: Map<String, out Number^> = mapOf()\n}\n"},
		{"nested lists", "class A {\n    val x: Map<String, List<Int^>^> = mapOf()\n}\n"},
		{"return type", "class A {\n    fun f(): Set<String^> = setOf()\n}\n"},
		{"parameter type", "class A {\n    fun f(x: Set<String^>) {}\n}\n"},
		{"constructor property", "class A(val x: Set<String^>)\n"},
		{"constructor parameter on lines of its own",
			"class A(\n    private val x: Assembler<\n        Pair<String, List<Int>>^\n    >,\n    val y: Int,\n)\n\nclass Assembler<T>\n"},
		{"superclass", "open class Base<T>\n\nclass A : Base<String^>()\n"},
		{"interface", "interface Shape<T>\n\nclass A : Shape<String^>\n"},
		{"class type parameters", "class Page<T^>(val items: List<T>)\n"},
		{"class type parameters on lines of its own", "class Pair2<\n    A,\n    B^\n>(val a: A, val b: B)\n"},
		{"function type parameters", "class A {\n    fun <T^> f(x: T): T = x\n}\n"},
		{"where clause", "class A {\n    fun <T> f(x: T): T where T : Comparable<T^> = x\n}\n"},
		{"type alias", "typealias Names = Map<String, List<Int^>^>\n"},
		{"type alias parameters", "typealias Names<T^> = List<T>\n"},
		{"call type arguments", "class A {\n    val x = listOf<String^>()\n\n    fun f() = mapOf<String, Int^>()\n}\n"},
		// The blanked comma leaves a space after the name it follows; a name
		// that ends in in or out keeps its letters.
		{"names that end in in or out",
			"open class Base<T>\n\nclass Admin\n\nclass Layout\n\nclass A : Base<Domain^>() {\n" +
				"    val x: Map<String, Plugin^> = mapOf()\n\n    val y: Map<String, out Checkout^> = mapOf()\n\n" +
				"    fun f(admins: List<Admin^>): List<\n        Layout^\n    > = listOf()\n}\n"},
		{"annotated type arguments",
			"class A {\n    fun f(\n        settings: Map<\n            @Pattern(regexp = \"[a-z]+\")\n            String,\n            @NotNull @Valid\n            Setting^\n        >,\n    ) {}\n}\n\nclass Setting\n"},
		{"a controller",
			"@RestController\n@RequestMapping(\"/tags\")\nclass TagController {\n    /** Lists the tags. */\n    @GetMapping\n    fun list(@RequestParam(\"group\") group: String): Map<String, List<Int^>^> = mapOf()\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "package p\n\n" + tc.body
			withComma := strings.ReplaceAll(body, "^", ",")
			without := strings.ReplaceAll(body, "^", "")

			p := newTestParser(t)
			for source, rejected := range map[string]bool{withComma: true, without: false} {
				tree := p.parser.Parse([]byte(source), nil)
				if got := tree.RootNode().HasError(); got != rejected {
					t.Fatalf("grammar error = %v, want %v for:\n%s", got, rejected, source)
				}
				tree.Close()
			}

			recovered := parseResult(t, p, withComma)
			want := parseResult(t, p, without)
			if len(want.Warnings) != 0 {
				t.Fatalf("the source without the comma has warnings: %q", want.Warnings)
			}
			if len(recovered.Warnings) != 1 || !strings.Contains(recovered.Warnings[0],
				"src/A.kt:") || !strings.Contains(recovered.Warnings[0], "the trailing commas of type lists ignored") {
				t.Errorf("warnings = %q, want one naming the file and the trailing commas", recovered.Warnings)
			}
			if len(want.Classes)+len(want.TypeAliases) == 0 {
				t.Fatal("the source reads nothing; the case checks nothing")
			}
			if gotClasses, wantClasses := withoutLayout(recovered.Classes), withoutLayout(want.Classes); !reflect.DeepEqual(gotClasses, wantClasses) {
				t.Errorf("classes:\n got  %+v\n want %+v", gotClasses, wantClasses)
			}
			if !reflect.DeepEqual(recovered.TypeAliases, want.TypeAliases) {
				t.Errorf("type aliases:\n got  %+v\n want %+v", recovered.TypeAliases, want.TypeAliases)
			}
		})
	}
}

// The warning names the trailing commas only for a file that had one: a file
// the recovery reads for another reason is named as before.
func TestRecoveredFileWithoutTrailingCommaKeepsItsWarning(t *testing.T) {
	result := parseSource(t, "src/A.kt", "package p\n\nclass Holder {\n"+rangeDamage+"    val x: Map<String, Int> = mapOf()\n}\n")
	const want = ": the Kotlin grammar could not parse this file as written; it was read with the arguments of " +
		"annotations the export does not use (such as validation messages) ignored"
	if len(result.Warnings) != 1 || !strings.HasPrefix(result.Warnings[0], "src/A.kt:") || !strings.HasSuffix(result.Warnings[0], want) {
		t.Fatalf("warnings = %q, want one ending %q", result.Warnings, want)
	}
}

// When a file has a trailing comma and a declaration the grammar still cannot
// read, each top-level declaration is read on its own: the comma does not take
// its declaration down with the damaged one.
func TestTrailingCommaInADamagedFile(t *testing.T) {
	source := "package p\n\n" +
		"class First {\n    val x: Map<String, Int,> = mapOf()\n}\n\n" +
		"class Broken {\n    var c: String? = )\n}\n\n" +
		"class Last<T,>(val items: List<T>)\n"
	p := newTestParser(t)
	result := parseResult(t, p, source)
	names := classNames(result)
	if !reflect.DeepEqual(names, []string{"First", "Last"}) {
		t.Fatalf("classes = %v, want First and Last", names)
	}
	first := classNamed(t, result, "First")
	if len(first.Fields) != 1 || first.Fields[0].Type != "Map<String,Int>" {
		t.Errorf("First.x = %+v", first.Fields)
	}
	if last := classNamed(t, result, "Last"); !reflect.DeepEqual(last.TypeParameters, []string{"T"}) {
		t.Errorf("Last type parameters = %v", last.TypeParameters)
	}
	warnings := strings.Join(result.Warnings, "\n")
	if !strings.Contains(warnings, "Broken is skipped") {
		t.Errorf("warnings = %q, want Broken named", result.Warnings)
	}
	for _, name := range []string{"First is skipped", "Last is skipped"} {
		if strings.Contains(warnings, name) {
			t.Errorf("warnings = %q: an intact declaration was skipped", result.Warnings)
		}
	}
}

// A controller file the grammar still cannot read once its trailing commas are
// dropped fails, and names the line of what is left, not of a comma.
func TestTrailingCommaDoesNotHideAnotherError(t *testing.T) {
	source := "package p\n\n" +
		"@RestController\n" +
		"class TagController {\n" +
		"    @GetMapping(\"/tags\")\n" +
		"    fun tags(): Map<String, Int,> = mapOf()\n" +
		"}\n\n" +
		"annotation class Marker(val groups: Array<String> = [])\n"
	p := newTestParser(t)
	result, err := p.ParseSource("src/A.kt", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	if result.Error == nil {
		t.Fatalf("expected the controller file to fail; classes = %v", classNames(result))
	}
	if !strings.Contains(result.Error.Error(), "src/A.kt:9:") {
		t.Errorf("error = %v, want the line of the annotation class (9)", result.Error)
	}
}

// withoutLayout copies classes with the whitespace taken out of what is kept as
// written: function bodies and default values. Where the comma was, the
// recovered text holds a space; neither is read for a type, and a default value
// is read only when it is a string literal or a name.
func withoutLayout(classes []Class) []Class {
	squeeze := func(s string) string { return strings.Join(strings.Fields(s), "") }
	out := make([]Class, len(classes))
	for i, c := range classes {
		c.Fields = append([]Property(nil), c.Fields...)
		for j := range c.Fields {
			c.Fields[j].DefaultValue = squeeze(c.Fields[j].DefaultValue)
		}
		c.Methods = append([]Function(nil), c.Methods...)
		for j := range c.Methods {
			m := &c.Methods[j]
			m.Body = squeeze(m.Body)
			m.Parameters = append([]Parameter(nil), m.Parameters...)
			for k := range m.Parameters {
				m.Parameters[k].DefaultValue = squeeze(m.Parameters[k].DefaultValue)
			}
		}
		out[i] = c
	}
	return out
}

func parseResult(t *testing.T, p *Parser, source string) *ParseResult {
	t.Helper()
	result, err := p.ParseSource("src/A.kt", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	if result.Error != nil {
		t.Fatalf("%v\n%s", result.Error, source)
	}
	return result
}
