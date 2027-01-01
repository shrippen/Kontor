package paths

import (
	"regexp"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// A path is taken apart for the builder and put together again: a block keeps
// its source, so JoinBlocks(Blocks(x)) is x byte for byte.

// levelSep divides the folders of a path, as compile reads it.
const levelSep = "/"

// wordsOf is the vocabulary of the music or of audiobooks.
func wordsOf(of model.PathWords) vocabulary {
	if of == model.BookWords {
		return books
	}
	return albums
}

// Blocks takes a path apart, one line per folder. A line that cannot be read
// is one raw block.
func Blocks(path string, of model.PathWords) [][]model.PathBlock {
	parts := strings.Split(path, levelSep)
	out := make([][]model.PathBlock, len(parts))
	for i, part := range parts {
		out[i] = lineBlocks(part, wordsOf(of))
	}
	return out
}

// lineBlocks is Blocks of one folder.
func lineBlocks(text string, words vocabulary) []model.PathBlock {
	if len(text) > maxPath {
		return []model.PathBlock{{Kind: model.BlockRaw, Raw: text}}
	}
	out := []model.PathBlock{}
	p := parser{rest: text, words: words}
	for p.rest != "" {
		before := p.rest
		part, err := p.next(topLevel)
		if err != nil {
			return []model.PathBlock{{Kind: model.BlockRaw, Raw: text}}
		}

		block := blockOf(part, before[:len(before)-len(p.rest)], words)
		if last := len(out) - 1; block.Kind == model.BlockText && last >= 0 && out[last].Kind == model.BlockText {
			out[last].Text += block.Text
			out[last].Raw += block.Raw
			continue
		}
		out = append(out, block)
	}
	return out
}

// blockOf describes one node that came from raw.
func blockOf(part node, raw string, words vocabulary) model.PathBlock {
	switch v := part.(type) {
	case literal:
		return model.PathBlock{Kind: model.BlockText, Raw: raw, Text: string(v)}
	case fieldOf:
		return model.PathBlock{Kind: model.BlockField, Raw: raw, Field: string(v)}
	}

	name, args := splitCall(raw, words)
	call := part.(callOf)
	if name == "aunique" {
		block := model.PathBlock{Kind: model.BlockUnique, Raw: raw, Args: args}
		if len(args) == auniqueArgs && args[auniqueArgs-1] == "" {
			block.Brackets = model.BracketsNone
		}
		return block
	}
	if block, ok := cased(name, call, args); ok {
		block.Raw = raw
		return block
	}
	if block, ok := conditional(name, call, args, words); ok {
		block.Raw = raw
		return block
	}
	return model.PathBlock{Kind: model.BlockRaw, Raw: raw}
}

// splitCall reads the name and the sources of the arguments of "%name{a,b}".
func splitCall(raw string, words vocabulary) (string, []string) {
	p := parser{rest: raw[1:], words: words}
	name := p.name()

	var args []string
	for p.rest != "" && p.rest[0] != '}' {
		p.take(1) // "{" or ","
		before := p.rest
		if _, err := p.until(inArgs); err != nil {
			break
		}
		args = append(args, before[:len(before)-len(p.rest)])
	}
	return name, args
}

// cased is %title{$album} and its kind.
func cased(name string, call callOf, args []string) (model.PathBlock, bool) {
	shape := model.BlockCase(name)
	if !slices.Contains([]model.BlockCase{model.CaseTitle, model.CaseUpper, model.CaseLower, model.CaseLeft}, shape) {
		return model.PathBlock{}, false
	}
	field, ok := onlyField(call.args[0])
	if !ok {
		return model.PathBlock{}, false
	}
	block := model.PathBlock{Kind: model.BlockField, Field: field, Case: shape}
	if shape == model.CaseLeft {
		if _, ok := literalOf(call.args[1]); !ok {
			return model.PathBlock{}, false
		}
		block.Count = args[1]
	}
	return block, true
}

// conditional is %if{cond,text $field text}: cond the field itself, or a
// literal that always holds.
func conditional(name string, call callOf, args []string, words vocabulary) (model.PathBlock, bool) {
	if name != "if" || len(call.args) != 2 {
		return model.PathBlock{}, false
	}
	block := model.PathBlock{Kind: model.BlockField}
	var before, after strings.Builder
	found := false
	for i, part := range call.args[1] {
		if text, ok := part.(literal); ok {
			if found {
				after.WriteString(string(text))
				continue
			}
			before.WriteString(string(text))
			continue
		}
		if found {
			return model.PathBlock{}, false
		}
		inner, ok := fieldBlock(part, i, args[1], words)
		if !ok {
			return model.PathBlock{}, false
		}
		block, found = inner, true
	}

	cond, ok := condition(call.args[0], args[0], block.Field)
	if !found || !ok {
		return model.PathBlock{}, false
	}
	block.Cond, block.Before, block.After = cond, before.String(), after.String()
	return block, true
}

// fieldBlock is the field inside a condition, maybe with a casing.
func fieldBlock(part node, i int, source string, words vocabulary) (model.PathBlock, bool) {
	switch v := part.(type) {
	case fieldOf:
		return model.PathBlock{Kind: model.BlockField, Field: string(v)}, true
	case callOf:
		// The source of the i-th node, to read the name of the function.
		p := parser{rest: source, words: words}
		for range i {
			if _, err := p.next(inArgs); err != nil {
				return model.PathBlock{}, false
			}
		}
		before := p.rest
		if _, err := p.next(inArgs); err != nil {
			return model.PathBlock{}, false
		}
		name, args := splitCall(before[:len(before)-len(p.rest)], words)
		return cased(name, v, args)
	}
	return model.PathBlock{}, false
}

// condition reads the first argument of %if.
func condition(arg nodes, source, field string) (string, bool) {
	if name, ok := onlyField(arg); ok {
		return model.CondKnown, name == field
	}
	text, ok := literalOf(arg)
	return source, ok && choose([]string{text, "yes"}) == "yes"
}

func onlyField(arg nodes) (string, bool) {
	if len(arg) != 1 {
		return "", false
	}
	field, ok := arg[0].(fieldOf)
	return string(field), ok
}

// literalOf is the text of an argument without fields and functions.
func literalOf(arg nodes) (string, bool) {
	var out strings.Builder
	for _, part := range arg {
		text, ok := part.(literal)
		if !ok {
			return "", false
		}
		out.WriteString(string(text))
	}
	return out.String(), true
}

// JoinBlocks puts lines of blocks together. An unchanged block keeps its
// source.
func JoinBlocks(lines [][]model.PathBlock, of model.PathWords) string {
	out := make([]string, len(lines))
	for i, line := range lines {
		parts := make([]string, len(line))
		for n, block := range line {
			parts[n] = source(block, wordsOf(of))
		}
		out[i] = joined(parts)
	}
	return strings.Join(out, levelSep)
}

// PlaceOf tells where the block at i of a line is once the line was written and
// read again, as an empty block goes, texts side by side become one and a raw
// block may become several; -1 if it is gone. A field that falls apart from its
// texts is where the field is.
//
// It is found by its bytes in the text: the blocks before it need not read
// alone as they do in the line, e.g. one that ends in "$".
func PlaceOf(line []model.PathBlock, i int, of model.PathWords) int {
	if i < 0 || i >= len(line) {
		return -1
	}
	write := func(blocks []model.PathBlock) string {
		return JoinBlocks([][]model.PathBlock{blocks}, of)
	}
	own := write(line[i : i+1])
	if own == "" {
		return -1
	}
	// What follows may add braces to it, but does not move its start.
	start := len(write(line[:i+1])) - len(own)

	from := 0
	for n, block := range lineBlocks(write(line), wordsOf(of)) {
		to := from + len(block.Raw)
		if line[i].Kind != model.BlockField && start < to {
			return n
		}
		alike := block.Kind == line[i].Kind && block.Field == line[i].Field
		if alike && from >= start && from < start+len(own) {
			return n
		}
		from = to
	}
	return -1
}

// source is the text of a block.
func source(block model.PathBlock, words vocabulary) string {
	if block.Raw != "" && (block.Kind == model.BlockRaw || same(block, words)) {
		return oneLine(block.Raw)
	}
	switch block.Kind {
	case model.BlockText:
		return escaped(block.Text, "$%")
	case model.BlockUnique:
		return uniqueSource(block)
	case model.BlockField:
		return fieldSource(block)
	}
	return oneLine(block.Raw)
}

// uniqueSource writes %aunique. An empty third argument means no brackets, so
// it stays only then; other empty arguments at the end say nothing.
func uniqueSource(block model.PathBlock) string {
	args := slices.Clone(block.Args)
	switch {
	case block.Brackets == model.BracketsNone:
		args = append(append(args, "", "")[:auniqueArgs-1], "")
	case len(args) < auniqueArgs || args[auniqueArgs-1] == "":
		args = args[:min(len(args), auniqueArgs-1)]
		for len(args) > 0 && strings.TrimSpace(args[len(args)-1]) == "" {
			args = args[:len(args)-1]
		}
	}
	return "%aunique{" + oneLine(strings.Join(args, ",")) + "}"
}

// same says whether the source of a block still says what the block says.
func same(block model.PathBlock, words vocabulary) bool {
	read := lineBlocks(block.Raw, words)
	if len(read) != 1 {
		return false
	}
	a, b := read[0], block
	return a.Kind == b.Kind && a.Field == b.Field && a.Case == b.Case && a.Count == b.Count && a.Cond == b.Cond &&
		a.Before == b.Before && a.After == b.After && a.Text == b.Text && a.Brackets == b.Brackets && slices.Equal(a.Args, b.Args)
}

func fieldSource(block model.PathBlock) string {
	value := "$" + block.Field
	switch block.Case {
	case model.CaseTitle, model.CaseUpper, model.CaseLower:
		value = "%" + string(block.Case) + "{" + value + "}"
	case model.CaseLeft:
		value = "%left{" + value + "," + escaped(block.Count, escapable) + "}"
	}

	if block.Cond == "" {
		return joined([]string{escaped(block.Before, "$%"), value, escaped(block.After, "$%")})
	}
	cond := block.Cond
	if cond == model.CondKnown {
		cond = "$" + block.Field
	}
	inner := joined([]string{escaped(block.Before, escapable), value, escaped(block.After, escapable)})
	return "%if{" + oneLine(cond) + "," + inner + "}"
}

// oneLine drops the divider of folders, which no single block may hold.
func oneLine(text string) string { return strings.ReplaceAll(text, levelSep, "") }

// escaped writes each of the special characters as itself: "$" -> "$$".
func escaped(text, special string) string {
	var out strings.Builder
	for _, r := range oneLine(text) {
		if strings.ContainsRune(special, r) {
			out.WriteByte('$')
		}
		out.WriteRune(r)
	}
	return out.String()
}

var (
	// openField ends with a field whose name would grow with what follows; the
	// dollars before tell it from an escaped "$".
	openField = regexp.MustCompile(`(\$+)([A-Za-z0-9_]+)$`)
	nameStart = regexp.MustCompile(`^[A-Za-z0-9_]`)
)

// joined puts sources side by side: "$album" before "x" becomes "${album}x".
// Each part is looked at with the one before it only: a field ends the part it
// is in.
func joined(parts []string) string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		if last := len(out) - 1; last >= 0 && nameStart.MatchString(part) {
			out[last] = closed(out[last])
		}
		out = append(out, part)
	}
	return strings.Join(out, "")
}

// closed puts braces around a field at the end of a source.
func closed(text string) string {
	m := openField.FindStringSubmatchIndex(text)
	if m == nil || (m[3]-m[2])%2 == 0 {
		return text
	}
	return text[:m[4]] + "{" + text[m[4]:] + "}"
}

// LineFlaws says why each folder of a path cannot be read; "" for one that
// can.
func LineFlaws(path string, of model.PathWords) []string {
	parts := strings.Split(path, levelSep)
	out := make([]string, len(parts))
	for i, part := range parts {
		if _, err := parse(part, wordsOf(of)); err != nil {
			out[i] = err.Error()
		}
	}
	return out
}

// CheckRule says why one rule does not work, apart from its place among the
// others.
func CheckRule(set settings.PathRule, of model.PathWords) error {
	_, err := compile(set, wordsOf(of))
	return err
}
