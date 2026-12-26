package books

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

// numbered is one original and one book as long as it, to tell by their numbers
// whether it is sure.
type numbered struct {
	titles []string // of the files of the original
	entry  string   // its name, "q" if it has none
	book   string   // the title of the book
	folder string   // of the book under its author, "Fog" if none
	volume string   // its place in the series
	asin   bool     // both have the same one, else authors and title prove it
	sure   bool
}

func (c numbered) judge() Match {
	var lengths []time.Duration
	for i := range c.titles {
		lengths = append(lengths, fogParts[i%len(fogParts)])
	}
	original := sounding("q", model.BookSaid{}, lengths...)
	if c.entry != "" {
		original.Name = c.entry
	}
	book := m4bBook("Ann Lee/Fog", 0).titled(c.book)
	if c.folder != "" {
		book.card.Folder = "Ann Lee/" + c.folder
	}
	if c.volume != "" {
		book.card.Series = []model.BookSeries{{Name: "Water", Part: c.volume}}
	}
	for i, title := range c.titles {
		said := model.BookSaid{Title: title, Authors: []string{"Ann Lee"}}
		if c.asin {
			said.ASIN, book.card.ASIN = asinFog, asinFog
		}
		original.Files[i].Said = said
		book.card.Length += lengths[i]
	}
	return match([]model.Original{original}, []shelved{book}, allRead)[0]
}

// set are the titles of the discs 1 to 3 of a book.
func set(format string) []string {
	return []string{fmt.Sprintf(format, 1), fmt.Sprintf(format, 2), fmt.Sprintf(format, 3)}
}

// ripped are the titles of the tracks of discs, so many on each.
func ripped(format string, tracks ...int) (out []string) {
	for disc, n := range tracks {
		out = append(out, slices.Repeat([]string{fmt.Sprintf(format, disc+1)}, n)...)
	}
	return out
}

func both(title string) []string { return []string{title, title} }

var numberCases = map[string]numbered{
	// A second number behind the first, in brackets or after a comma.
	"a disc of a volume":    {titles: both("Saga Band 1 (CD 2)"), book: "Saga Band 1"},
	"a disc of an episode":  {titles: both("Saga Folge 7, CD 2"), book: "Saga Folge 7"},
	"the entry has a disc":  {titles: both("Saga Folge 7"), entry: "Saga Folge 7 (CD 2)", book: "Saga Folge 7"},
	"the entry has a part":  {titles: both("Saga"), entry: "Saga Band 1 (Teil 2)", book: "Saga", folder: "Band 1 - 2021 - Saga"},
	"another part behind":   {titles: both("Saga Band 1 (Teil 2)"), book: "Saga Band 1 (Teil 1)", asin: true},
	"another volume behind": {titles: both("Fog Teil 1 (Saga Band 3)"), book: "Fog Teil 1 (Saga Band 2)", asin: true},

	// Whole sets of discs, whatever else the title says.
	"the discs of an episode":  {titles: set("Saga Folge 7 - CD %d"), book: "Saga Folge 7", sure: true},
	"the discs of a volume":    {titles: set("Saga Band 2 (CD %d)"), book: "Saga Band 2", sure: true},
	"a Buch in the title":      {titles: set("Das Buch der Toten (CD %d)"), book: "Das Buch der Toten", sure: true},
	"a Book in the title":      {titles: set("The Book of Fog (CD %d)"), book: "The Book of Fog", sure: true},
	"the discs, with a total":  {titles: set("Fog (CD %d of 3)"), book: "Fog", sure: true},
	"the discs of more":        {titles: set("Fog (CD %d of 4)"), book: "Fog"},
	"the discs of another":     {titles: set("Saga Band 2 (CD %d)"), book: "Saga Band 1", asin: true},
	"a number before the disc": {titles: []string{"CD 7 - Fog (CD 1)", "CD 7 - Fog (CD 2)"}, book: "Fog", asin: true},

	// A usual rip: many files to a disc.
	"a rip":                  {titles: ripped("Fog (CD %d)", 12, 11, 9), book: "Fog", sure: true},
	"a rip of a volume":      {titles: ripped("Saga Band 2 (CD %d of 2)", 3, 2), book: "Saga Band 2", sure: true},
	"a rip, one file plain":  {titles: append(ripped("Fog (CD %d)", 3, 3), "Fog"), book: "Fog", asin: true},
	"a rip with a gap":       {titles: []string{"Fog (CD 1)", "Fog (CD 1)", "Fog (CD 3)", "Fog (CD 3)"}, book: "Fog", asin: true},
	"a rip without disc one": {titles: []string{"Fog (CD 2)", "Fog (CD 2)", "Fog (CD 3)"}, book: "Fog", asin: true},
	"a rip of one disc":      {titles: ripped("Fog (CD %d)", 5), book: "Fog", asin: true},

	// Ordinals are numbers too.
	"an ordinal":           {titles: both("Fog, Zweiter Teil"), book: "Fog", asin: true},
	"an ordinal, English":  {titles: both("Fog, the Second Part"), book: "Fog, the First Part", asin: true},
	"the same ordinal":     {titles: both("Fog, Zweiter Teil"), book: "Fog, Teil 2", asin: true, sure: true},
	"an ordinal in digits": {titles: both("Fog, 2nd Part"), book: "Fog", asin: true},

	// A disc or a part is explained by the title of the book only, not by its
	// place in the series or its folder.
	"disc one, volume one":   {titles: both("Fog (CD 1)"), book: "Fog", folder: "Band 1 - 2021 - Fog"},
	"disc two, volume two":   {titles: both("Fog (CD 2)"), book: "Fog", folder: "Band 2 - 2021 - Fog"},
	"disc one, volume two":   {titles: both("Fog (CD 1)"), book: "Fog", folder: "Band 2 - 2021 - Fog"},
	"disc one of volume one": {titles: both("Saga Band 1 (CD 1)"), book: "Saga Band 1", folder: "Band 1 - 2021 - Saga Band 1"},
	"disc one, in series":    {titles: both("Saga Band 1 (CD 1)"), book: "Saga Band 1", volume: "1"},
	"a disc in the entry":    {titles: both("Saga Folge 1"), entry: "Saga Folge 1 (CD 1)", book: "Saga Folge 1", volume: "1"},
	"a disc within":          {titles: both("Fog - CD 1 - Ice"), asin: true, book: "Fog - Ice 1", folder: "Band 1 - 2021 - Fog"},
	"a disc, not a part":     {titles: both("Fog (CD 1)"), asin: true, book: "Fog, Teil 1"},
	"a part, volume one":     {titles: both("Fog Teil 1"), asin: true, book: "Fog", folder: "Band 1 - 2021 - Fog"},
	"the disc of the title":  {titles: both("Fog (CD1)"), book: "Fog (CD 1)", sure: true},

	// Written together.
	"glued discs":        {titles: []string{"Fog CD1", "Fog CD2"}, book: "Fog", sure: true},
	"glued, in brackets": {titles: []string{"Fog (CD1)", "Fog (CD2)"}, book: "Fog", sure: true},

	// What is no set.
	"a disc zero":            {titles: []string{"Fog (CD 0)", "Fog (CD 2)"}, book: "Fog", asin: true},
	"discs of unlike titles": {titles: []string{"Fog (CD 1)", "Fog (CD 2, Whole)"}, book: "Fog", asin: true},
	"once of twice":          {titles: both("Saga 1"), book: "Saga 1, Teil 1", asin: true},

	"the seventh":      {titles: both("Fog, Siebenter Teil"), book: "Fog", asin: true},
	"the seventh, too": {titles: both("Fog, Siebente Folge"), book: "Fog, Folge 7", asin: true, sure: true},

	// Whatever stands beside a number that only the series or the folder of the
	// book explains must be known.
	"CD #1":              {titles: both("Fog"), entry: "Fog (CD #1)", book: "Fog", folder: "Band 1 - 2021 - Fog"},
	"CD Nr. 1":           {titles: both("Fog"), entry: "Fog (CD Nr. 1)", book: "Fog", folder: "Band 1 - 2021 - Fog"},
	"1. Audio-CD":        {titles: both("Fog"), entry: "Fog (1. Audio-CD)", book: "Fog", folder: "Band 1 - 2021 - Fog"},
	"a no-break space":   {titles: both("Fog (CD\u00a01)"), book: "Fog", folder: "Band 1 - 2021 - Fog"},
	"a part, decomposed": {titles: both("Fog"), entry: "Fog, Fu\u0308nfter Teil", book: "Fog", folder: "Band 5 - 2021 - Fog"},
	"CD: 1":              {titles: both("Fog (CD: 1)"), book: "Fog", volume: "1", asin: true},
	"CD (1)":             {titles: both("Fog CD (1)"), book: "Fog", volume: "1", asin: true},
	"CD – 1":             {titles: both("Fog (CD – 1)"), book: "Fog", volume: "1", asin: true},
	"Disc No. 1":         {titles: both("Fog (Disc No. 1)"), book: "Fog", volume: "1", asin: true},
	"AudioCD 1":          {titles: both("Fog (AudioCD 1)"), book: "Fog", volume: "1", asin: true},
	"1. CD":              {titles: both("Fog, 1. CD"), book: "Fog", folder: "Band 1 - 2021 - Fog", asin: true},
	"a cassette":         {titles: both("Fog, Kassette 1"), book: "Fog", folder: "Band 1 - 2021 - Fog", asin: true},
	"an MC":              {titles: both("Fog MC 1"), book: "Fog", folder: "Band 1 - 2021 - Fog", asin: true},
	"a side":             {titles: both("Fog, Seite 1"), book: "Fog", folder: "Band 1 - 2021 - Fog", asin: true},
	"a half":             {titles: both("Fog (1. Hälfte)"), book: "Fog", folder: "Band 1 - 2021 - Fog", asin: true},
	"a part by its word": {titles: both("Fog Teil 2"), book: "Der letzte Teil", volume: "2", asin: true},
	"a disc, a number":   {titles: both("Fog (CD 1)"), book: "Fog 1", asin: true},
	"an audio disc":      {titles: both("Fog, 1. Audio-CD"), book: "Fog 1", asin: true},
	"a volume by number": {titles: both("Fog Nr. 3"), book: "Fog", volume: "3", asin: true, sure: true},
	"a series beside":    {titles: both("Water 3"), book: "Fog", volume: "3", asin: true, sure: true},
	"an author beside":   {titles: both("Ann Lee 3"), book: "Fog", volume: "3", asin: true, sure: true},
	"unabridged":         {titles: both("Fog 3 (ungekürzt)"), book: "Fog", volume: "3", asin: true, sure: true},

	"a Disk":               {titles: both("Fog Disk 1"), book: "Fog", volume: "1", asin: true},
	"a disc by its word":   {titles: both("Fog (CD 2)"), book: "Die neue CD", volume: "2", asin: true},
	"the discs, in German": {titles: set("Fog (CD %d von 3)"), book: "Fog", sure: true},
	"the discs, a slash":   {titles: set("Fog (CD %d/3)"), book: "Fog", sure: true},

	"a set of Disks":          {titles: set("Fog Disk %d"), book: "Fog", sure: true},
	"a disc, audio behind":    {titles: both("Fog (CD Audio 1)"), book: "Fog 1", asin: true},
	"a pt by its word":        {titles: both("Fog Pt 2"), book: "Der Pt", volume: "2", asin: true},
	"a number beside":         {titles: both("Fog"), entry: "Band 3 - 2021 - Fog", book: "Fog", folder: "Band 3 - 2021 - Fog", sure: true},
	"once in title and place": {titles: both("Saga 1, Teil 1"), book: "Saga 1", volume: "1", asin: true},

	// The title names the number, whatever stands beside it.
	"a number, then a part": {titles: both("Saga 3 - Teil 1"), book: "Saga 3: Teil 1", asin: true, sure: true},
	"an episode and a part": {titles: both("Saga Folge 3 - Teil 1"), book: "Saga Folge 3, Teil 1", asin: true, sure: true},
	"a volume and a part":   {titles: both("Saga Band 3 Teil 1"), book: "Saga Band 3 (Teil 1)", asin: true, sure: true},
	"a part as a number":    {titles: both("Fog Teil 2"), book: "Fog 2", asin: true, sure: true},
	"a part as a word":      {titles: both("Fog, Part Two"), book: "Fog 2", asin: true, sure: true},
	"a part as an episode":  {titles: both("Fog Teil 2"), book: "Fog Folge 2", asin: true, sure: true},

	// A number within a name, wherever it stands.
	"a folder within":          {titles: both("Saga Folge 1"), entry: "Saga - Folge 2 - Ice", book: "Saga Folge 1", asin: true},
	"a folder within, by name": {titles: both("Saga"), entry: "Saga - Folge 2 - Ice", book: "Saga", folder: "Band 1 - 2021 - Saga"},

	// Numbers that are the name, on both sides.
	"a year as title":   {titles: both("1984"), entry: "1984", book: "1984", sure: true},
	"a number in title": {titles: both("Fahrenheit 451"), book: "Fahrenheit 451", sure: true},
	"a number in words": {titles: both("Zwei auf Reisen"), entry: "Zwei auf Reisen", book: "Zwei auf Reisen", sure: true},

	// What no number of the book explains.
	"a bit rate":              {titles: both("Fog"), entry: "Fog 128kbps", book: "Fog"},
	"another year":            {titles: both("Fog"), entry: "Fog (2001)", book: "Fog", folder: "2021 - Fog"},
	"the year of the folder":  {titles: both("Fog"), entry: "2021 - Fog", book: "Fog", folder: "2021 - Fog", sure: true},
	"a number of the book":    {titles: both("Saga"), book: "Saga 2", asin: true},
	"the place in the series": {titles: both("Saga 3"), book: "Saga", volume: "3", asin: true, sure: true},
	"another place":           {titles: both("Saga 2"), book: "Saga", volume: "3", asin: true},
	"a letter":                {titles: both("Saga 7b"), book: "Saga 7", asin: true},
	"the same letter":         {titles: both("Saga 07b"), book: "Saga 7b", asin: true, sure: true},
	"once, not twice":         {titles: both("Saga 1, Teil 1"), book: "Saga 1", asin: true},
	"numbers turned":          {titles: both("Fog Teil 1, Band 3"), book: "Fog Teil 3, Band 1", asin: true},
	"words in German":         {titles: both("Fog, Teil Zwei"), book: "Fog, Teil Eins", asin: true},
	"roman and digits":        {titles: both("Fog, Teil II"), book: "Fog, Teil 02", asin: true, sure: true},
}

func TestMatchNumberRule(t *testing.T) {
	for name, c := range numberCases {
		got := c.judge()
		if (got.Kind == MatchSure) != c.sure || !c.sure && got.Why != WhyConflict {
			t.Errorf("%s: %s %s", name, got.Kind, got.Why)
		}
	}
}

// The discs of a rip may lie in folders of their own.
func TestMatchDiscFolders(t *testing.T) {
	book := m4bBook("Ann Lee/Fog", fogLength).titled("Fog").asin(asinFog)
	one := sounding("q", model.BookSaid{}, fogParts[0], fogParts[1]/2, fogParts[1]/2, fogParts[2])
	for i, name := range []string{"CD1/01.mp3", "CD2/01.mp3", "CD2/02.mp3", "CD3/01.mp3"} {
		disc := name[2:3]
		one.Files[i].Name = "q/" + name
		one.Files[i].Said = model.BookSaid{Title: "Fog (CD " + disc + ")", Authors: []string{"Ann Lee"}, ASIN: asinFog}
	}
	if got := match([]model.Original{one}, []shelved{book}, allRead)[0]; got.Kind != MatchSure {
		t.Errorf("%s %s", got.Kind, got.Why)
	}
}

// Discs of different names are no set: each keeps its number.
func TestOriginalDiscs(t *testing.T) {
	for want, titles := range map[string][]string{
		"fog|fog":           {"Fog (CD 1)", "Fog (CD 2)"},
		"fog cd 1|sea cd 2": {"Fog (CD 1)", "Sea (CD 2)"},
	} {
		var said []model.BookSaid
		for _, title := range titles {
			said = append(said, model.BookSaid{Title: title})
		}
		var got []string
		for _, words := range withoutDiscs(said) {
			got = append(got, strings.Join(words, " "))
		}
		if joined := strings.Join(got, "|"); joined != want {
			t.Errorf("%q: %q, want %q", titles, joined, want)
		}
	}
}
