package parser

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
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
// calling extractFile directly instead of going through ParseSource.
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
	{"a name in backticks", "@RestController\n@RequestMapping(\"/demo\")\nclass `Demo Controller` {\n" +
		"    @GetMapping(\"/hello\")\n    fun hello(): String = \"hello\"\n}"},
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

// A file that does not end with a line break reads through ParseSource as the
// same file with one, whether the grammar folds its last declaration or not.
func TestSourceWithoutAFinalLineBreak(t *testing.T) {
	cases := []struct{ name, src string }{
		{"a comment at the end", "class A {\n    val a: Int = 1\n}\n// the end"},
		{"an enum at the end", "enum class Kind {\n    A,\n    B,\n}"},
		{"a constant at the end", "class A\n\nconst val NAME = \"a\""},
		{"a type alias at the end", "class A\n\ntypealias Names = List<String>"},
		{"line breaks of CRLF", "@RestController\r\n@RequestMapping(\"/demo\")\r\nclass DemoController {\r\n    @GetMapping(\"/hello\")\r\n    fun hello(): String = \"hello\"\r\n}"},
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

// followedByReply is a controller declared with head, followed by a data class.
func followedByReply(head, body string) string {
	if body == "" {
		body = "    @GetMapping(\"/hello\")\n    fun hello(): Reply = Reply()\n"
	}
	return "package p\n\n@RestController\n@RequestMapping(\"/demo\")\n" + head + " {\n" + body + "}\n\n" +
		"data class Reply(val text: String = \"\")\n"
}

// After kotlin-jdsl's InferenceAnnotations.kt.
const internalAnnotations = "package p\n\n" +
	"/** Ignored in inference. */\n@Target(AnnotationTarget.TYPE)\n@Retention(AnnotationRetention.BINARY)\ninternal annotation class NoInfer\n\n" +
	"/** Exact in inference. */\n@Target(AnnotationTarget.TYPE)\n@Retention(AnnotationRetention.BINARY)\ninternal annotation class Exact\n"

func TestFoldedDeclarationFollowedByOtherDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name, src, split string
		folded           string // the declaration the grammar folds
	}{
		{"komga", komgaLike, "data class DirectoryRequestDto", "FileSystemController"},
		{"qlarr", qlarrLike, "@Configuration", "IntegrationTestBase"},
		{"two modifiers", followedByReply("public open class DemoController", ""), "data class Reply", "DemoController"},
		{"two modifiers, abstract", followedByReply("internal abstract class DemoController", ""), "data class Reply", "DemoController"},
		{"a modifier and type parameters", followedByReply("open class DemoController<T>", ""), "data class Reply", "DemoController"},
		{"a sealed interface", followedByReply("public sealed interface DemoApi", "    @GetMapping(\"/hello\")\n    fun hello(): Reply\n"), "data class Reply", "DemoApi"},
		{"internal annotation classes", internalAnnotations, "/** Exact in inference. */", "NoInfer"},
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

// As in the recovery of a file the grammar rejects, it is the file that decides:
// an interface that does not read fails the run when a controller beside it
// could inherit its endpoints.
func TestFoldedDeclarationThatDoesNotReadBesideAController(t *testing.T) {
	p := newTestParser(t)
	src := foldHeader + "@Service\n@RequestMapping(\"/base\")\ninterface BaseApi {\n    fun a() = 1\n    println(\"hi\")\n}\n\n" +
		"@RestController\nclass DemoController : BaseApi\n"
	if !folds(t, p, src) {
		t.Fatalf("the grammar does not fold the case:\n%s", src)
	}
	result, err := p.ParseSource("src/A.kt", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if result.Error == nil || !strings.Contains(result.Error.Error(), "src/A.kt:3:") || !strings.Contains(result.Error.Error(), "BaseApi") {
		t.Fatalf("error = %v, want one naming the file, line 3 and BaseApi", result.Error)
	}
}

// In a file the grammar rejects, each top-level declaration is read on its
// own; a fold that holds a syntax error of its own is skipped and named, as a
// damaged declaration is, rather than read in part.
func TestDamagedFoldInARejectedFile(t *testing.T) {
	p := newTestParser(t)
	src := foldHeader + "import x.Y\n\n" +
		"@JsonInclude(JsonInclude.Include.NON_NULL)\n@Schema(description = \"x\" + )\ndata object Model {\n" +
		"    @JsonProperty(\"n\")\n    val name: String = \"\"\n}\n\n" +
		"data class Reply(val text: String = \"\")\n"
	// The declaration, as the recovery parses it on its own, is a damaged fold.
	kept := blankUnreadAnnotationArguments([]byte(src))
	isolated := isolate(kept, topLevelDeclarations(kept)[0])
	tree := p.parser.Parse(isolated, nil)
	damagedFold := false
	for i := uint(0); i < tree.RootNode().ChildCount(); i++ {
		child := tree.RootNode().Child(i)
		if foldedDeclaration(child, isolated) != nil && declarationDamaged(child, isolated) {
			damagedFold = true
		}
	}
	tree.Close()
	if !damagedFold {
		t.Fatal("the recovery does not see a damaged fold; the case checks nothing")
	}

	result, err := p.ParseSource("src/A.kt", []byte(src))
	if err != nil || result.Error != nil {
		t.Fatalf("%v %v", err, result.Error)
	}
	if names := classNames(result); !reflect.DeepEqual(names, []string{"Reply"}) {
		t.Fatalf("classes = %v, want Reply only", names)
	}
	if !strings.Contains(strings.Join(result.Warnings, "\n"), "src/A.kt:5: Model is skipped because the Kotlin grammar could not parse it") {
		t.Fatalf("warnings = %q, want Model named as skipped", result.Warnings)
	}
}

// A construct the parser does not support fails a folded declaration as it
// fails the declaration unfolded: the error of reading the declaration on its
// own is the file's.
func TestFoldedDeclarationWithAnUnsupportedConstruct(t *testing.T) {
	p := newTestParser(t)
	const property = "@property:JsonProperty"
	for _, tc := range []struct {
		name, src string
		reference string // the same declaration, not folded; empty when no line break unfolds it
		prop      string
	}{
		{"at the end of the file", foldHeader + strings.Replace(foldedCases[1].src, "@JsonProperty(\"v\")", property+"(\"v\")", 1), "\n", "value"},
		{"followed by other declarations", strings.Replace(komgaLike, "  private val fs = FileSystems.getDefault()\n", "  "+property+"(\"x\")\n  val fs: String = \"\"\n", 1), "", "fs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(tc.src, property) {
				t.Fatal("the construct is not in the case")
			}
			if !folds(t, p, tc.src) {
				t.Fatalf("the grammar does not fold the case:\n%s", tc.src)
			}
			got, err := p.ParseSource("src/A.kt", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			if got.Error == nil || !strings.Contains(got.Error.Error(), `unsupported Kotlin construct "`+property+`"`) ||
				!strings.Contains(got.Error.Error(), "property "+tc.prop+" ") {
				t.Fatalf("error = %v, want the unsupported %s of property %s", got.Error, property, tc.prop)
			}
			if tc.reference == "" {
				return
			}
			unfolded := tc.src + tc.reference
			if folds(t, p, unfolded) {
				t.Fatal("the reference is folded too")
			}
			want, err := p.ParseSource("src/A.kt", []byte(unfolded))
			if err != nil {
				t.Fatal(err)
			}
			if want.Error == nil || got.Error.Error() != want.Error.Error() {
				t.Errorf("error = %v, want %v as unfolded", got.Error, want.Error)
			}
		})
	}
}

func TestDanglingAnnotations(t *testing.T) {
	p := newTestParser(t)
	const dangling = "package p\n\ninternal annotation class NoInfer\n\n" +
		"/** Exact. */\n@Target(AnnotationTarget.TYPE)\n@Retention(AnnotationRetention.BINARY)\n"
	for _, tc := range []struct {
		name, src string
		want      bool
	}{
		{"annotations of no declaration at the end", dangling, true},
		{"comments after them", dangling + "// the end\n/* and more */\n", true},
		{"a declaration at the end", "package p\n\n@Target(AnnotationTarget.TYPE)\nclass A\n// the end\n", false},
		{"an annotation class at the end", "package p\n\n@Target(AnnotationTarget.TYPE)\nannotation class A\n", false},
		{"nothing but comments", "// a\n/* b */\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := p.parser.Parse([]byte(tc.src), nil)
			defer tree.Close()
			if tree.RootNode().HasError() {
				t.Fatalf("the grammar reports an error in:\n%s", tc.src)
			}
			if got := danglingAnnotations(tree.RootNode(), []byte(tc.src)); got != tc.want {
				t.Errorf("danglingAnnotations = %v, want %v", got, tc.want)
			}
		})
	}
}

// stillFolded keeps readFoldedDeclaration from reading a declaration whose text,
// annotations blanked, the grammar folds again: reading it would read the fold
// once more, without end.
func TestStillFolded(t *testing.T) {
	p := newTestParser(t)
	src := foldHeader + foldedCases[0].src
	tree := p.parser.Parse([]byte(src), nil)
	defer tree.Close()
	var decl *tree_sitter.Node
	for i := uint(0); i < tree.RootNode().ChildCount() && decl == nil; i++ {
		decl = foldedDeclaration(tree.RootNode().Child(i), []byte(src))
	}
	if decl == nil {
		t.Fatal("the grammar does not fold the case; it checks nothing")
	}
	if !stillFolded(tree.RootNode(), []byte(src), decl) {
		t.Error("stillFolded = false for the fold itself")
	}
	unfolded := src + "\n"
	other := p.parser.Parse([]byte(unfolded), nil)
	defer other.Close()
	if stillFolded(other.RootNode(), []byte(unfolded), decl) {
		t.Error("stillFolded = true for the same declaration not folded")
	}
}

// The fixtures of the collector's TestFoldedControllersExportAsTheReference fold
// as the test says, with either line break, and those of the reference do not.
func TestCollectorFixturesFold(t *testing.T) {
	p := newTestParser(t)
	dir := filepath.Join("..", "testdata")
	for _, tc := range []struct {
		project string
		file    string
		folded  bool
	}{
		{"folded-class", "DemoController.kt", true},
		{"folded-class", "FileSystemController.kt", true},
		{"folded-class", "OpenController.kt", true},
		{"folded-class-reference", "DemoController.kt", false},
		{"folded-class-reference", "FileSystemController.kt", false},
		{"folded-class-reference", "FileSystemModels.kt", false},
		{"folded-class-reference", "OpenController.kt", false},
		{"folded-class-reference", "Reply.kt", false},
	} {
		raw, err := os.ReadFile(filepath.Join(dir, tc.project, "src", "main", "kotlin", "com", "example", "folded", tc.file))
		if err != nil {
			t.Fatal(err)
		}
		lf := strings.ReplaceAll(string(raw), "\r\n", "\n")
		for _, src := range []string{lf, strings.ReplaceAll(lf, "\n", "\r\n")} {
			if got := folds(t, p, src); got != tc.folded {
				t.Errorf("%s/%s (CRLF %v): folded = %v, want %v", tc.project, tc.file, strings.Contains(src, "\r"), got, tc.folded)
			}
		}
	}
}

// The grammar folds `annotation class Name` as well, and foldedDeclaration
// would take it for a fold too; it is read as it was before, by
// annotationClassName, and keeps its annotations off the class after it.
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
