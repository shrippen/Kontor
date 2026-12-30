package plan

import (
	"slices"

	"kontor/internal/model"
)

// importRule says what an import does with a twin that says something else
// than the field did.
type importRule int

const (
	importSpares   importRule = iota // left alone
	importReplaces                   // written over, as an edit of the field would not
)

// textTag is a field of a book that is one text, and the tags that hold it.
//
//	SUBTITLE read and written; TIT3 read in its place, removed with it
type textTag struct {
	at       func(*model.Book) *string
	name     string   // written, and read first
	twins    []string // audiobookshelf reads them as name: removed when it is written
	older    []string // read after these, removed only if the field is emptied
	onImport importRule
}

// textTags are these fields. A new one is a row here. Title, people, year and
// series have rules of their own.
var textTags = []textTag{
	{at: func(b *model.Book) *string { return &b.ASIN }, name: model.TagASIN, older: []string{tagAudibleASIN}},
	{at: func(b *model.Book) *string { return &b.Language }, name: model.TagLanguage},
	{at: func(b *model.Book) *string { return &b.Subtitle }, name: model.TagSubtitle, twins: []string{tagSubtitleFrame}},
	{at: func(b *model.Book) *string { return &b.Publisher }, name: model.TagPublisher, twins: []string{tagPublisherFrame, model.TagLabel}},
	{at: func(b *model.Book) *string { return &b.Description }, name: tagDescItem, twins: []string{tagDescription},
		older: []string{tagComment}, onImport: importReplaces},
}

// of is what a book says in the field.
func (t textTag) of(b model.Book) string { return *t.at(&b) }

// clean is a text in the form the field has in a book.
func (t textTag) clean(text string) string {
	var b model.Book
	*t.at(&b) = text
	return t.of(b.Clean())
}

// names are all tags of the field, in the order they are read.
func (t textTag) names() []string {
	return slices.Concat([]string{t.name}, t.twins, t.older)
}
