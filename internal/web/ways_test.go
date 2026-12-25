package web_test

import (
	"html"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"kontor/internal/i18n"
)

// The ways of a page are what one can send or follow there, and what it says,
// whatever it looks like. They are kept in testdata/<name>.yaml; with
// WAYS=write they are written anew, which only a change of what the pages do
// calls for.

var (
	wayTag    = regexp.MustCompile(`(?s)<(/?)(form|input|select|option|textarea|button|a)\b([^>]*)>`)
	wayNumber = regexp.MustCompile(`^\d+:`)
	wayFlag   = regexp.MustCompile(`\s(checked|disabled|formnovalidate)\b`)
)

// statement is how many words a text has that says something, not only names
// a field or a button.
const statement = 4

type field struct {
	owner, name, value, kind string
	flags                    []string
	options                  []string
}

// controls are the forms of a page by their id, its fields and submit buttons,
// and where its links lead.
func controls(main string) (forms map[string]map[string]string, fields, buttons []field, links []string) {
	forms = map[string]map[string]string{}
	open, choice := "", -1
	for n, tag := range wayTag.FindAllStringSubmatch(main, -1) {
		closes, kind, a := tag[1] != "", tag[2], attributes(tag[3])
		if closes {
			if kind == "form" {
				open = ""
			}
			continue
		}
		if kind == "a" {
			links = append(links, a["href"])
			continue
		}
		if kind == "form" {
			open = a["id"]
			if open == "" {
				open = strings.Repeat("#", n+1)
			}
			forms[open] = a
			continue
		}
		if kind == "option" {
			if choice >= 0 {
				fields[choice].options = append(fields[choice].options, a["value"])
			}
			continue
		}
		one := field{owner: a["form"], name: a["name"], value: a["value"], kind: a["type"]}
		if one.owner == "" {
			one.owner = open
		}
		for _, flag := range wayFlag.FindAllStringSubmatch(tag[3], -1) {
			one.flags = append(one.flags, flag[1])
		}
		if kind == "button" && one.kind != "button" {
			one.value, one.kind = a["value"], a["formaction"]
			buttons = append(buttons, one)
			continue
		}
		if kind != "input" {
			one.kind = kind
		}
		fields = append(fields, one)
		choice = -1
		if kind == "select" {
			choice = len(fields) - 1
		}
	}
	return forms, fields, buttons, links
}

// sent is how a field shows in the way of a button, "" if not at all.
func (f field) sent() string {
	if f.name == "" || slices.Contains(f.flags, "disabled") {
		return ""
	}
	value := wayNumber.ReplaceAllString(f.value, "_:")
	switch {
	case f.name == "change" || f.name == "seen" || f.name == "gesehen" || strings.HasPrefix(f.name, "war."):
		value = "_"
	case f.kind == "select":
		return f.name + "[" + strings.Join(f.options, ",") + "]"
	case f.kind != "hidden" && f.kind != "radio" && f.kind != "checkbox":
		return f.name
	}
	return f.name + "=" + value
}

// wayOf is the way of a button: where it goes and what goes along.
func wayOf(form map[string]string, b field, fields []field) string {
	to := b.kind
	if to == "" {
		to = form["action"]
	}
	var with []string
	for _, f := range fields {
		if s := f.sent(); f.owner == b.owner && f.name != "pick" && s != "" {
			with = append(with, s)
		}
	}
	slices.Sort(with)
	way := "SEND " + to + " " + strings.Join(slices.Compact(with), " ")
	if b.name != "" {
		way += " button " + field{name: b.name, value: b.value, kind: "hidden"}.sent()
	}
	if slices.Contains(b.flags, "formnovalidate") {
		way += " unchecked"
	}
	return way
}

// ways are those of a page. A tick of the list of many is a way of its own.
func ways(t *testing.T, body string) (out []string) {
	t.Helper()
	main := pageMain.FindStringSubmatch(body)[1]
	forms, fields, buttons, links := controls(main)
	for _, b := range buttons {
		if form, ok := forms[b.owner]; ok { // else e.g. a toggle
			out = append(out, wayOf(form, b, fields))
		}
	}
	for _, f := range fields {
		if f.name == "pick" {
			out = append(out, "TICK "+forms[f.owner]["action"]+" "+f.sent())
		}
	}
	for _, link := range links {
		if !strings.HasPrefix(link, "#") {
			out = append(out, "LINK "+link)
		}
	}
	out = append(out, statements(t, html.UnescapeString(main))...)
	slices.Sort(out)
	return slices.Compact(out)
}

// statements are the statements of the inbox a page makes, by the keys of their texts.
func statements(t *testing.T, page string) (out []string) {
	t.Helper()
	data, err := os.ReadFile("../i18n/de.yaml")
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{}
	if err := yaml.Unmarshal(data, &texts); err != nil {
		t.Fatal(err)
	}
	for key := range texts {
		text := i18n.T(i18n.Pick("de"), key)
		if len(strings.Fields(text)) < statement {
			continue
		}
		// The pattern is slow on a whole page, so first a look for its fixed parts.
		if slices.ContainsFunc(strings.Split(text, "%s"), func(part string) bool { return !strings.Contains(page, part) }) {
			continue
		}
		// A gap at an end can be empty, so it decides nothing; without it the search
		// jumps to the first fixed part instead of trying at every letter.
		text = strings.TrimSuffix(strings.TrimPrefix(text, "%s"), "%s")
		pattern := strings.ReplaceAll(regexp.QuoteMeta(text), "%s", ".{0,200}?")
		if regexp.MustCompile(pattern).MatchString(page) {
			out = append(out, "SAYS "+key)
		}
	}
	return out
}

// keeps checks that pages still have all their ways, by name.
func keeps(t *testing.T, file string, got map[string][]string) {
	t.Helper()
	path := "testdata/" + file + ".yaml"
	if os.Getenv("WAYS") == "write" {
		data, err := yaml.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{}
	if err := yaml.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) != len(got) {
		t.Errorf("%d pages, %d kept", len(got), len(want))
	}
	for name, lines := range want {
		for _, line := range lines {
			if !slices.Contains(got[name], line) {
				t.Errorf("%s lost %s", name, line)
			}
		}
	}
}
