package main

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

// The README's theme count and name list match the built-in themes
func TestReadmeThemes(t *testing.T) {
	src, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^- (\d+) themes,`).FindSubmatch(src)
	if m == nil {
		t.Fatal("README: no \"- N themes,\" feature line")
	}
	if n, _ := strconv.Atoi(string(m[1])); n != len(Themes) {
		t.Errorf("README says %d themes, there are %d", n, len(Themes))
	}
	list := regexp.MustCompile("(?m)^Built-in themes.*\n\n(.*)$").FindSubmatch(src)
	if list == nil {
		t.Fatal("README: no theme list under \"Built-in themes\"")
	}
	var names []string
	for _, w := range regexp.MustCompile("`([a-z0-9_]+)`").FindAllSubmatch(list[1], -1) {
		names = append(names, string(w[1]))
	}
	var want []string
	for name := range Themes {
		want = append(want, name)
	}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("README theme list %v, want %v", names, want)
	}
}
