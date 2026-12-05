package kotlincollector

import (
	"strings"
	"testing"
)

// A controller whose file the grammar rejects is read with the arguments of
// unread annotations blanked. The message of @Deprecated is read, so it must
// stay: the endpoint keeps the note it has when the file reads cleanly.
func TestRecoveryKeepsTheDeprecationMessage(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"src/main/kotlin/com/example/dep/OldController.kt": `package com.example.dep

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RestController

class Reply {
    var first: String? = null

    @Range(min = Limits.ZERO.toLong() , max = Limits.ONE.toLong(), message = Messages.RANGE_ERROR)
    var second: Int? = null
}

@RestController
@RequestMapping("/dep")
class OldController {
    @Deprecated("Use /dep/v2")
    @GetMapping("/old")
    fun old(): Reply = Reply()
}
`,
	})
	endpoints, _ := collectDir(t, dir)
	ep := findEndpoint(t, endpoints, "old")
	if !ep.Deprecated || ep.DeprecationNote != "Use /dep/v2" {
		t.Fatalf("deprecated = %v, note %q; want true, %q", ep.Deprecated, ep.DeprecationNote, "Use /dep/v2")
	}
}

// A class whose file the grammar rejects only because of the arguments of an
// annotation that is read (@JsonFormat, @Deprecated) is still read, without
// those arguments and with a warning that names them, so the endpoints that
// return it keep every field instead of an unresolved type.
func TestRecoveryReadsClassesWhoseOptionalArgumentsTheGrammarRejects(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"src/main/kotlin/p/Dto.kt": `package p

import java.util.Date

class RangeSpaceDto {
    var a: String? = null

    @Range(min = Limits.ZERO.toLong() , max = Limits.ONE.toLong(), message = Messages.RANGE_ERROR)
    var b: Int? = null
    var c: Int = 0
}

class FormatSpaceDto {
    var a: String? = null

    @JsonFormat(pattern = Patterns.DATE.trim() , timezone = "GMT+8")
    var b: Date? = null
    var c: Int = 0
}

class DeprecatedSpaceDto {
    var a: String? = null

    @Deprecated(message = Messages.OLD.trim() , level = DeprecationLevel.WARNING)
    var b: String? = null
    var c: Int = 0
}
`,
		"src/main/kotlin/p/DtoController.kt": `package p

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RestController

@RestController
class DtoController {
    @GetMapping("/range")
    fun range(): RangeSpaceDto = RangeSpaceDto()

    @GetMapping("/format")
    fun format(): FormatSpaceDto = FormatSpaceDto()

    @GetMapping("/deprecated")
    fun deprecated(): DeprecatedSpaceDto = DeprecatedSpaceDto()
}
`,
	})
	endpoints, c := collectDir(t, dir)
	for _, name := range []string{"range", "format", "deprecated"} {
		body := findEndpoint(t, endpoints, name).Response.Body
		for _, field := range []string{"a", "b", "c"} {
			objectField(t, body, field)
		}
	}
	if len(c.Unresolved()) != 0 {
		t.Errorf("unresolved types = %v, want none", c.Unresolved())
	}
	warnings := strings.Join(c.Warnings(), "\n")
	for _, want := range []string{
		"Dto.kt:16: the arguments of @JsonFormat were not read: the Kotlin grammar could only read this file without them",
		"Dto.kt:24: the arguments of @Deprecated were not read: the Kotlin grammar could only read this file without them",
	} {
		if !strings.Contains(warnings, want) {
			t.Errorf("expected a warning containing %q, got:\n%s", want, warnings)
		}
	}
	if strings.Contains(warnings, "@Range") || strings.Contains(warnings, "skipped") {
		t.Errorf("only the two optional annotations are named, and nothing is skipped:\n%s", warnings)
	}
}
