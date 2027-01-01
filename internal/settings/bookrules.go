package settings

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	"gopkg.in/yaml.v3"
)

// BookRules are the path rules of a library of audiobooks as text, with the
// line "paths:", as those of the music stand in kontor.yaml. Its number has to
// be one of the file.
func BookRules(data []byte, number int) (Section, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return Section{}, errors.Join(ErrSection, err)
	}
	node := &doc
	if doc.Kind == yaml.DocumentNode {
		node = doc.Content[0]
	}
	for _, name := range []string{LibrariesKey, strconv.Itoa(number), PathsKey} {
		if node = Entry(node, name); node == nil {
			return Section{}, fmt.Errorf("%w: no %s", ErrSection, name)
		}
	}

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	err := enc.Encode(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{scalar(PathsKey), node}})
	if err != nil {
		return Section{}, err
	}
	// Rules that lean on an anchor elsewhere in the file are not read alone.
	rules, err := ReadPaths(out.String())
	if err != nil {
		return Section{}, errors.Join(ErrSection, err)
	}
	sum := sha256.Sum256(out.Bytes())
	return Section{Text: out.String(), Paths: rules, Stamp: hex.EncodeToString(sum[:])}, nil
}

// RulesNode is the text of rules, with the line "paths:" or without it, as the
// entry of a library.
func RulesNode(text string) (*yaml.Node, error) {
	if _, err := ReadPaths(text); err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 {
		return nil, ErrSection // no rules at all
	}
	if below := Entry(doc.Content[0], PathsKey); below != nil {
		return below, nil
	}
	return doc.Content[0], nil
}

// Entry is what a map holds under a name, or a list under a number; nil if
// nothing.
func Entry(node *yaml.Node, name string) *yaml.Node {
	if node.Kind == yaml.SequenceNode {
		if at, err := strconv.Atoi(name); err == nil && at >= 0 && at < len(node.Content) {
			return node.Content[at]
		}
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return node.Content[i+1]
		}
	}
	return nil
}
