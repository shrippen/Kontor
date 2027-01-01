package model

// The path rules as the builder of the page "Pfadregeln" shows them: each
// folder of a rule is a line of blocks.
//
//	'$albumartist/%if{$year,[$year] }$album/$title'
//	 └ line 1 ─┘  └── line 2: field(year) field(album) ┘ └ file ┘

// PathWords says which fields a rule may name.
type PathWords string

const (
	MusicWords PathWords = "music"
	BookWords  PathWords = "books"
)

// BlockKind is what a block of a path is.
type BlockKind string

const (
	BlockField  BlockKind = "field"  // $album, maybe wrapped
	BlockText   BlockKind = "text"   // fixed text
	BlockUnique BlockKind = "unique" // %aunique{…}
	BlockRaw    BlockKind = "raw"    // any other expression, word for word
)

// BlockCase is how a field block writes its value.
type BlockCase string

const (
	CaseAsIs  BlockCase = ""
	CaseTitle BlockCase = "title"
	CaseUpper BlockCase = "upper"
	CaseLower BlockCase = "lower"
	CaseLeft  BlockCase = "left" // the first Count characters
)

// BlockBrackets says whether an %aunique block has brackets.
type BlockBrackets string

const (
	BracketsDefault BlockBrackets = ""     // the third argument, else "[]"
	BracketsNone    BlockBrackets = "none" // an empty third argument
)

// CondKnown is the Cond of a block shown only if its field is known,
// %if{$year,…}. Any other Cond is a literal condition, which is always true.
const CondKnown = "$"

// PathBlock is one part of a line. Raw is the source it came from and stays
// as long as the other values do.
type PathBlock struct {
	Kind   BlockKind `json:"kind"`
	Raw    string    `json:"raw,omitempty"`
	Field  string    `json:"field,omitempty"`
	Case   BlockCase `json:"case,omitempty"`
	Count  string    `json:"count,omitempty"` // of CaseLeft
	Cond   string    `json:"cond,omitempty"`
	Before string    `json:"before,omitempty"` // inside the condition, before the field
	After  string    `json:"after,omitempty"`
	Text   string    `json:"text,omitempty"` // of BlockText, without escapes
	Args   []string  `json:"args,omitempty"` // of BlockUnique, as written

	Brackets BlockBrackets `json:"brackets,omitempty"` // of BlockUnique
}

// PathCondition is one line of "when": the field must contain Has.
type PathCondition struct {
	Field string `json:"field"`
	Has   string `json:"has"`
}

// RuleBlocks is one rule. With Levels the path is made of them, else it is
// Path. From is its place in the text it came from, -1 for a new one.
type RuleBlocks struct {
	From   int             `json:"from"`
	When   []PathCondition `json:"when,omitempty"`
	Path   string          `json:"path"`
	Levels [][]PathBlock   `json:"levels,omitempty"`
}
