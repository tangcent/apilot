package parser

import "testing"

func TestCleanTypeText(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"Map<String, out Number>", "Map<String,Number>"},
		{"Comparable<in T>", "Comparable<T>"},
		{"Array<out Plugin>", "Array<Plugin>"},
		{"Map<in Admin, out Layout>", "Map<Admin,Layout>"},
		{"List<\n    out\n    T\n>", "List<T>"},
		{"List<\tin\tT>", "List<T>"},
		// What an annotation cut out of a type argument leaves.
		{"List< out T>", "List<T>"},
		// A name that ends in in or out keeps its letters, whitespace after it
		// or not.
		{"Admin", "Admin"},
		{"List<Admin >", "List<Admin>"},
		{"Map<\n    String,\n    Domain\n>", "Map<String,Domain>"},
		{"Map<String, Plugin\r\n>", "Map<String,Plugin>"},
		{"Base<Checkout >", "Base<Checkout>"},
		{"Map<String, out Main >", "Map<String,Main>"},
		{"List<Domäin >", "List<Domäin>"},
		{"List<Login? >", "List<Login>"},
		{"Inbox", "Inbox"},
		{"Outbox<In>", "Outbox<In>"},
		{"String?", "String"},
	} {
		if got := cleanTypeText(tc.in); got != tc.want {
			t.Errorf("cleanTypeText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// A type argument list written over several lines puts a line break after the
// last argument, and the grammar parses it as written.
func TestATypeArgumentEndingInInOrOutOnALineOfItsOwn(t *testing.T) {
	result := parseSource(t, "src/A.kt", "package p\n\nclass A {\n"+
		"    val byName: Map<\n        String,\n        Domain\n    > = mapOf()\n\n"+
		"    fun layouts(): List<\n        Layout\n    > = listOf()\n}\n")
	a := classNamed(t, result, "A")
	if len(a.Fields) != 1 || a.Fields[0].Type != "Map<String,Domain>" {
		t.Errorf("byName = %+v", a.Fields)
	}
	if len(a.Methods) != 1 || a.Methods[0].ReturnType != "List<Layout>" {
		t.Errorf("layouts = %+v", a.Methods)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %q: the grammar parses this file as written", result.Warnings)
	}
}
