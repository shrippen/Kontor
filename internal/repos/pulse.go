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

	mu   sync.Mutex
	conn *sql.Conn // its own: SQLite counts the writes of the others for each
}

// NewPulse returns the pulse of d.
func NewPulse(d *sql.DB) *Pulse { return &Pulse{db: d} }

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
	}

	var beat int64
	err := p.conn.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&beat)
	if err != nil {
		p.conn.Close()
		p.conn = nil
	}
	return beat, err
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
