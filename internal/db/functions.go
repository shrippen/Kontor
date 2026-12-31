package db

import (
	"github.com/ncruces/go-sqlite3"

	"kontor/internal/model"
)

// functions adds to a connection what SQLite lacks: its lower() knows ASCII
// only, so "ärger" would not find "Ärger". folded() is model.Folded.
func functions(c *sqlite3.Conn) error {
	return c.CreateFunction("folded", 1, sqlite3.DETERMINISTIC|sqlite3.INNOCUOUS, func(ctx sqlite3.Context, args ...sqlite3.Value) {
		ctx.ResultText(model.Folded(args[0].Text()))
	})
}
