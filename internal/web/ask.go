package web

import (
	"slices"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
)

// say is a text of the catalogue with what it names: numbers are written as the
// language does.
type say struct {
	Key  string
	Args []any
}

func (s say) in(lang i18n.Lang) string {
	args := make([]any, len(s.Args))
	for i, arg := range s.Args {
		switch arg := arg.(type) {
		case int:
			args[i] = number(lang, arg)
		case said:
			args[i] = arg.in(lang)
		default:
			args[i] = arg
		}
	}
	return i18n.T(lang, s.Key, args...)
}

// joined are texts side by side: "Änderungen: 2 · Bibliothek: Romane".
type joined []said

func (j joined) in(lang i18n.Lang) string {
	parts := make([]string, len(j))
	for i, part := range j {
		parts[i] = part.in(lang)
	}
	return strings.Join(parts, " · ")
}

// many is a text with a number, or the one for a single thing: key + ".one".
func many(key string, count int) say {
	if count == 1 {
		return say{Key: key + ".one"}
	}
	return say{Key: key, Args: []any{count}}
}

// unit is the word below a big number: "Titel", or key + ".one" for a single.
func unit(lang i18n.Lang, key string, count int) string {
	if count == 1 {
		return i18n.T(lang, key+".one")
	}
	return i18n.T(lang, key)
}

// question is what each page shows that asks before a change: the blocks "ask"
// and "ask-yes".
//
//	3 Bücher verschieben?          Title
//	Bibliothek: Romane             Text
//	! Das kann dauern.             Warn, Newer
//	Fog    Ann/x → Ann/Fog         Names, the first five; the rest folded
//	Liegen bleiben: 1              Stay
//	Zurücknehmen: unter Verlauf    Safe
//	[Ja, verschieben] [Abbrechen]  Yes, Leave
type question struct {
	Title, Text said
	Warn        []said
	Newer       *historyRow // the change that had better go back first
	Names       []named
	Stay        []named // what is left out, with the reason

	Action, Leave string // addresses
	Fields        []formValue
	Yes           string // key of the text of its button; "" where there is nothing to agree to
	Risk          risk
	Safe          string // key of the sentence about the way back
}

// risk says how the button that agrees looks.
type risk string

const (
	riskNone  risk = ""
	riskTrash risk = "trash" // it puts things in the trash
)

// named is an album, book, folder or file a question is about. From and To are
// as model.Place writes them; without To it stays where it is.
type named struct {
	Name, Link string
	From, To   string
	More       said // what else to say of it, or nil
}

// formValue is a hidden field of the form.
type formValue struct{ Name, Value string }

// fieldsOf are values of one field, one hidden field each.
func fieldsOf(name string, values []string) (out []formValue) {
	for _, value := range values {
		out = append(out, formValue{name, value})
	}
	return out
}

// shownNames are the names that show at once, foldedNames the others.
func shownNames(list []named) []named  { return list[:min(len(list), namesShown)] }
func foldedNames(list []named) []named { return list[min(len(list), namesShown):] }

// shownFiles and foldedFiles cut a list of file names the same way.
func shownFiles(names []string) []string  { return names[:min(len(names), namesShown)] }
func foldedFiles(names []string) []string { return names[min(len(names), namesShown):] }

// inboxPlace is a folder of the inbox, with or without "inbox/" before it, as
// model.Place writes it.
func inboxPlace(folder string) string {
	return model.Place{Root: model.RootInbox, Rel: withoutInbox(folder)}.String()
}

// filesNamed names files that go somewhere, for a question.
func filesNamed(places []string) (out []named) {
	for _, place := range slices.Compact(places) {
		out = append(out, named{From: place})
	}
	return out
}
