package inbox

// The problems the page says in the owner's language, by their keys of the
// texts; any other is shown as it is stored.
var problemKeys = map[string]string{
	leftOutProblem:  "inbox.left.out",
	leftJoinProblem: "inbox.left.join",
	namesakeProblem: "inbox.namesake",
}

// ProblemKey is the text of the folder's problem, "" for one without.
func (r Result) ProblemKey() string { return problemKeys[r.Problem] }
