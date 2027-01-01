package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/library"
)

// The builder of the path rules (static/pathbuilder.js). The script holds the
// rules and sends them; the server alone reads and writes the language of the
// paths and answers with the markup.
//
//	{words, section, rules?, at?} ─► Build ─► {text, rules, html, place, refused, counting}
const (
	builderPath  = rulesPath + "/bausteine"
	builderField = "modell"
)

// builderAsk is what the script sends.
type builderAsk struct {
	Words   model.PathWords    `json:"words"`
	Section string             `json:"section"`
	Rules   []model.RuleBlocks `json:"rules"` // nil: read the section
	At      *[3]int            `json:"at"`    // rule, line and place of the block in use
}

// builderReply is what it gets.
type builderReply struct {
	Text     string             `json:"text"`
	Rules    []model.RuleBlocks `json:"rules"`
	HTML     string             `json:"html"`
	Place    int                `json:"place"`    // of the block in use by now, -1: gone
	Refused  bool               `json:"refused"`  // the text is without the change
	Counting bool               `json:"counting"` // the preview is not there yet
}

// builderView is the markup of the builder.
type builderView struct {
	Lang i18n.Lang
	library.Built
	Tree  []*folderNode // the examples that have a path
	Lost  []library.Example
	Quick []library.PathField // of Fields
	More  []library.PathField
}

// folderNode is a folder or file of the preview.
type folderNode struct {
	Name     string
	Children []*folderNode
	Albums   []library.Example // of which this is the first file
}

// HasUnique says whether the words know %aunique.
func (v builderView) HasUnique() bool { return slices.Contains(v.Funcs, "aunique") }

func (s *server) buildRules(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, rulesLimit) {
		return
	}
	var ask builderAsk
	words := []model.PathWords{model.MusicWords, model.BookWords}
	if err := json.Unmarshal([]byte(r.PostForm.Get(builderField)), &ask); err != nil || !slices.Contains(words, ask.Words) {
		s.fail(w, r, model.BadInput(formUnreadable))
		return
	}

	built, err := s.Library.Build(ask.Words, ask.Section, ask.Rules)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	view := builderViewOf(langOf(r), built)
	var html strings.Builder
	if err := s.pages["regeln"].ExecuteTemplate(&html, "path-builder", view); err != nil {
		s.fail(w, r, err)
		return
	}

	rules := make([]model.RuleBlocks, len(built.Rules))
	for i, rule := range built.Rules {
		rules[i] = rule.RuleBlocks
	}
	place := -1
	if ask.At != nil && !built.Refused {
		place = s.Library.BlockAt(ask.Words, ask.Rules, *ask.At)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(builderReply{Text: built.Text, Rules: rules, HTML: html.String(), Place: place, Refused: built.Refused, Counting: built.Counting})
}

func builderViewOf(lang i18n.Lang, built library.Built) builderView {
	view := builderView{Lang: lang, Built: built}
	for _, field := range built.Fields {
		if field.Quick {
			view.Quick = append(view.Quick, field)
			continue
		}
		view.More = append(view.More, field)
	}

	root := &folderNode{}
	for _, example := range built.Examples {
		if example.New == "" {
			view.Lost = append(view.Lost, example)
			continue
		}
		root.add(append(strings.Split(example.New, "/"), example.File), example)
	}
	view.Tree = root.Children
	return view
}

// add puts a file into the tree.
func (n *folderNode) add(names []string, example library.Example) {
	at := n
	for _, name := range names {
		i := slices.IndexFunc(at.Children, func(c *folderNode) bool { return c.Name == name })
		if i < 0 {
			i = len(at.Children)
			at.Children = append(at.Children, &folderNode{Name: name})
		}
		at = at.Children[i]
	}
	at.Albums = append(at.Albums, example)
}
