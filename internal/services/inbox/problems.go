package inbox

import "kontor/internal/model"

// The problems the page says in the owner's language, by their keys of the
// texts; any other is shown as it is stored.
var problemKeys = map[model.ProblemKind]string{
	model.ProblemLeft:     "inbox.left.there",
	model.ProblemLeftOut:  "inbox.left.out",
	model.ProblemLeftJoin: "inbox.left.join",
	model.ProblemNamesake: "inbox.namesake",
}

// ProblemKey is the text of the folder's problem, "" for one without.
func (r Result) ProblemKey() string { return problemKeys[r.Problem.Kind] }
