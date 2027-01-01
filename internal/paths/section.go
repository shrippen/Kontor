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
	sectionKey = "paths"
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

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return "", err
	}
	// A changed node would leave the aliases of its anchor behind.
	merged := false
	doc = *spelledOut(&doc, &merged)
	if merged {
		return "", ErrMerge
	}
	root, err := sectionNode(&doc)
	if err != nil {
		return "", err
	}
	list := valueOf(root, rulesKey)
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode}
		root.Content = append([]*yaml.Node{scalar(rulesKey, 0), list}, root.Content...)
	}

	old := list.Content
	list.Kind, list.Tag, list.Style, list.Content = yaml.SequenceNode, "", 0, nil
	for i, rule := range rules {
		list.Content = append(list.Content, ruleNode(old, rule.From, next[i]))
	}

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(yamlIndent)
	if err := errors.Join(enc.Encode(&doc), enc.Close()); err != nil {
		return "", fmt.Errorf("write the rules: %w", err)
	}
	return strings.TrimRight(out.String(), "\n") + "\n", nil
}

// spelledOut copies a document with what each alias stands for in its place and
// without anchors; merged tells of a "<<" key. ReadPaths has refused the
// documents whose aliases have no end.
func spelledOut(node *yaml.Node, merged *bool) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		out := spelledOut(node.Alias, merged)
		out.HeadComment, out.LineComment, out.FootComment = node.HeadComment, node.LineComment, node.FootComment
		return out
	}
	out := *node
	out.Anchor, out.Content = "", make([]*yaml.Node, len(node.Content))
	for i, child := range node.Content {
		*merged = *merged || child.Tag == mergeTag
		out.Content[i] = spelledOut(child, merged)
	}
	return &out
}

// sectionNode is the mapping that holds "rules": below "paths:" or the
// document itself.
func sectionNode(doc *yaml.Node) (*yaml.Node, error) {
	if len(doc.Content) == 0 {
		doc.Kind, doc.Content = yaml.DocumentNode, []*yaml.Node{{Kind: yaml.MappingNode}}
	}
	root := doc.Content[0]
	if below := valueOf(root, sectionKey); below != nil {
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

// valueOf is the value of a key of a mapping, or nil.
func valueOf(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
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
		replaceValue(node, whenKey, whenNode(rule.When))
	}
	if was.Path != rule.Path {
		replaceValue(node, pathKey, scalar(rule.Path, yaml.SingleQuotedStyle))
	}
	return node
}

// replaceValue is setValue that keeps the comments of the value before.
func replaceValue(mapping *yaml.Node, key string, value *yaml.Node) {
	if prior := valueOf(mapping, key); prior != nil && value != nil {
		value.LineComment, value.HeadComment, value.FootComment = prior.LineComment, prior.HeadComment, prior.FootComment
	}
	setValue(mapping, key, value)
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

// setValue sets, adds or drops (value nil) a key; "when" stands first.
func setValue(mapping *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		if value == nil {
			mapping.Content = slices.Delete(mapping.Content, i, i+2)
			return
		}
		mapping.Content[i+1] = value
		return
	}
	if value == nil {
		return
	}
	pair := []*yaml.Node{scalar(key, 0), value}
	if key == whenKey {
		mapping.Content = append(pair, mapping.Content...)
		return
	}
	mapping.Content = append(mapping.Content, pair...)
}
