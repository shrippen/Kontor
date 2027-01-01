package settings

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// A value set within what has a name changes there alone, not where the name is
// referred to.
func TestPutNamed(t *testing.T) {
	const text = `libraries:
  # shelf
  - &a { name: A, library: /a, paths: &p { rules: [{ path: a }] } }
  - { name: B, library: /b, paths: *p }
  - *a
`
	for name, c := range map[string]struct {
		path []string
		want []string // library, paths of each entry
	}{
		"in the named":      {[]string{"libraries", "0", "library"}, []string{"/new a", "/b a", "/a a"}},
		"the named itself":  {[]string{"libraries", "0", "paths", "rules", "0", "path"}, []string{"/a new", "/b a", "/a a"}},
		"through the alias": {[]string{"libraries", "1", "paths", "rules", "0", "path"}, []string{"/a a", "/b new", "/a a"}},
		"an alias entry":    {[]string{"libraries", "2", "library"}, []string{"/a a", "/b a", "/new a"}},
	} {
		value := "new"
		if c.path[len(c.path)-1] == "library" {
			value = "/new"
		}
		out, err := Put(text, c.path, scalar(value))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}

		var got struct {
			Libraries []Library `yaml:"libraries"`
		}
		if err := yaml.Unmarshal([]byte(out), &got); err != nil || !strings.Contains(out, "# shelf") {
			t.Errorf("%s: %v\n%s", name, err, out)
			continue
		}
		for i, want := range c.want {
			if have := got.Libraries[i].Library + " " + got.Libraries[i].Paths.Rules[0].Path; have != want {
				t.Errorf("%s: entry %d is %q, want %q\n%s", name, i, have, want, out)
			}
		}
	}
}

// A merge key keeps the values it took from what changes.
func TestPutMerged(t *testing.T) {
	const text = "libraries:\n  - &a { name: A, library: /a }\n  - { <<: *a, name: B }\n"
	out, err := Put(text, []string{"libraries", "0", "library"}, scalar("/new"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Libraries []Library `yaml:"libraries"`
	}
	if err := yaml.Unmarshal([]byte(out), &got); err != nil || got.Libraries[0].Library != "/new" || got.Libraries[1].Library != "/a" {
		t.Errorf("%v\n%s", err, out)
	}
}

// Names and references a change does not touch stay as written.
func TestPutKeepsNames(t *testing.T) {
	const text = "libraries:\n  - { name: A, paths: &p { max_name: 9 } }\n  - { name: B, paths: *p }\n"
	out, err := Put(text, []string{"libraries", "0", "name"}, scalar("C"))
	if err != nil || !strings.Contains(out, "&p") || !strings.Contains(out, "*p") {
		t.Errorf("%v\n%s", err, out)
	}
}

// What would fill the memory spelled out is not spelled out.
func TestPutRefusesBig(t *testing.T) {
	text := "libraries:\n  - &l0 [" + strings.Repeat("x, ", 10) + "x]\n"
	for i := 1; i < 12; i++ {
		before := "*l" + strconv.Itoa(i-1)
		text += "  - &l" + strconv.Itoa(i) + " [" + strings.Repeat(before+", ", 9) + before + "]\n"
	}
	if _, err := Put(text, []string{"libraries", "0", "0"}, scalar("y")); !errors.Is(err, ErrAliases) {
		t.Error(err)
	}
}

// The comment behind a reference stays at its place when that is spelled out.
func TestPutKeepsComments(t *testing.T) {
	const text = `libraries:
  - name: A
    paths: &r
      # by title
      rules:
        - path: a
  - name: B
    paths: *r # same as A
    trash: /tb
  - name: C
    paths: *r # as A, too
`
	const want = `libraries:
  - name: A
    paths:
      # by title
      rules:
        - path: new
  - name: B
    paths:
      # same as A
      # by title
      rules:
        - path: a
    trash: /tb
  - name: C
    paths:
      # as A, too
      # by title
      rules:
        - path: a
`
	if out, err := Put(text, []string{"libraries", "0", "paths", "rules", "0", "path"}, scalar("new")); err != nil || out != want {
		t.Errorf("%v\n%s", err, out)
	}
}

// A name in the new value is none of the section: what refers to the same one
// there keeps its value.
func TestPutSameName(t *testing.T) {
	const text = "libraries:\n  - { name: A, paths: &r { rules: [{ path: a }] } }\n  - { name: B, paths: { rules: [{ path: b }] } }\n  - { name: C, paths: *r }\n"
	node, err := RulesNode("paths: &r\n  rules:\n    - path: new\n")
	if err != nil {
		t.Fatal(err)
	}
	out, err := Put(text, []string{"libraries", "1", "paths"}, node)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Libraries []Library `yaml:"libraries"`
	}
	if err := yaml.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"a", "new", "a"} {
		if have := got.Libraries[i].Paths.Rules[0].Path; have != want {
			t.Errorf("entry %d is %q, want %q\n%s", i, have, want, out)
		}
	}
}
