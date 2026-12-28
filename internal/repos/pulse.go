package repos

import (
	"context"
	"database/sql"
	"sync"
)

// Pulse tells whether anything was written to kontor.db, by this program or
// another one (kontor scan beside the server). Asking costs some microseconds.
type Pulse struct {
	db *sql.DB

	mu     sync.Mutex
	conn   *sql.Conn // its own: SQLite counts the writes of the others for each
	opened int64     // how many conn has been, as each counts from its own start
}

// NewPulse returns the pulse of d.
func NewPulse(d *sql.DB) *Pulse { return &Pulse{db: d} }

// versionBits are the bits of data_version in a beat; above them is which
// connection counted it, so a new one never repeats an old beat.
const versionBits = 32

// Beat is a number that is another one after each write.
func (p *Pulse) Beat() (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == nil {
		conn, err := p.db.Conn(context.Background())
		if err != nil {
			return 0, err
		}
		p.conn = conn
		p.opened++
	}

	var version uint32
	err := p.conn.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&version)
	if err != nil {
		p.conn.Close()
		p.conn = nil
	}
	return p.opened<<versionBits | int64(version), err
}

// Close gives the connection back, so that closing the database tidies up.
func (p *Pulse) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == nil {
		return nil
	}
	err := p.conn.Close()
	p.conn = nil
	return err
}
