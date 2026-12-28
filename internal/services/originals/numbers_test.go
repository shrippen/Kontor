package originals

import (
	"cmp"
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
	entry  string   // its name, "Buch" if it has none
	book   string   // the title of the book
	folder string   // of the book under its author, "Fog" if none
	volume string   // its place in the series
	asin   bool     // both have the same one, else authors and title prove it
	sure   bool
	// author is that of the book and its files, "Ann Lee" if none; narrator of the book.
	author, narrator string
}

func (c numbered) judge() Match {
	var lengths []time.Duration
	for i := range c.titles {
		lengths = append(lengths, fogParts[i%len(fogParts)])
	}
	original := sounding("Buch", model.BookSaid{}, lengths...)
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
	author := cmp.Or(c.author, "Ann Lee")
	book.card.Authors = []string{author}
	if c.narrator != "" {
		book.card.Narrators = []string{c.narrator}
	}
	for i, title := range c.titles {
		said := model.BookSaid{Title: title, Authors: []string{author}}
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
	"the same ordinal":     {titles: both("Fog, Zweiter Teil"), book: "Fog, Teil 2", asin: true},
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
	"the seventh, too": {titles: both("Fog, Siebente Folge"), book: "Fog, Folge 7", asin: true},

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

	// Every word must be known, at most as often as the book has it.
	"a Hörbuch-CD":        {titles: both("Fog"), entry: "Fog (1. Hörbuch-CD)", book: "Fog", folder: "Band 1 - 2021 - Fog"},
	"a Hörbuch-CD, one":   {titles: both("Fog"), entry: "Fog (1. Hörbuch-CD)", asin: true, book: "Fog 1", folder: "2021 - Fog 1"},
	"a side too much":     {titles: both("The Dark Side"), entry: "The Dark Side (Side 2)", book: "The Dark Side", folder: "Band 2 - 2021 - The Dark Side"},
	"a half too much":     {titles: both("Die andere Hälfte"), entry: "Die andere Hälfte (1. Hälfte)", book: "Die andere Hälfte", folder: "Band 1 - 2021 - Die andere Hälfte"},
	"a cassette too much": {titles: both("Die Kassette"), entry: "Die Kassette (Kassette 1)", book: "Die Kassette", folder: "Band 1 - 2021 - Die Kassette"},
	"fifth, in ue":        {titles: both("Fog"), entry: "Fog, Fuenfter Teil", book: "Fog", folder: "2021 - Fog"},
	"five, in ue":         {titles: both("Fog"), entry: "Fog Teil Fuenf", book: "Fog", folder: "2021 - Fog"},
	"twelfth, in oe":      {titles: both("Fog"), entry: "Fog, Zwoelfter Teil", book: "Fog", folder: "2021 - Fog"},
	"CDII":                {titles: both("Fog"), entry: "Fog CDII", book: "Fog", folder: "2021 - Fog"},
	"TeilZwei":            {titles: both("Fog"), entry: "Fog TeilZwei", book: "Fog", folder: "2021 - Fog"},
	"side A":              {titles: both("Fog"), entry: "Fog (Seite A)", book: "Fog"},
	"the last part":       {titles: both("Fog"), entry: "Fog, letzter Teil", book: "Fog"},
	"umlauts in ue":       {titles: both("Fuenf Voegel, Maedchen, Strasse"), asin: true, book: "Fünf Vögel, Mädchen, Straße", sure: true},
	"a narrator, series":  {titles: both("Fog"), entry: "Fog - Die Water-Reihe 3", book: "Fog", volume: "3", asin: true},
	"a series":            {titles: both("Fog"), entry: "Fog - Water Reihe 3", book: "Fog", volume: "3", sure: true},
	"an audio drama":      {titles: both("Fog"), entry: "Fog 3 Hörspiel", book: "Fog", volume: "3", sure: true},
	"Kontor's volume":     {titles: both("Fog"), entry: "Ann Lee - Water 03 - Fog (2021)", book: "Fog", folder: "Band 3 - 2021 - Fog", volume: "3", sure: true},
	"a series in front":   {titles: both("Fog"), entry: "[Water #3] Fog", book: "Fog", volume: "3", sure: true},
	"band words":          {titles: both("Fog"), entry: "Folge Episode Vol Volume Fall Buch Book Bd Nr No 3 Fog", book: "Fog", volume: "3", sure: true},
	"more words":          {titles: both("Fog"), entry: "Fog und and von by series audiobook unabridged ungekürzt Hörbuch", book: "Fog", sure: true},

	// A number the series has only in part.
	"one of three volumes": {titles: both("Saga 1"), book: "Saga", folder: "Band 1-3 - 2021 - Saga", asin: true},
	"all three volumes":    {titles: both("Saga 1-3"), book: "Saga", folder: "Band 1-3 - 2021 - Saga", asin: true, sure: true},
	"half a volume":        {titles: both("Fog Band 5"), book: "Fog", volume: "1.5", asin: true},

	"a letter, known alone": {titles: both("Saga Teil 7b"), book: "Saga 7, Teil B", asin: true},

	// A single letter of a name counts only with all of the name.
	"a side by a letter":     {titles: both("Fog"), entry: "Fog (A)", book: "Fog", author: "A. B. Lee", asin: true},
	"the other side":         {titles: both("Fog"), entry: "Fog (B)", book: "Fog", author: "A. B. Lee", asin: true},
	"a letter of a narrator": {titles: both("Fog"), entry: "Fog (B)", book: "Fog", narrator: "Bo B. Ray"},
	"a letter before a disc": {titles: both("Fog"), entry: "Fog D1", book: "Fog", author: "D. Lee", folder: "Band 1 - 2021 - Fog"},
	"initials as numbers":    {titles: both("Fog"), entry: "V. E. Schwab - Fog", book: "Fog", author: "V. E. Schwab", sure: true},
	"initials behind":        {titles: both("Fog"), entry: "Schwab, V. E. - Fog", book: "Fog", author: "V. E. Schwab", sure: true},
	"initials, no number":    {titles: both("Fog"), entry: "J. E. Schwab - Fog", book: "Fog", author: "J. E. Schwab", sure: true},
	"a longer word of one":   {titles: both("Fog"), entry: "Lee - Fog", book: "Fog", sure: true},
	// Not to be told from the volume, see the limits of the matching.
	"a bare 1, volume one": {titles: both("Fog"), entry: "Fog (1)", book: "Fog", folder: "Band 1 - 2021 - Fog", sure: true},

	// A single letter of the title or the series counts only with all of it.
	"a side of a novel": {titles: both("The Fog: A Novel"), entry: "The Fog (A)", book: "The Fog: A Novel", asin: true},
	"a letter turned":   {titles: both("A Fog"), entry: "Fog A", book: "A Fog", asin: true},
	"a roman letter":    {titles: both("Saga"), entry: "Saga V", book: "Saga", volume: "5", asin: true},
	"a plan B":          {titles: both("Plan B"), entry: "Ann Lee - Plan B", book: "Plan B", sure: true},
	"a robot":           {titles: both("I, Robot"), entry: "I, Robot", book: "I, Robot", sure: true},

	// Names stand in any order, and are told before numbers are read.
	"Le Guin":            {titles: both("Fog"), entry: "Le Guin, Ursula K. - Fog", book: "Fog", author: "Ursula K. Le Guin", sure: true},
	"van Vogt":           {titles: both("Fog"), entry: "van Vogt, A. E. - Fog", book: "Fog", author: "A. E. van Vogt", sure: true},
	"Lee first":          {titles: both("Fog"), entry: "J. K. Lee - Fog", book: "Fog", author: "Lee, J. K.", sure: true},
	"Lee last":           {titles: both("Fog"), entry: "Lee, J. K. - Fog", book: "Fog", author: "J. K. Lee", sure: true},
	"a number, no V":     {titles: both("Fog"), entry: "Lee 05 - Fog", book: "Fog", author: "V. Lee", folder: "Band 3 - 2021 - Fog"},
	"a number, no I":     {titles: both("Fog"), entry: "Fog - Lee - 1", book: "Fog", author: "I. Lee"},
	"a name, not a book": {titles: both("Fog"), entry: "V. Lee - Fog", book: "Fog 5", author: "V. Lee", asin: true},
	"a name of one word": {titles: both("Fog"), entry: "Fog Sechs", book: "Fog", author: "Sechs", asin: true},
	// One sign that fits the book by chance, see the limits of the matching.
	"a side as initial": {titles: both("Fog"), entry: "Fog - Lee (A)", book: "Fog", author: "A. Lee", sure: true},

	// A number in the name of the author.
	"Die drei":     {titles: both("Die drei ??? - Folge 12 - Der Nebel"), book: "Die drei ??? - Folge 12 - Der Nebel", author: "Die drei ???", sure: true},
	"Fünf Freunde": {titles: both("Fünf Freunde im Nebel"), book: "Fünf Freunde im Nebel", author: "Fünf Freunde", sure: true},

	// A letter behind an apostrophe is of its word.
	"Ender's Game":       {titles: both("Ender's Game: Roman"), entry: "Ender's Game", book: "Ender's Game: Roman", asin: true, sure: true},
	"Hitchhiker's Guide": {titles: both("The Hitchhiker’s Guide"), entry: "Hitchhiker’s Guide", book: "The Hitchhiker's Guide", asin: true, sure: true},
	"no apostrophe":      {titles: both("Ender's Game"), entry: "Enders Game", book: "Ender's Game", asin: true, sure: true},
	"L'Etranger":         {titles: both("L'Etranger"), entry: "L'Etranger", book: "L'Etranger", sure: true},
	"O'Brien":            {titles: both("Fog"), entry: "Flann O'Brien - Fog", book: "Fog", author: "Flann O'Brien", sure: true},
	"a letter twice":     {titles: both("Fall A"), entry: "Fall A - Fall A", book: "Fall A", asin: true},

	// Discs.
	"a total without of":  {titles: set("CD %d - 3 Freunde"), book: "Freunde", asin: true},
	"a number after disc": {titles: set("CD %d - Drei Freunde"), book: "Drei Freunde", sure: true},
	"Audio-CDs":           {titles: set("Fog (Audio-CD %d)"), asin: true, book: "Fog", sure: true},
	"discs":               {titles: set("Fog (Disc %d)"), book: "Fog", sure: true},
	"two marks of discs":  {titles: set("CD %d - Fog CD"), book: "Fog", asin: true},

	// A word the title lacks counts, even where it names the number.
	"a number, then a part": {titles: both("Saga 3 - Teil 1"), book: "Saga 3: Teil 1", asin: true, sure: true},
	"an episode and a part": {titles: both("Saga Folge 3 - Teil 1"), book: "Saga Folge 3, Teil 1", asin: true, sure: true},
	"a volume and a part":   {titles: both("Saga Band 3 Teil 1"), book: "Saga Band 3 (Teil 1)", asin: true, sure: true},
	"a part as a number":    {titles: both("Fog Teil 2"), book: "Fog 2", asin: true},
	"a part as a word":      {titles: both("Fog, Part Two"), book: "Fog 2", asin: true},
	"a part as an episode":  {titles: both("Fog Teil 2"), book: "Fog Folge 2", asin: true},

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

// Narrators are words of the book too, each as often as it has them.
func TestMatchKnownWords(t *testing.T) {
	book := m4bBook("Ann Lee/Fog", fogLength-9*time.Minute).titled("Fog").asin(asinFog)
	book.card.Narrators = []string{"Bo Ray"}
	for entry, sure := range map[string]bool{"Fog - Bo Ray": true, "Fog - Ray Ray": false} {
		one := discs("Fog", "Fog")
		one.Name = entry
		if got := match([]model.Original{one}, []shelved{book}, allRead)[0]; (got.Kind == MatchSure) != sure {
			t.Errorf("%s: %s %s", entry, got.Kind, got.Why)
		}
	}
}

// The discs of a rip may lie in folders of their own.
func TestMatchDiscFolders(t *testing.T) {
	book := m4bBook("Ann Lee/Fog", fogLength).titled("Fog").asin(asinFog)
	one := sounding("Buch", model.BookSaid{}, fogParts[0], fogParts[1]/2, fogParts[1]/2, fogParts[2])
	for i, name := range []string{"CD1/01.mp3", "CD2/01.mp3", "CD2/02.mp3", "CD3/01.mp3"} {
		disc := name[2:3]
		one.Files[i].Name = "Buch/" + name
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
