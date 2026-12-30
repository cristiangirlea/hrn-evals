package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Every member must survive a rename that lands on another key, whatever the order of the keys.
func TestNoMemberIsLostWhenKeysCollide(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		names    map[string]string
		in, want string
	}{
		"no collision":               {map[string]string{"a": "x"}, `{"a":"a","b":"b"}`, `{"b":"b","x":"x"}`},
		"two renamed to one":         {map[string]string{"a": "x", "b": "x"}, `{"a":"1","b":"2"}`, `{"b":"2","x":"1"}`},
		"literal target comes later": {map[string]string{"a": "x"}, `{"a":"1","x":"2"}`, `{"a":"1","x":"2"}`},
		"literal target comes first": {map[string]string{"z": "x"}, `{"x":"1","z":"2"}`, `{"x":"1","z":"2"}`},
		"chain":                      {map[string]string{"a": "c", "b": "d", "c": "d"}, `{"a":"1","b":"2","c":"3"}`, `{"a":"1","c":"3","d":"2"}`},
		"long chain":                 {map[string]string{"a": "b", "b": "c", "c": "d"}, `{"a":"1","b":"2","c":"3","d":"4"}`, `{"a":"1","b":"2","c":"3","d":"4"}`},
		"names swapped":              {map[string]string{"a": "b", "b": "a"}, `{"a":"1","b":"2"}`, `{"a":"2","b":"1"}`},
		"nested, values renamed too": {map[string]string{"a": "x"}, `{"n":[{"a":{"a":"a"},"x":"a"}]}`, `{"n":[{"a":{"x":"x"},"x":"x"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			in, err := parseJSON([]byte(c.in))
			if err != nil {
				t.Fatal(err)
			}
			rename := func(s string) string {
				if to, ok := c.names[s]; ok {
					return to
				}
				return s
			}
			for range 20 { // Go's map order changes from one run to the next and must not matter
				if got := compact(mapStrings(in, rename)); got != c.want {
					t.Fatalf("%s: got %s, want %s", c.in, got, c.want)
				}
			}
			if compact(in) != c.in {
				t.Errorf("the input changed: %s", compact(in))
			}
		})
	}
}

func TestALiteralRepoKeyDoesNotHideAPath(t *testing.T) {
	t.Parallel()
	base := filepath.Join(t.TempDir(), "mcpreplay-x")
	repo := filepath.Join(base, "repo")
	w := &workspace{base: base, repo: repo, paths: pathForms(repo)}
	answer := func(value string) (map[string]any, []mismatch) {
		return w.normalResult(outcomeOK, map[string]any{"structuredContent": map[string]any{
			filepath.Join(repo, "a.txt"): value, "{repo}/a.txt": "literal"}}, nil)
	}
	one, notes := answer("one")
	if text := allText(one); !strings.Contains(text, "one") || !strings.Contains(text, "literal") {
		t.Errorf("a member is gone: %s", compact(one))
	}
	if len(notes) != 1 || notes[0].Kind != "temporary path" {
		t.Errorf("the path that kept its spelling is not reported: %+v", notes)
	}
	if two, _ := answer("two"); compact(one) == compact(two) {
		t.Error("a changed value looks the same")
	}
}
