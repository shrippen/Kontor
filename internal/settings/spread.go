package settings

import (
	"errors"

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
