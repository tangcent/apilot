package parser

import (
	"reflect"
	"strings"
	"testing"
)

// folds reports whether the grammar folds a top-level declaration of src into
// an annotated expression.
func folds(t *testing.T, p *Parser, src string) bool {
	t.Helper()
	tree := p.parser.Parse([]byte(src), nil)
	defer tree.Close()
	root := tree.RootNode()
	if root.HasError() {
		t.Fatalf("the grammar reports an error in:\n%s", src)
	}
	for i := uint(0); i < root.ChildCount(); i++ {
		if foldedDeclaration(root.Child(i), []byte(src)) != nil {
			return true
		}
	}
	return false
}

// extractAsParsed reads src from the tree the grammar gives it as it is,
// without the line break ParseSource appends.
func extractAsParsed(t *testing.T, p *Parser, src string) *ParseResult {
	t.Helper()
	tree := p.parser.Parse([]byte(src), nil)
	defer tree.Close()
	result := &ParseResult{FilePath: "src/A.kt"}
	extractFile(tree.RootNode(), []byte(src), "src/A.kt", result, false)
	return result
}

const foldHeader = "package p\n\n"

// Declarations the grammar folds when they end a file without a line break.
// Each reads, from the fold, as it does from the same file ending with one.
var foldedCases = []struct{ name, src string }{
	{"controller", "/** The demo. */\n@RestController\n@RequestMapping(\"/demo\")\nclass DemoController {\n" +
		"    @GetMapping(\"/hello\")\n    fun hello(): String = \"hello\"\n}"},
	{"controller with members of every kind",
		"/** The demo. */\n@RestController\n@RequestMapping(\"/demo\")\nclass DemoController {\n" +
			"    /** The value. */\n    @JsonProperty(\"v\")\n    var value: String? = null\n\n" +
			"    private val fs = 1\n\n" +
			"    /** Gets one. */\n    @GetMapping(\"/get\")\n" +
			"    fun get(@RequestParam(\"id\") id: Long = 1, @RequestBody body: Body): Map<String, Int> = mapOf()\n\n" +
			"    @PostMapping\n    fun post(): Unit {\n        return\n    }\n\n" +
			"    class Inner(val a: Int)\n\n" +
			"    data class Data(val b: String)\n\n" +
			"    object Holder {\n        const val X = \"x\"\n    }\n\n" +
			"    enum class Kind { A, B }\n}"},
	{"annotations over several lines, with comments between",
		"@RestController\n// the base path\n@RequestMapping(\n    value = [\"/demo\"],\n    produces = [\"application/json\"],\n)\n/* access */\n@PreAuthorize(\"hasRole('ADMIN')\")\nclass DemoController {\n" +
			"    @GetMapping(\"/hello\")\n    fun hello(): String = \"hello\"\n}"},
	{"interface", "@FeignClient(name = \"orders\", path = \"/orders\")\n@Deprecated(\"use v2\")\ninterface OrderClient {\n" +
		"    @GetMapping(\"/{id}\")\n    fun get(@PathVariable(\"id\") id: Long): String\n}"},
	{"companion object", "@RestController\n@RequestMapping(\"/demo\")\nclass DemoController {\n" +
		"    @GetMapping(PATH)\n    fun hello(): String = \"hello\"\n\n" +
		"    companion object {\n        const val PATH = \"/hello\"\n    }\n}"},
}

func TestFoldedDeclarationReadsAsWritten(t *testing.T) {
	p := newTestParser(t)
	for _, tc := range foldedCases {
		t.Run(tc.name, func(t *testing.T) {
			src := foldHeader + tc.src
			if !folds(t, p, src) {
				t.Fatalf("the grammar does not fold the case; it checks nothing:\n%s", src)
			}
			if folds(t, p, src+"\n") {
				t.Fatalf("the grammar folds the case with a line break at the end too:\n%s", src)
			}
			got := extractAsParsed(t, p, src)
			want := extractAsParsed(t, p, src+"\n")
			if got.Error != nil || want.Error != nil {
				t.Fatalf("errors: %v, %v", got.Error, want.Error)
			}
			if len(want.Classes) == 0 {
				t.Fatal("nothing is read; the case checks nothing")
			}
			if !reflect.DeepEqual(got.Classes, want.Classes) {
				t.Errorf("classes:\n got  %+v\n want %+v", got.Classes, want.Classes)
			}
			if len(got.Warnings) != 0 {
				t.Errorf("warnings = %q", got.Warnings)
			}
		})
	}
}

// A file that does not end with a line break reads as the same file with one.
func TestSourceWithoutAFinalLineBreak(t *testing.T) {
	cases := []struct{ name, src string }{
		{"a comment at the end", "class A {\n    val a: Int = 1\n}\n// the end"},
		{"an enum at the end", "enum class Kind {\n    A,\n    B,\n}"},
		{"a constant at the end", "class A\n\nconst val NAME = \"a\""},
		{"a type alias at the end", "class A\n\ntypealias Names = List<String>"},
		{"line breaks of CRLF", "@RestController\r\n@RequestMapping(\"/demo\")\r\nclass DemoController {\r\n    @GetMapping(\"/hello\")\r\n    fun hello(): String = \"hello\"\r\n}"},
		{"a syntax error on the last line", "class A {\n    val a: Int = 1\n}\n\nannotation class Marker(val groups: Array<String> = [])"},
	}
	for _, c := range foldedCases {
		cases = append(cases, c)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := foldHeader + tc.src
			if strings.HasSuffix(src, "\n") {
				t.Fatal("the case ends with a line break")
			}
			p := newTestParser(t)
			got, err := p.ParseSource("src/A.kt", []byte(src))
			if err != nil {
				t.Fatal(err)
			}
			want, err := p.ParseSource("src/A.kt", []byte(src+"\n"))
			if err != nil {
				t.Fatal(err)
			}
			if (got.Error == nil) != (want.Error == nil) || got.Error != nil && got.Error.Error() != want.Error.Error() {
				t.Fatalf("errors: %v, want %v", got.Error, want.Error)
			}
			if !reflect.DeepEqual(got.Classes, want.Classes) || !reflect.DeepEqual(got.TypeAliases, want.TypeAliases) {
				t.Errorf("classes:\n got  %+v\n want %+v", got.Classes, want.Classes)
			}
			if !reflect.DeepEqual(got.Warnings, want.Warnings) {
				t.Errorf("warnings:\n got  %q\n want %q", got.Warnings, want.Warnings)
			}
		})
	}
}

// ParseSource leaves the caller's source as it is.
func TestParseSourceDoesNotWriteToTheSource(t *testing.T) {
	p := newTestParser(t)
	backing := []byte(foldHeader + "class A}")
	src := backing[:len(backing)-1]
	if _, err := p.ParseSource("src/A.kt", src); err != nil {
		t.Fatal(err)
	}
	if string(backing) != foldHeader+"class A}" {
		t.Fatalf("the byte after the source was overwritten: %q", backing)
	}
}

// The grammar also folds a declaration that a line break does not save: what
// follows it and its annotations decide. This is how gotson/komga's
// FileSystemController reads.
const komgaLike = "package p\n\n" +
	"@RestController\n" +
	"@RequestMapping(\"api/v1/filesystem\", produces = [MediaType.APPLICATION_JSON_VALUE])\n" +
	"@PreAuthorize(\"hasRole('ADMIN')\")\n" +
	"@Tag(name = Names.FILE_SYSTEM)\n" +
	"class FileSystemController {\n" +
	"  private val fs = FileSystems.getDefault()\n\n" +
	"  @PostMapping\n" +
	"  @Operation(\n    summary = \"Directory listing\",\n    description = \"List folders and files.\",\n  )\n" +
	"  fun getDirectoryListing(\n    @RequestBody(required = false) request: DirectoryRequestDto = DirectoryRequestDto(),\n  ): DirectoryListingDto =\n" +
	"    if (request.path.isEmpty()) {\n      DirectoryListingDto(directories = listOf())\n    } else {\n      DirectoryListingDto(parent = request.path)\n    }\n" +
	"}\n\n" +
	"data class DirectoryRequestDto(\n  val path: String = \"\",\n  val showFiles: Boolean = false,\n)\n\n" +
	"data class DirectoryListingDto(\n  val parent: String? = null,\n  val directories: List<String> = listOf(),\n)\n"

// The same, for qlarr-surveys/backend's IntegrationTestBase: a modifier, a
// companion object and the class after it.
const qlarrLike = "package p\n\n" +
	"@WebMvcTest\n@Import(Conf::class)\n@ContextConfiguration(classes = [A::class, B::class])\n" +
	"abstract class IntegrationTestBase {\n" +
	"    @Autowired\n    private lateinit var context: Context\n\n" +
	"    protected lateinit var mockMvc: MockMvc\n\n" +
	"    companion object{\n    }\n" +
	"}\n" +
	"@Configuration\nclass Conf {\n    @Bean\n    fun filter(): Filter = Filter()\n}\n"

func TestFoldedDeclarationFollowedByOtherDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name, src, split string
		folded           string // the declaration the grammar folds
	}{
		{"komga", komgaLike, "data class DirectoryRequestDto", "FileSystemController"},
		{"qlarr", qlarrLike, "@Configuration", "IntegrationTestBase"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newTestParser(t)
			if !folds(t, p, tc.src) {
				t.Fatal("the grammar does not fold the declaration; the case checks nothing")
			}
			got, err := p.ParseSource("src/A.kt", []byte(tc.src))
			if err != nil || got.Error != nil {
				t.Fatalf("%v %v", err, got.Error)
			}
			// Each part, alone in its file, is not folded.
			split := strings.Index(tc.src, tc.split)
			first, rest := tc.src[:split], foldHeader+tc.src[split:]
			if folds(t, p, first) || folds(t, p, rest) {
				t.Fatal("a part is folded on its own; the reference is not one")
			}
			want := map[string]Class{}
			for _, part := range []string{first, rest} {
				r, err := p.ParseSource("src/A.kt", []byte(part))
				if err != nil || r.Error != nil {
					t.Fatalf("%v %v", err, r.Error)
				}
				for _, c := range r.Classes {
					want[c.Name] = c
				}
			}
			if _, ok := want[tc.folded]; !ok || len(got.Classes) != len(want) {
				t.Fatalf("classes = %v, want %d with %s", classNames(got), len(want), tc.folded)
			}
			for _, c := range got.Classes {
				if !reflect.DeepEqual(c, want[c.Name]) {
					t.Errorf("%s:\n got  %+v\n want %+v", c.Name, c, want[c.Name])
				}
			}
			if len(got.Warnings) != 0 {
				t.Errorf("warnings = %q", got.Warnings)
			}
		})
	}
}

// A folded declaration that does not read as a declaration when parsed on its
// own, here a class body holding a statement, which Kotlin does not allow but a
// lambda does, is not dropped silently.
func TestFoldedDeclarationThatDoesNotRead(t *testing.T) {
	p := newTestParser(t)
	body := "class Holder {\n    fun a() = 1\n    println(\"hi\")\n}\n"
	for _, tc := range []struct {
		name, annotations string
		controller        bool
	}{
		{"a controller fails", "@RestController\n@RequestMapping(\"/demo\")\n", true},
		{"anything else is named", "@Service\n@Qualifier(\"holder\")\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := foldHeader + tc.annotations + body
			if !folds(t, p, src) {
				t.Fatalf("the grammar does not fold the case:\n%s", src)
			}
			result, err := p.ParseSource("src/A.kt", []byte(src))
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Classes) != 0 {
				t.Fatalf("classes = %v", classNames(result))
			}
			if tc.controller {
				if result.Error == nil || !strings.Contains(result.Error.Error(), "src/A.kt:3:") ||
					!strings.Contains(result.Error.Error(), "Holder") {
					t.Fatalf("error = %v, want one naming the file, line 3 and Holder", result.Error)
				}
				return
			}
			if result.Error != nil {
				t.Fatalf("error = %v", result.Error)
			}
			want := []string{"src/A.kt:3: Holder is skipped because the Kotlin grammar read it as an expression"}
			if !reflect.DeepEqual(result.Warnings, want) {
				t.Fatalf("warnings = %q, want %q", result.Warnings, want)
			}
		})
	}
}

// An annotation class in the same fold is read as before.
func TestFoldedAnnotationClassIsReadAsBefore(t *testing.T) {
	p := newTestParser(t)
	src := foldHeader + "@Target(AnnotationTarget.CLASS)\n@Retention(AnnotationRetention.RUNTIME)\nannotation class Marker\n\n" +
		"@RestController\nclass DemoController {\n    @GetMapping(\"/hello\")\n    fun hello(): String = \"hello\"\n}\n"
	result := extractAsParsed(t, p, src)
	marker := classNamed(t, result, "Marker")
	if !marker.IsAnnotation || len(marker.Annotations) != 2 {
		t.Errorf("Marker = %+v", marker)
	}
	if anns := classNamed(t, result, "DemoController").Annotations; len(anns) != 1 || anns[0].Name != "RestController" {
		t.Errorf("DemoController annotations = %+v", anns)
	}
}
