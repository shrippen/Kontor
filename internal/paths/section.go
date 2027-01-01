package paths

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// The builder changes the rules of a section of kontor.yaml and leaves the
// rest of it: the nodes of the YAML keep their comments.
//
//	text ─► ReadRules ─► builder ─► WriteRules(text, rules) ─► text

const (
	rulesKey   = "rules"
	whenKey    = "when"
	pathKey    = "path"
	mergeTag   = "!!merge" // of the key "<<"
	yamlIndent = 2
)

// ErrMerge means the builder cannot change rules that hold; their text can.
var ErrMerge = fmt.Errorf("%w: \"<<\" is not taken apart, change the text", ErrRule)

// ReadRules are the rules of a section, with or without its "paths:" line,
// each taken apart.
func ReadRules(text string, of model.PathWords) ([]model.RuleBlocks, error) {
	set, err := readSection(text)
	if err != nil {
		return nil, err
	}
	out := make([]model.RuleBlocks, len(set.Rules))
	for i, rule := range set.Rules {
		out[i] = model.RuleBlocks{From: i, When: conditions(rule.When), Path: rule.Path, Levels: Blocks(rule.Path, of)}
	}
	return out, nil
}

// readSection reads a section whose rules are of a size to be taken apart.
func readSection(text string) (settings.Paths, error) {
	set, err := settings.ReadPaths(text)
	if err != nil {
		return set, err
	}
	return set, checkSize(set.Rules)
}

// conditions are those of a rule, by field.
func conditions(when map[string]string) []model.PathCondition {
	var out []model.PathCondition
	for _, field := range slices.Sorted(maps.Keys(when)) {
		out = append(out, model.PathCondition{Field: field, Has: when[field]})
	}
	return out
}

// RuleOf is the setting of a rule of the builder: its path from its lines, or
// else from its one line of text.
func RuleOf(rule model.RuleBlocks, of model.PathWords) settings.PathRule {
	out := settings.PathRule{Path: rule.Path}
	if rule.Levels != nil {
		out.Path = JoinBlocks(rule.Levels, of)
	}
	if len(rule.When) > 0 {
		out.When = map[string]string{}
	}
	for _, c := range rule.When {
		out.When[c.Field] = c.Has
	}
	return out
}

// twice is a field with two conditions, of which a map would keep one, or "".
func twice(when []model.PathCondition) string {
	seen := map[string]bool{}
	for _, c := range when {
		if seen[c.Field] {
			return c.Field
		}
		seen[c.Field] = true
	}
	return ""
}

// WriteRules puts the rules in the place of those of the text. Rules that
// say the same as before leave the text as it is.
func WriteRules(text string, rules []model.RuleBlocks, of model.PathWords) (string, error) {
	set, err := readSection(text)
	if err != nil {
		return "", err
	}
	next := make([]settings.PathRule, len(rules))
	unchanged := len(rules) == len(set.Rules)
	for i, rule := range rules {
		if field := twice(rule.When); field != "" {
			return "", fmt.Errorf("%w: %s stands twice in \"when\"", ErrRule, field)
		}
		next[i] = RuleOf(rule, of)
		unchanged = unchanged && rule.From == i && next[i].Path == set.Rules[i].Path && maps.Equal(next[i].When, set.Rules[i].When)
	}
	if unchanged {
		return text, nil
	}
	if err := checkSize(next); err != nil {
		return "", err
	}

	doc, err := ownNodes(text)
	if err != nil {
		return "", err
	}
	root, err := sectionNode(doc)
	if err != nil {
		return "", err
	}
	list := settings.Entry(root, rulesKey)
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode}
		settings.SetEntry(root, rulesKey, list, settings.AtStart)
	}

	old := list.Content
	list.Kind, list.Tag, list.Style, list.Content = yaml.SequenceNode, "", 0, nil
	for i, rule := range rules {
		list.Content = append(list.Content, ruleNode(old, rule.From, next[i]))
	}

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(yamlIndent)
	if err := errors.Join(enc.Encode(doc), enc.Close()); err != nil {
		return "", fmt.Errorf("write the rules: %w", err)
	}
	return strings.TrimRight(out.String(), "\n") + "\n", nil
}

// ownNodes reads a text with every node in its place: a changed node would
// leave the aliases of its anchor behind.
func ownNodes(text string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, err
	}
	spelled, err := settings.SpellOut(&doc)
	if err != nil {
		return nil, err
	}
	if merges(spelled) {
		return nil, ErrMerge
	}
	return spelled, nil
}

// merges tells of a "<<" key anywhere below node.
func merges(node *yaml.Node) bool {
	return slices.ContainsFunc(node.Content, func(child *yaml.Node) bool {
		return child.Tag == mergeTag || merges(child)
	})
}

// sectionNode is the mapping that holds "rules": below "paths:" or the
// document itself.
func sectionNode(doc *yaml.Node) (*yaml.Node, error) {
	if len(doc.Content) == 0 {
		doc.Kind, doc.Content = yaml.DocumentNode, []*yaml.Node{{Kind: yaml.MappingNode}}
	}
	root := doc.Content[0]
	if below := settings.Entry(root, settings.PathsKey); below != nil {
		root = below
	}
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		root.Kind, root.Tag, root.Value = yaml.MappingNode, "", ""
	}
	if root.Kind != yaml.MappingNode {
		return nil, settings.ErrSection
	}
	return root, nil
}

func scalar(value string, style yaml.Style) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, Style: style}
}

// ruleNode is the node of a rule: the one it came from, with what changed, or
// a new one.
func ruleNode(old []*yaml.Node, from int, rule settings.PathRule) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode}
	if from >= 0 && from < len(old) && old[from].Kind == yaml.MappingNode {
		copied := *old[from]
		copied.Content = slices.Clone(old[from].Content)
		node = &copied
	}

	var was settings.PathRule
	_ = node.Decode(&was) // a new node decodes to nothing
	if !maps.Equal(was.When, rule.When) {
		settings.SetEntry(node, whenKey, whenNode(rule.When), settings.AtStart)
	}
	if was.Path != rule.Path {
		settings.SetEntry(node, pathKey, scalar(rule.Path, yaml.SingleQuotedStyle), settings.AtEnd)
	}
	return node
}

// whenNode is {field: text, …}, nil without conditions.
func whenNode(when map[string]string) *yaml.Node {
	if len(when) == 0 {
		return nil
	}
	node := &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle}
	for _, field := range slices.Sorted(maps.Keys(when)) {
		node.Content = append(node.Content, scalar(field, 0), scalar(when[field], 0))
	}
	return node
}
