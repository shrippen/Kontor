package web

import (
	"slices"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
)

// menuEntry is one of the eight points of the menu, by the key of its text.
type menuEntry string

const (
	menuShelf   menuEntry = "nav.shelf"
	menuMusic   menuEntry = "nav.library"
	menuBooks   menuEntry = "nav.books"
	menuInbox   menuEntry = "nav.inbox"
	menuNews    menuEntry = "nav.news"
	menuFinds   menuEntry = "nav.discover"
	menuUpkeep  menuEntry = "nav.upkeep"
	menuHistory menuEntry = "nav.history"
)

// menuOf says under which entry a page lies. "" is under none: the page before
// the menu, and that of the search.
var menuOf = map[string]menuEntry{
	signInView:      "",
	"suche":         "", // found from anywhere, under no point
	"laeuft":        "", // behind the sign in the header
	"ueber":         "", // behind the version at the foot
	"regal":         menuShelf,
	"bibliothek":    menuMusic,
	"album":         menuMusic,
	"kuenstler":     menuMusic,
	"tags":          menuMusic,
	"bilder":        menuMusic,
	"abgleich":      menuMusic,
	"auswahltags":   menuMusic,
	"auswahltexte":  menuMusic,
	"durchgang":     menuMusic,
	"liedtexte":     menuMusic,
	"liedtext":      menuMusic,
	"klartext":      menuUpkeep,
	"auswertung":    menuMusic,
	"buecher":       menuBooks,
	"buch":          menuBooks,
	"buchaenderung": menuBooks,
	"eingang":       menuInbox,
	"hoerbuch":      menuInbox,
	"bestaetigen":   menuInbox,
	"eintragen":     menuInbox,
	"zuordnen":      menuInbox,
	"vgmdb":         menuInbox,
	"neues":         menuNews,
	"angekuendigt":  menuNews,
	"beobachtet":    menuNews,
	"diskografie":   menuNews,
	"nachschub":     menuNews,
	"entdecken":     menuFinds,
	"konzerte":      menuFinds,
	"wartung":       menuUpkeep,
	"buchwartung":   menuUpkeep,
	"buchfrage":     menuUpkeep,
	"originale":     menuUpkeep,
	"papierkorb":    menuUpkeep,
	"ordner":        menuUpkeep,
	"regeln":        "", // the settings, behind the gear in the header
	"tagregeln":     "",
	"namen":         "",
	"buchregeln":    "",
	"einstellungen": "",
	"plugins":       "",
	"neustart":      "",
	"eintraege":     menuUpkeep,
	"lautheit":      menuUpkeep,
	"doppelte":      menuUpkeep,
	"qualitaet":     menuUpkeep,
	"endungen":      menuUpkeep,
	"schreibweisen": menuUpkeep,
	"zugang":        menuUpkeep,
	"gesundheit":    menuUpkeep,
	"diagnose":      menuUpkeep,
	"verlauf":       menuHistory,
	"aenderung":     menuHistory,
}

// menuItem is a point of the menu as a page shows it.
type menuItem struct {
	Text  string // key of its text
	Link  string
	Count int // 0: none is shown
	On    bool
}

// barItems is how many points the bar of a phone has room for beside "more".
const barItems = 4

// Folds says whether the page needs Kante's script: it folds what stands at the
// side, or names its charts.
func (v view) Folds() bool {
	return slices.Contains([]string{"auswertung", "bibliothek", "wartung", "buchwartung", "gesundheit", "diagnose", "papierkorb"}, v.Page)
}

// MusicUpkeep is what of the maintenance's number is the music's.
func (v view) MusicUpkeep() int {
	n := v.Menu.Upkeep.All
	for _, books := range v.Menu.Books {
		n -= books.All
	}
	return n
}

// flagged is what the maintenance's number counts, by what each is.
type flagged struct{ Albums, Books, Folders int }

// Flagged is that of all libraries.
func (v view) Flagged() flagged {
	music, bare := v.MusicUpkeep(), v.Menu.Upkeep.Bare
	return flagged{Albums: music - bare, Books: v.Menu.Upkeep.All - music, Folders: bare}
}

// CareTotal says it of the maintenance page shown, the music's or that of one
// library of audiobooks; "" for none. The music's page speaks of the books only
// if the music has nothing: its number beside the menu counts them too.
//
//	1 Album und 2 Ordner ohne Musik fallen auf.
func (v view) CareTotal() string {
	picked := v.Flagged()
	if picked.Albums+picked.Folders > 0 {
		picked.Books = 0
	}
	if v.Shelf != "" {
		picked = flagged{Books: v.Menu.Books[v.Shelf].All}
	}

	var words []string
	for _, p := range []part{{"care.found.albums", picked.Albums}, {"care.found.folders", picked.Folders}, {"care.found.books", picked.Books}} {
		if p.count > 0 {
			words = append(words, i18n.T(v.Lang, many(p.key, p.count).Key, number(v.Lang, p.count)))
		}
	}
	if len(words) == 0 {
		return ""
	}
	total := picked.Albums + picked.Books + picked.Folders
	return i18n.T(v.Lang, many("care.found", total).Key, v.listed(words))
}

// listed joins words as a sentence does: "a, b und c".
func (v view) listed(words []string) string {
	last := len(words) - 1
	if last == 0 {
		return words[0]
	}
	return i18n.T(v.Lang, "care.found.and", strings.Join(words[:last], ", "), words[last])
}

// UpkeepName names the tile of the maintenance by what its number counts.
func (v view) UpkeepName() string {
	all := v.Flagged()
	var nouns []string
	for _, p := range []part{{"care.noun.albums", all.Albums}, {"care.noun.books", all.Books}, {"care.noun.folders", all.Folders}} {
		if p.count > 0 {
			nouns = append(nouns, i18n.T(v.Lang, p.key))
		}
	}
	if len(nouns) == 0 {
		return i18n.T(v.Lang, "tile.upkeep")
	}
	return i18n.T(v.Lang, "tile.upkeep.of", v.listed(nouns))
}

// Items are the points of the menu. All audiobooks are one: it leads to the
// first library, whose page leads to the others.
func (v view) Items() []menuItem {
	var out []menuItem
	add := func(entry menuEntry, link string, count int) {
		out = append(out, menuItem{Text: string(entry), Link: link, Count: count, On: menuOf[v.Page] == entry})
	}
	add(menuShelf, "/", 0)
	add(menuMusic, "/bibliothek", 0)
	if len(v.Books) > 0 {
		add(menuBooks, shelfPath(v.Books[0]), 0)
	}
	add(menuInbox, inboxPath, v.Menu.Inbox.All)
	add(menuNews, newsPath, v.Menu.News.All)
	add(menuFinds, discoverPath, 0)
	add(menuUpkeep, "/wartung", v.Menu.Upkeep.All+v.Menu.Health.All)
	add(menuHistory, historyPath, 0)
	return out
}

// BarItems are those in the bar of a phone, MoreItems the rest.
func (v view) BarItems() []menuItem  { return v.Items()[:barItems] }
func (v view) MoreItems() []menuItem { return v.Items()[barItems:] }

// MoreOn says whether the page lies under one of MoreItems.
func (v view) MoreOn() bool {
	return slices.ContainsFunc(v.MoreItems(), func(item menuItem) bool { return item.On })
}

// inboxPrefix is how the services write the inbox before a folder of it.
const inboxPrefix = string(model.RootInbox) + "/"

// inboxFolder names a folder of the inbox: "auto/Fog" is "Eingang/auto/Fog".
func inboxFolder(lang i18n.Lang, folder string) string {
	return i18n.T(lang, "nav.inbox") + "/" + withoutInbox(folder)
}

func withoutInbox(folder string) string { return strings.TrimPrefix(folder, inboxPrefix) }

// placeName writes a model.Place without its technical name: what lies in the
// library by its path alone.
//
//	library:Ann/Fog -> Ann/Fog, inbox:auto/fog -> Eingang/auto/fog
func placeName(lang i18n.Lang, place string) string {
	root, rel, ok := strings.Cut(place, ":")
	if !ok {
		return place
	}
	if root == string(model.RootLibrary) && rel != "" {
		return rel
	}
	return strings.TrimSuffix(i18n.T(lang, "place."+root)+"/"+rel, "/")
}

// move is a path before and after. Same is what the new one keeps of the old
// from its start, New what the page marks.
type move struct {
	From, Same, New string
}

// moved compares two places folder by folder; without from all is new. A
// folder stays the same however its umlauts are written.
//
//	Ann/Fog/1.flac, Ann/[1994] Fog/1.flac -> Same "Ann/", New "[1994] Fog/1.flac"
func moved(lang i18n.Lang, from, to string) move {
	out := move{New: placeName(lang, to)}
	if from == "" {
		return out
	}
	out.From = placeName(lang, from)
	for _, part := range strings.SplitAfter(out.From, "/") {
		next, rest, deeper := strings.Cut(out.New, "/")
		if !strings.HasSuffix(part, "/") || !deeper || !model.SameFolder(part, next+"/") {
			break
		}
		out.Same += next + "/"
		out.New = rest
	}
	return out
}
