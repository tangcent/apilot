package parser

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// writeTree creates each file (slash-separated, relative to root) with a
// placeholder content.
func writeTree(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		path := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("class X {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// relative returns files relative to root, slash-separated and sorted.
func relative(t *testing.T, root string, files []string) []string {
	t.Helper()
	rel := make([]string, 0, len(files))
	for _, f := range files {
		r, err := filepath.Rel(root, f)
		if err != nil {
			t.Fatal(err)
		}
		rel = append(rel, filepath.ToSlash(r))
	}
	sort.Strings(rel)
	return rel
}

func TestFindJavaFiles_SkipsFoldersWithoutProjectSources(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  []string
	}{
		{
			name: "version control, IDE, tool and IDE output folders",
			files: []string{
				"pom.xml",
				"src/main/java/com/example/App.java",
				".git/objects/Stray.java",
				".idea/Stray.java",
				".gradle/Stray.java",
				".kotlin/Stray.java",
				"node_modules/pkg/Stray.java",
				"out/production/Stray.java",
			},
			want: []string{"src/main/java/com/example/App.java"},
		},
		{
			name: "build output of a Maven module keeps its generated sources",
			files: []string{
				"pom.xml",
				"src/main/java/com/example/App.java",
				"target/classes/com/example/Copied.java",
				"target/generated-sources/annotations/com/example/Generated.java",
				"target/generated-test-sources/test-annotations/com/example/GeneratedTest.java",
				"api/pom.xml",
				"api/target/maven-status/Stray.java",
				"api/target/generated-sources/openapi/com/example/PetApi.java",
			},
			want: []string{
				"api/target/generated-sources/openapi/com/example/PetApi.java",
				"src/main/java/com/example/App.java",
				"target/generated-sources/annotations/com/example/Generated.java",
				"target/generated-test-sources/test-annotations/com/example/GeneratedTest.java",
			},
		},
		{
			name: "build output of a Gradle module keeps its generated sources",
			files: []string{
				"settings.gradle.kts",
				"app/build.gradle.kts",
				"app/src/main/java/com/example/App.java",
				"app/build/tmp/kapt3/stubs/main/Stub.java",
				"app/build/generated/sources/annotationProcessor/java/main/com/example/Generated.java",
				"lib/build.gradle",
				"lib/build/intermediates/Stray.java",
			},
			want: []string{
				"app/build/generated/sources/annotationProcessor/java/main/com/example/Generated.java",
				"app/src/main/java/com/example/App.java",
			},
		},
		{
			name: "packages named target or build are sources",
			files: []string{
				"pom.xml",
				"src/main/java/com/example/target/sub/Target.java",
				"src/main/java/com/example/build/sub/Build.java",
				"tools/target/sub/NoBuildFileNextToIt.java",
			},
			want: []string{
				"src/main/java/com/example/build/sub/Build.java",
				"src/main/java/com/example/target/sub/Target.java",
				"tools/target/sub/NoBuildFileNextToIt.java",
			},
		},
		{
			name: "the scanned folder itself is entered whatever its name",
			files: []string{
				"Root.java",
			},
			want: []string{"Root.java"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "target")
			writeTree(t, root, tt.files...)

			got, err := findJavaFiles(root)
			if err != nil {
				t.Fatalf("findJavaFiles: %v", err)
			}
			gotRel := relative(t, root, got)
			if len(gotRel) != len(tt.want) {
				t.Fatalf("found %v, want %v", gotRel, tt.want)
			}
			for i := range gotRel {
				if gotRel[i] != tt.want[i] {
					t.Fatalf("found %v, want %v", gotRel, tt.want)
				}
			}
		})
	}
}

func TestCheckKotlinOnly_CountsProjectSourcesOnly(t *testing.T) {
	t.Run("Kotlin sources of the project", func(t *testing.T) {
		root := t.TempDir()
		writeTree(t, root, "pom.xml", "src/main/kotlin/App.kt", "node_modules/pkg/Stray.java")

		var ktErr *KotlinOnlyError
		if err := checkKotlinOnly(root); !errors.As(err, &ktErr) || ktErr.KotlinFiles != 1 {
			t.Fatalf("checkKotlinOnly = %v, want a KotlinOnlyError counting 1 file", err)
		}
	})

	t.Run("Kotlin files only in skipped folders", func(t *testing.T) {
		root := t.TempDir()
		writeTree(t, root, "pom.xml", "node_modules/pkg/Stray.kt", ".idea/Stray.kt", "target/classes/Stray.kt")

		if err := checkKotlinOnly(root); err != nil {
			t.Fatalf("checkKotlinOnly = %v, want nil", err)
		}
	})
}
