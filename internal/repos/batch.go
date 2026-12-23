package repos

import "database/sql"

// execer runs a statement: a transaction or a batch.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// batch runs the same few statements over and over in one transaction. It
// has each parsed once: for an album of twelve tracks SQLite spent two thirds
// of the time on parsing. The end of the transaction closes the statements.
type batch struct {
	tx    *sql.Tx
	stmts map[string]*sql.Stmt
}

func newBatch(tx *sql.Tx) batch {
	return batch{tx: tx, stmts: map[string]*sql.Stmt{}}
}

func (b batch) Exec(query string, args ...any) (sql.Result, error) {
	stmt := b.stmts[query]
	if stmt == nil {
		var err error
		if stmt, err = b.tx.Prepare(query); err != nil {
			return nil, err
		}
		b.stmts[query] = stmt
	}
	return stmt.Exec(args...)
}
