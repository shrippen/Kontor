package repos

import (
	"encoding/json"

	"kontor/internal/model"
)

// joinsText is how Change.Joins is stored: a JSON list, "" for none.
func joinsText(joins []string) (string, error) {
	if len(joins) == 0 {
		return "", nil
	}
	text, err := json.Marshal(joins)
	return string(text), err
}

// doubtsText is how Change.Doubts is stored: a JSON list, "" for none.
func doubtsText(doubts []model.Doubt) (string, error) {
	if len(doubts) == 0 {
		return "", nil
	}
	text, err := json.Marshal(doubts)
	return string(text), err
}

// sparedText is how Change.Proposed and Spared are stored.
func sparedText(change model.Change) (string, error) {
	if !change.Proposed {
		return "", nil
	}
	text, err := json.Marshal(append([]string{}, change.Spared...))
	return string(text), err
}
