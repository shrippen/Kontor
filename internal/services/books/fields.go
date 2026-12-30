package books

import (
	"regexp"
	"strings"

	"kontor/internal/model"
)

// field is a field of a book: how the form, the comparison with a service and
// what is taken from one see it. Values are compared as text.
type field struct {
	name  BookField
	text  func(model.Book) string
	take  func(to *model.Book, from model.Book)
	put   func(*model.Book, string) // typed in the form; nil: series, see On
	clean func(*model.Book)         // of a foreign book; nil: taken as it is
}

// textField is a field of one line of text.
func textField(name BookField, at func(*model.Book) *string) field {
	return field{
		name:  name,
		text:  func(b model.Book) string { return *at(&b) },
		take:  func(to *model.Book, from model.Book) { *at(to) = *at(&from) },
		put:   func(b *model.Book, text string) { *at(b) = text },
		clean: func(b *model.Book) { *at(b) = line(*at(b)) },
	}
}

// peopleField is a field of names.
func peopleField(name BookField, at func(*model.Book) *[]string) field {
	return field{
		name:  name,
		text:  func(b model.Book) string { return joined(*at(&b)) },
		take:  func(to *model.Book, from model.Book) { *at(to) = *at(&from) },
		put:   func(b *model.Book, text string) { *at(b) = []string{text} },
		clean: func(b *model.Book) { *at(b) = people(*at(b)) },
	}
}

// bookFields are all fields the owner can change, in the order a page offers
// them. A new one is a row here. Year and description have rules of their own,
// series and part are one field to choose and two to type.
var bookFields = []field{
	textField(FieldTitle, func(b *model.Book) *string { return &b.Title }),
	textField(FieldSubtitle, func(b *model.Book) *string { return &b.Subtitle }),
	peopleField(FieldAuthors, func(b *model.Book) *[]string { return &b.Authors }),
	peopleField(FieldNarrators, func(b *model.Book) *[]string { return &b.Narrators }),
	{
		name:  FieldSeries,
		text:  seriesOf,
		take:  func(to *model.Book, from model.Book) { to.Series = from.Series },
		clean: cleanSeries,
	},
	yearField(),
	textField(FieldASIN, func(b *model.Book) *string { return &b.ASIN }),
	textField(FieldPublisher, func(b *model.Book) *string { return &b.Publisher }),
	textField(FieldLanguage, func(b *model.Book) *string { return &b.Language }),
	aboutField(),
}

// yearField is not cleaned as a line: cleanBook keeps only what is a year.
func yearField() field {
	out := textField(FieldYear, func(b *model.Book) *string { return &b.Date })
	out.clean = nil
	return out
}

// aboutField keeps its paragraphs.
func aboutField() field {
	out := textField(FieldAbout, func(b *model.Book) *string { return &b.Description })
	out.clean = cleanAbout
	return out
}

var paragraphs = regexp.MustCompile(`\n{3,}`)

func cleanAbout(b *model.Book) {
	var lines []string
	for text := range strings.SplitSeq(model.Shorten(model.Visible(b.Description), maxText), "\n") {
		lines = append(lines, strings.Join(strings.Fields(text), " "))
	}
	b.Description = paragraphs.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
}

// cleanSeries keeps the main series, if it has a name.
func cleanSeries(b *model.Book) {
	all := b.Series
	b.Series = nil
	if len(all) > 0 && line(all[0].Name) != "" {
		b.Series = []model.BookSeries{{Name: line(all[0].Name), Part: line(all[0].Part)}}
	}
}

// Texts are the fields of a book as a form has them. Those of what the page
// showed tell whether something else is stored by now.
func Texts(b model.Book) map[BookField]string {
	out := map[BookField]string{}
	for _, f := range bookFields {
		out[f.name] = f.text(b)
	}

	// The form has the series and its part apart.
	out[FieldSeries], out[FieldPart] = "", ""
	if len(b.Series) > 0 {
		out[FieldSeries], out[FieldPart] = b.Series[0].Name, b.Series[0].Part
	}
	return out
}

// Values are the Texts of a book in a fixed order.
func Values(b model.Book) []string {
	texts := Texts(b)
	var out []string
	for _, f := range bookFields {
		out = append(out, texts[f.name])
		if f.name == FieldSeries {
			out = append(out, texts[FieldPart])
		}
	}
	return out
}
