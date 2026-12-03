package maven

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

const (
	exploreTimeoutReason  = "explore failed: maven-indexer-cli explore did not finish within 2m0s; dependency types after it were not looked up"
	getClassTimeoutReason = "get-class failed: maven-indexer-cli get-class did not finish within 2m0s; dependency types after it were not looked up"
)

func exploreTimeout() error  { return &timeoutError{command: "explore", timeout: 2 * time.Minute} }
func getClassTimeout() error { return &timeoutError{command: "get-class", timeout: 2 * time.Minute} }

// libraryAnswer is the explore answer for a class of the library that is not
// declared nested in another.
func libraryAnswer(class string) string {
	return exploreAnswer(class, "com.example:lib:1.0.0", "java", "package com.example.lib;\n\npublic class "+class[len("com.example.lib."):]+" {\n    private int id;\n}\n", "project-pinned", "project-pinned")
}

// timingOutIndexer answers explore with libraryAnswer, except for the classes
// in timeouts, whose calls run out of time, and the classes in failures, which
// the indexer fails on. It records each call.
type timingOutIndexer struct {
	t        *testing.T
	calls    [][]string
	timeouts map[string]error
	failures map[string]bool
	getClass map[string]string
}

func (i *timingOutIndexer) run(args ...string) ([]byte, error) {
	i.calls = append(i.calls, args)
	command, class := args[0], ""
	if command == "--json" {
		command, class = args[1], args[2]
	} else if len(args) > 1 {
		class = args[1]
	}
	if err, ok := i.timeouts[command+" "+class]; ok {
		return nil, err
	}
	switch command {
	case "explore":
		if i.failures[class] {
			return nil, errors.New("exit status 1: Error: the index is locked")
		}
		return []byte(libraryAnswer(class)), nil
	case "get-class":
		if answer, ok := i.getClass[class]; ok {
			return []byte(answer), nil
		}
		return nil, errors.New("exit status 1: error: get-class has nothing for " + class)
	}
	i.t.Errorf("unexpected call %q", args)
	return nil, errors.New("unexpected call")
}

func (i *timingOutIndexer) resolver(t *testing.T) *MavenDependencyResolver {
	t.Helper()
	i.t = t
	r, err := NewMavenDependencyResolver()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	r.SetRunner(i.run)
	r.SetProjectPath("/work/app")
	return r
}

func TestResolveClass_AnExploreTimeoutStopsTheLookups(t *testing.T) {
	indexer := &timingOutIndexer{timeouts: map[string]error{"explore com.example.lib.Stuck": exploreTimeout()}}
	r := indexer.resolver(t)

	// A class read before the timeout, and a class nested in it.
	if r.ResolveClass("com.example.lib.Early") == nil {
		t.Fatal("the class before the timeout was not read")
	}
	if got := len(indexer.calls); got != 1 {
		t.Fatalf("%d calls for the first class", got)
	}

	if r.ResolveClass("com.example.lib.Stuck") != nil {
		t.Fatal("a class whose lookup ran out of time was resolved")
	}
	// Only the explore that ran out of time was made: the get-class fallback
	// is not tried for it.
	if got := indexer.calls[1:]; len(got) != 1 || got[0][1] != "explore" {
		t.Errorf("calls for the stuck class: %q, want its explore only", got)
	}
	want := []string{"com.example.lib.Stuck: " + exploreTimeoutReason}
	if got := r.Failed(); !reflect.DeepEqual(got, want) {
		t.Errorf("Failed = %q, want %q", got, want)
	}

	// Every later lookup that is not cached is a miss that costs no call, and
	// adds nothing to Failed.
	calls := len(indexer.calls)
	for _, class := range []string{"com.example.lib.Later", "com.example.lib.Latest", "com.example.lib.Later.Inner", "com.example.lib.Stuck"} {
		if r.ResolveClass(class) != nil {
			t.Errorf("%s was resolved after the indexer ran out of time", class)
		}
		if rt := r.ResolveType(class); rt != nil {
			t.Errorf("%s resolved to a type after the indexer ran out of time", class)
		}
	}
	if len(indexer.calls) != calls {
		t.Errorf("later lookups made %d calls, want none: %q", len(indexer.calls)-calls, indexer.calls[calls:])
	}
	if got := r.Failed(); !reflect.DeepEqual(got, want) {
		t.Errorf("Failed = %q after the later lookups, want it unchanged: %q", got, want)
	}

	// What was read before keeps answering, without a call.
	if r.ResolveClass("com.example.lib.Early") == nil {
		t.Error("a cached class no longer answers")
	}
	if r.ResolvedCount() != 1 {
		t.Errorf("ResolvedCount = %d, want the one class read before the timeout", r.ResolvedCount())
	}
	if len(indexer.calls) != calls {
		t.Errorf("a cached class made a call: %q", indexer.calls[calls:])
	}
}

// The classes nested in a class that was read before the timeout come from its
// source, as they always do, and need no call either.
func TestResolveClass_AfterATimeoutNestedClassesOfACachedClassAreStillAnswered(t *testing.T) {
	indexer := &timingOutIndexer{timeouts: map[string]error{"explore com.example.lib.Stuck": exploreTimeout()}}
	r := indexer.resolver(t)
	r.SetRunner(func(args ...string) ([]byte, error) {
		if args[2] == "com.example.lib.Page" {
			indexer.calls = append(indexer.calls, args)
			return []byte(exploreAnswer("com.example.lib.Page", "com.example:lib:1.0.0", "java", pageSource, "project-pinned", "project-pinned")), nil
		}
		return indexer.run(args...)
	})

	if r.ResolveClass("com.example.lib.Page") == nil {
		t.Fatal("Page was not read")
	}
	r.ResolveClass("com.example.lib.Stuck")
	calls := len(indexer.calls)

	if sort := r.ResolveClass("com.example.lib.Page.Sort"); sort == nil {
		t.Error("a class nested in a cached class no longer answers")
	}
	if len(indexer.calls) != calls {
		t.Errorf("the nested class made a call: %q", indexer.calls[calls:])
	}
}

func TestResolveClass_AGetClassTimeoutStopsTheLookupsToo(t *testing.T) {
	indexer := &timingOutIndexer{
		timeouts: map[string]error{"get-class com.example.lib.Stuck": getClassTimeout()},
		getClass: map[string]string{"com.example.lib.Early": getClassAnswer("java", pageSource)},
	}
	r := indexer.resolver(t)
	r.UseGetClass()

	if r.ResolveClass("com.example.lib.Early") == nil {
		t.Fatal("the class before the timeout was not read")
	}
	if r.ResolveClass("com.example.lib.Stuck") != nil {
		t.Fatal("a class whose lookup ran out of time was resolved")
	}
	calls := len(indexer.calls)
	if r.ResolveClass("com.example.lib.Later") != nil || r.ResolveClass("com.example.lib.Early") == nil {
		t.Error("after the timeout an uncached class must be a miss and a cached one must answer")
	}
	if len(indexer.calls) != calls {
		t.Errorf("later lookups made calls: %q", indexer.calls[calls:])
	}
	want := []string{"com.example.lib.Stuck: " + getClassTimeoutReason}
	if got := r.Failed(); !reflect.DeepEqual(got, want) {
		t.Errorf("Failed = %q, want %q", got, want)
	}
}

// The get-class that an explore failure falls back to is a call to the
// indexer like any other: when it runs out of time the indexer is stuck.
func TestResolveClass_ATimeoutOfTheGetClassFallbackStopsTheLookups(t *testing.T) {
	indexer := &timingOutIndexer{
		failures: map[string]bool{"com.example.lib.Broken": true},
		timeouts: map[string]error{"get-class com.example.lib.Broken": getClassTimeout()},
	}
	r := indexer.resolver(t)

	if r.ResolveClass("com.example.lib.Broken") != nil {
		t.Fatal("a class whose lookups failed was resolved")
	}
	want := []string{"com.example.lib.Broken: explore failed: exit status 1: Error: the index is locked; get-class: " + getClassTimeoutReason}
	if got := r.Failed(); !reflect.DeepEqual(got, want) {
		t.Errorf("Failed = %q, want %q", got, want)
	}

	calls := len(indexer.calls)
	if r.ResolveClass("com.example.lib.Later") != nil || len(indexer.calls) != calls {
		t.Errorf("a later lookup made calls: %q", indexer.calls[calls:])
	}
}

// An explore that fails for any other reason falls back to get-class as it
// always did, and the indexer is asked about the next class.
func TestResolveClass_AnExploreErrorThatIsNoTimeoutDoesNotStopTheLookups(t *testing.T) {
	indexer := &timingOutIndexer{
		failures: map[string]bool{"com.example.lib.Broken": true},
		getClass: map[string]string{"com.example.lib.Broken": getClassAnswer("java", pageSource)},
	}
	r := indexer.resolver(t)

	if r.ResolveClass("com.example.lib.Broken") == nil {
		t.Fatal("the class was not read with get-class")
	}
	if got := indexer.calls; len(got) != 2 || got[0][1] != "explore" || got[1][0] != "get-class" {
		t.Errorf("calls = %q, want explore then get-class", got)
	}
	if r.ResolveClass("com.example.lib.Next") == nil {
		t.Error("the lookup after an ordinary failure was not made")
	}
	if len(indexer.calls) != 3 {
		t.Errorf("calls = %q, want the next class explored too", indexer.calls)
	}
	if got := r.Failed(); len(got) != 1 {
		t.Errorf("Failed = %q, want the one class read with get-class", got)
	}
}
