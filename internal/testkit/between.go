package testkit

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"sync"
	"testing"
)

// Between opens the database of d anew, where then runs once, as soon as the
// first query with this text is through: what another does between two reads
// of one page.
func Between(t testing.TB, d *sql.DB, query string, then func()) *sql.DB {
	t.Helper()
	return BetweenWhen(t, d, query, func() bool { return true }, then)
}

// BetweenWhen is Between, where then runs after the first such query for which
// when says so: not one of the setup, or only the second of a page.
func BetweenWhen(t testing.TB, d *sql.DB, query string, when func() bool, then func()) *sql.DB {
	t.Helper()
	var seq int
	var name, path string
	if err := d.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	once := sync.OnceFunc(then)
	due := func() {
		if when() {
			once()
		}
	}
	out := sql.OpenDB(&between{driver: d.Driver(), path: path, query: query, then: due})
	t.Cleanup(func() { out.Close() })
	return out
}

type between struct {
	driver      driver.Driver
	path, query string
	then        func()
}

func (b *between) Driver() driver.Driver { return b.driver }

// Connect hides all a connection can do but to prepare, so that every query
// goes through Prepare.
func (b *between) Connect(context.Context) (driver.Conn, error) {
	conn, err := b.driver.Open(b.path)
	return betweenConn{Conn: conn, between: b}, err
}

type betweenConn struct {
	driver.Conn
	between *between
}

// statement is what database/sql asks of a prepared query.
type statement interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
}

func (c betweenConn) Prepare(query string) (driver.Stmt, error) {
	prepared, err := c.Conn.Prepare(query)
	if err != nil || !strings.Contains(query, c.between.query) {
		return prepared, err
	}
	return betweenStmt{statement: prepared.(statement), then: c.between.then}, nil
}

type betweenStmt struct {
	statement
	then func()
}

// Close comes once the rows are read.
func (s betweenStmt) Close() error {
	err := s.statement.Close()
	s.then()
	return err
}
