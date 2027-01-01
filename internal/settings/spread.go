package settings

import (
	"errors"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxSpread is how long a text may be with each alias spelled out, in bytes,
// where each entry counts for at least one. The forms take less than this.
const maxSpread = 1 << 20

// ErrAliases means the aliases of a text stand for more than settings hold.
var ErrAliases = errors.New("the aliases in kontor.yaml stand for too much")

// checkSpread refuses a text whose aliases ("*a") would fill the memory once
// they are spelled out, as decoding it does. Reading it into nodes does not.
func checkSpread(text []byte) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(text, &doc); err != nil {
		return nil // whoever decodes it says what is wrong
	}
	if spread(&doc, map[*yaml.Node]int{}) > maxSpread {
		return ErrAliases
	}
	return nil
}

// spread is the length of a node spelled out, or more than maxSpread. known
// holds those of the anchors; one still at work holds itself.
func spread(node *yaml.Node, known map[*yaml.Node]int) int {
	if node.Kind == yaml.AliasNode {
		return spread(node.Alias, known)
	}
	if size, ok := known[node]; ok {
		return size
	}
	if node.Anchor != "" {
		known[node] = maxSpread + 1
	}

	size := 1 + len(node.Value) + len(node.HeadComment) + len(node.LineComment) + len(node.FootComment)
	for _, child := range node.Content {
		size = min(size+spread(child, known), maxSpread+1)
	}
	if node.Anchor != "" {
		known[node] = size
	}
	return size
}

// SpellOut copies a document with what each alias stands for in its place and
// without anchors, so that a change of one place changes no other. ErrAliases
// for what would fill the memory.
//
//	a: &x 1     a: 1
//	b: *x   ─►  b: 1
func SpellOut(node *yaml.Node) (*yaml.Node, error) {
	if spread(node, map[*yaml.Node]int{}) > maxSpread {
		return nil, ErrAliases
	}
	return spelledOut(node), nil
}

// spelledOut is SpellOut of what is known to be small enough; an alias keeps its
// comments. The one behind it goes above a map or list: these span lines, and
// yaml would write it behind the last.
func spelledOut(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		out := spelledOut(node.Alias)
		out.HeadComment, out.LineComment, out.FootComment = node.HeadComment, node.LineComment, node.FootComment
		if out.Style&yaml.FlowStyle == 0 && len(out.Content) > 0 && out.LineComment != "" {
			first := out.Content[0]
			first.HeadComment, out.LineComment = strings.TrimSpace(out.LineComment+"\n"+first.HeadComment), ""
		}
		return out
	}

	out := *node
	out.Anchor, out.Content = "", make([]*yaml.Node, len(node.Content))
	for i, child := range node.Content {
		out.Content[i] = spelledOut(child)
	}
	return &out
}

// named says whether a change at path goes through an alias, or alters what an
// alias stands for.
func named(root *yaml.Node, path []string) bool {
	referred := map[*yaml.Node]bool{}
	aliases(root, referred)

	node := root
	for _, name := range path {
		if node.Kind == yaml.AliasNode || referred[node] {
			return true
		}
		if node = Entry(node, name); node == nil {
			return false
		}
	}
	return holds(node, referred)
}

// aliases notes what the aliases below node stand for.
func aliases(node *yaml.Node, referred map[*yaml.Node]bool) {
	if node.Kind == yaml.AliasNode {
		referred[node.Alias] = true
		return
	}
	for _, child := range node.Content {
		aliases(child, referred)
	}
}

// holds says whether node is an alias, or has something below it that one
// stands for.
func holds(node *yaml.Node, referred map[*yaml.Node]bool) bool {
	if node.Kind == yaml.AliasNode || referred[node] {
		return true
	}
	return slices.ContainsFunc(node.Content, func(child *yaml.Node) bool {
		return child.Kind != yaml.AliasNode && holds(child, referred)
	})
}
