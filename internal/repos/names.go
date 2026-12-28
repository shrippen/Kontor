package repos

import (
	"encoding/hex"
	"encoding/json"
)

// Many names go into a query as one JSON list. A name need not be UTF-8, which
// JSON would change, so each travels as hex:
//
//	"Ann/Caf\xe9" ─► ["416e6e2f436166e9"] ─► namesAsked ─► "Ann/Caf\xe9"
const namesAsked = "SELECT CAST(unhex(value) AS TEXT) FROM json_each(?)"

// hexNames is what namesAsked takes.
func hexNames(names []string) (string, error) {
	hexed := make([]string, len(names))
	for i, name := range names {
		hexed[i] = hex.EncodeToString([]byte(name))
	}
	list, err := json.Marshal(hexed)
	return string(list), err
}
