package db

import (
	"strings"

	"github.com/ncruces/go-sqlite3"
)

// functions adds to a connection what SQLite lacks: its lower() knows ASCII
// only, so "ärger" would not find "Ärger". folded() is that of strings.ToLower.
func functions(c *sqlite3.Conn) error {
	return c.CreateFunction("folded", 1, sqlite3.DETERMINISTIC|sqlite3.INNOCUOUS, func(ctx sqlite3.Context, args ...sqlite3.Value) {
		ctx.ResultText(strings.ToLower(args[0].Text()))
	})
}
