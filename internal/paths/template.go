package paths

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// A template is written like a path format of beets:
//
//	$album  ${album}        a field
//	%if{$year,[$year] }     a function; arguments may nest
//	$$  $%  $,  $}          the character itself
type node interface{ text(s scope) string }

// values are the fields of one track, ready for a path.
type values map[string]string

// scope is what a template is filled from: the track's fields and, for
// %aunique, the other albums.
type scope struct {
	have  values
	among *Catalogue // nil: no other album known
	self  string     // the album's folder in among; "" for a new one
}

type (
	literal string
	fieldOf string
	callOf  struct {
		do   function
		args []nodes
	}
	nodes []node
)

func (l literal) text(scope) string   { return string(l) }
func (f fieldOf) text(s scope) string { return s.have[string(f)] }

func (c callOf) text(s scope) string {
	args := make([]string, len(c.args))
	for i, arg := range c.args {
		args[i] = arg.text(s)
	}
	return c.do.run(args, s)
}

func (n nodes) text(s scope) string {
	var out strings.Builder
	for _, part := range n {
		out.WriteString(part.text(s))
	}
	return out.String()
}

// function is a %name{…} with the number of arguments it takes.
type function struct {
	min, max int
	run      func(args []string, s scope) string
}

// plain is a function that needs only its arguments.
func plain(run func(args []string) string) func([]string, scope) string {
	return func(args []string, _ scope) string { return run(args) }
}

func (f function) check(name string, got int) error {
	if got < f.min || got > f.max {
		return fmt.Errorf("%%%s takes %d to %d arguments, got %d", name, f.min, f.max, got)
	}
	return nil
}

var functions = map[string]function{
	"if":      {2, 3, plain(choose)},
	"title":   {1, 1, plain(func(a []string) string { return capWords(a[0]) })},
	"upper":   {1, 1, plain(func(a []string) string { return strings.ToUpper(a[0]) })},
	"lower":   {1, 1, plain(func(a []string) string { return strings.ToLower(a[0]) })},
	"left":    {2, 2, plain(func(a []string) string { r := []rune(a[0]); return string(r[:count(a[1], len(r))]) })},
	"right":   {2, 2, plain(func(a []string) string { r := []rune(a[0]); return string(r[len(r)-count(a[1], len(r)):]) })},
	"aunique": {0, 3, aunique},
}

// choose is %if: an empty text and the number 0 count as no.
func choose(args []string) string {
	given := strings.TrimSpace(args[0])
	number, err := strconv.Atoi(given)
	if given != "" && (err != nil || number != 0) {
		return args[1]
	}
	if len(args) == 3 {
		return args[2]
	}
	return ""
}

// count reads a number of characters, at most limit.
func count(s string, limit int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return max(0, min(n, limit))
}

// capWords is Python's string.capwords: "3CD set" becomes "3cd Set".
func capWords(s string) string {
	words := strings.Fields(s)
	for i, word := range words {
		runes := []rune(strings.ToLower(word))
		runes[0] = unicode.ToTitle(runes[0])
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

const (
	escapable = "$%,}"
	topLevel  = ""   // ends only with the text
	inArgs    = ",}" // ends with the argument
)

type parser struct {
	rest  string
	words vocabulary
}

// parse reads a whole template and checks every name in it.
func parse(text string, words vocabulary) (nodes, error) {
	p := parser{rest: text, words: words}
	return p.until(topLevel)
}

// until reads up to one of the stop characters, which it leaves.
func (p *parser) until(stops string) (nodes, error) {
	var out nodes
	for p.rest != "" && !strings.ContainsRune(stops, rune(p.rest[0])) {
		part, err := p.next(stops)
		if err != nil {
			return nil, err
		}
		out = append(out, part)
	}
	return out, nil
}

func (p *parser) next(stops string) (node, error) {
	switch p.rest[0] {
	case '$':
		return p.field()
	case '%':
		return p.call()
	}

	end := strings.IndexAny(p.rest, "$%"+stops)
	if end < 0 {
		end = len(p.rest)
	}
	return literal(p.take(end)), nil
}

func (p *parser) field() (node, error) {
	p.take(1)
	if p.rest != "" && strings.ContainsRune(escapable, rune(p.rest[0])) {
		return literal(p.take(1)), nil
	}

	braces := strings.HasPrefix(p.rest, "{")
	if braces {
		p.take(1)
	}
	name := p.name()
	if braces {
		if !strings.HasPrefix(p.rest, "}") {
			return nil, fmt.Errorf("${%s is not closed", name)
		}
		p.take(1)
	}
	if _, ok := p.words.fields[name]; !ok {
		return nil, fmt.Errorf("unknown field $%s", name)
	}
	return fieldOf(name), nil
}

func (p *parser) call() (node, error) {
	p.take(1)
	name := p.name()
	do, ok := p.words.functions[name]
	if !ok {
		return nil, fmt.Errorf("unknown function %%%s", name)
	}
	if !strings.HasPrefix(p.rest, "{") {
		return nil, fmt.Errorf("%%%s needs {…}", name)
	}

	args, err := p.args()
	if err != nil {
		return nil, fmt.Errorf("%%%s: %w", name, err)
	}
	if err := do.check(name, len(args)); err != nil {
		return nil, err
	}
	if name == "aunique" {
		err = checkAunique(args)
	}
	return callOf{do: do, args: args}, err
}

// args reads "{a,b}".
func (p *parser) args() ([]nodes, error) {
	var out []nodes
	for {
		p.take(1) // "{" or ","
		arg, err := p.until(inArgs)
		if err != nil {
			return nil, err
		}
		if p.rest == "" {
			return nil, errors.New("{ is not closed")
		}
		out = append(out, arg)
		if p.rest[0] == '}' {
			p.take(1)
			return out, nil
		}
	}
}

func (p *parser) name() string {
	end := strings.IndexFunc(p.rest, func(r rune) bool {
		return r != '_' && (r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r))
	})
	if end < 0 {
		end = len(p.rest)
	}
	return p.take(end)
}

func (p *parser) take(n int) string {
	head := p.rest[:n]
	p.rest = p.rest[n:]
	return head
}
