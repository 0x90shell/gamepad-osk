package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The man page has the release version and the same options as --help
func TestManPage(t *testing.T) {
	src, err := os.ReadFile("gamepad-osk.1")
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(src), `\-`, "-")
	if title, _, _ := strings.Cut(page, "\n"); !strings.Contains(title, `"gamepad-osk `+releaseVersion+`"`) {
		t.Errorf("title line %q, want version %s", title, releaseVersion)
	}
	section := func(text, from, to string) string {
		_, rest, ok := strings.Cut(text, from)
		body, _, end := strings.Cut(rest, to)
		if !ok || !end {
			t.Fatalf("no text between %q and %q", from, to)
		}
		return body
	}
	options := func(text string) []string {
		found := regexp.MustCompile(`(?:^|[\s"])(--?[a-zA-Z]+)`).FindAllStringSubmatch(text, -1)
		var out []string
		for _, m := range found {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	got := options(section(page, ".SH OPTIONS\n", ".SH "))
	want := options(section(captureHelp(t, DefaultConfig()), "\nOPTIONS\n", "\nDEVICE PRIORITY\n"))
	if !slices.Equal(got, want) {
		t.Errorf("man page options %v, --help has %v", got, want)
	}
	for _, o := range longOptions {
		if !slices.Contains(got, o) {
			t.Errorf("man page: no %s", o)
		}
	}
}
