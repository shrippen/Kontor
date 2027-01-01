package settings

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Parts are new texts for sections of kontor.yaml, by their keys: "sure" ->
// "sure: 90\n". An empty text takes the section out, so its default holds.
type Parts map[string]string

// Patch puts parts in the place of the sections they name. The rest of the file
// stays to the byte. ErrSection if that would touch another setting.
//
//	kontor.yaml ─ cut at "sure:" ─► before + part + after ─► read again, compared
func Patch(old []byte, parts Parts) ([]byte, error) {
	was, err := whole(old)
	if err != nil {
		return nil, errors.Join(ErrSection, err)
	}

	text := string(old)
	for key, part := range parts {
		before, _, after := cut(text, key)
		if before != "" && !strings.HasSuffix(before, "\n") {
			before += "\n"
		}
		if strings.TrimSpace(part) != "" {
			part = asSection(part, key)
			if !alone(part, key) {
				return nil, fmt.Errorf("%w: %s", ErrSection, key)
			}
		}
		text = before + part + after
	}

	is, err := whole([]byte(text))
	if err != nil {
		return nil, errors.Join(ErrSection, err)
	}
	if key := strayed(was, is, parts); key != "" {
		return nil, fmt.Errorf("%w: %s", ErrSection, key)
	}
	// What was put in has to be found again the next time, not "key :".
	for key, part := range parts {
		if _, found, _ := cut(text, key); (found == "") != (strings.TrimSpace(part) == "") {
			return nil, fmt.Errorf("%w: %s", ErrSection, key)
		}
	}
	return []byte(text), nil
}

// alone says whether a text has this key and no other: one with the value the
// setting has by default would not show as a change of it.
func alone(text, key string) bool {
	var found map[string]yaml.Node
	err := yaml.Unmarshal([]byte(text), &found)
	_, has := found[key]
	return err == nil && has && len(found) == 1
}

// strayed names a setting that differs though parts do not name it, or "".
func strayed(was, is Settings, parts Parts) string {
	a, b := reflect.ValueOf(was), reflect.ValueOf(is)
	for i := range a.NumField() {
		key := yamlName(a.Type().Field(i))
		if _, named := parts[key]; !named && !reflect.DeepEqual(a.Field(i).Interface(), b.Field(i).Interface()) {
			return key
		}
	}
	return ""
}

func yamlName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
	return name
}

// RawSection is the text of a section as it stands in the file; "" if it has
// none.
func RawSection(data []byte, key string) string {
	_, text, _ := cut(string(data), key)
	return text
}

// Put sets one value below the key of a section and returns its new text; the
// comments in it stay. Path goes down by names and, in lists, by numbers; a nil
// value takes the entry out. A change of what an alias stands for is made in its
// place alone: then the section is spelled out.
//
//	Put("concerts:\n  latitude: 1 # home\n", ["concerts", "latitude"], 2)
func Put(section string, path []string, value *yaml.Node) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(section), &doc); err != nil {
		return "", errors.Join(ErrSection, err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	if named(doc.Content[0], path) {
		spelled, err := SpellOut(&doc)
		if err != nil {
			return "", err
		}
		doc = *spelled
	}
	if value != nil {
		// A name in it could be one of the section too, and take its references.
		spelled, err := SpellOut(value)
		if err != nil {
			return "", err
		}
		value = spelled
	}
	if err := put1(doc.Content[0], path, value); err != nil {
		return "", err
	}
	if len(doc.Content[0].Content) == 0 {
		return "", nil
	}

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", err
	}
	return out.String(), nil
}

// Place is where a new name goes in a map.
type Place int

// The places of a new name.
const (
	AtEnd Place = iota
	AtStart
)

// SetEntry sets or adds an entry of a map, or takes it out with a nil value. The
// comments of the value before stay; a new name goes to place. The builder of
// package paths writes its rules with it and SpellOut.
func SetEntry(mapping *yaml.Node, name string, value *yaml.Node, place Place) {
	if place == AtStart && value != nil && Entry(mapping, name) == nil {
		key := &yaml.Node{}
		key.SetString(name)
		mapping.Content = append([]*yaml.Node{key, value}, mapping.Content...)
		return
	}
	_ = put1(mapping, []string{name}, value) // a map takes any name
}

// put1 sets, adds or removes the entry path names below node. A map or list
// that is not there yet is made; one left empty goes.
func put1(node *yaml.Node, path []string, value *yaml.Node) error {
	if node.Kind == yaml.SequenceNode {
		return putItem(node, path, value)
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("%w: %s", ErrSection, path[0])
	}

	at := -1
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == path[0] {
			at = i
		}
	}
	if at < 0 && value == nil {
		return nil
	}
	if at < 0 {
		at = len(node.Content)
		name := &yaml.Node{}
		name.SetString(path[0])
		node.Content = append(node.Content, name, holder(path[1:]))
	}
	if len(path) == 1 {
		if value == nil {
			node.Content = append(node.Content[:at], node.Content[at+2:]...)
			return nil
		}
		node.Content[at+1] = keepComments(node.Content[at+1], value)
		return nil
	}

	below := node.Content[at+1]
	if below.Tag == "!!null" {
		node.Content[at+1] = holder(path[1:])
		below = node.Content[at+1]
	}
	if err := put1(below, path[1:], value); err != nil {
		return err
	}
	if len(below.Content) == 0 {
		node.Content = append(node.Content[:at], node.Content[at+2:]...)
	}
	return nil
}

// putItem is put1 in a list; the number after the last adds one.
func putItem(node *yaml.Node, path []string, value *yaml.Node) error {
	at, err := strconv.Atoi(path[0])
	if err != nil || at < 0 || at > len(node.Content) || at == len(node.Content) && value == nil {
		return fmt.Errorf("%w: no entry %s", ErrSection, path[0])
	}
	if at == len(node.Content) {
		node.Content = append(node.Content, holder(path[1:]))
	}
	if len(path) > 1 {
		return put1(node.Content[at], path[1:], value)
	}
	if value == nil {
		node.Content = append(node.Content[:at], node.Content[at+1:]...)
		return nil
	}
	node.Content[at] = keepComments(node.Content[at], value)
	return nil
}

// holder is an empty list if a number comes next, else an empty map.
func holder(path []string) *yaml.Node {
	if len(path) > 0 {
		if _, err := strconv.Atoi(path[0]); err == nil {
			return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		}
	}
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

// keepComments gives a new value the comments of the old one; the entries of a
// list bring theirs along, and it is written as it was.
func keepComments(old, value *yaml.Node) *yaml.Node {
	value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
	if old.Kind != yaml.SequenceNode || value.Kind != yaml.SequenceNode || len(value.Content) == 0 {
		return value
	}
	value.Style = old.Style
	for _, entry := range value.Content {
		for _, was := range old.Content {
			if was.Value == entry.Value {
				entry.HeadComment, entry.LineComment, entry.FootComment = was.HeadComment, was.LineComment, was.FootComment
			}
		}
	}
	return value
}
