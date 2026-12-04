package sqlitestore

import (
	"context"
	"database/sql"
	"time"
)

// poller sonde PRAGMA data_version sur une connexion qu'il garde pour lui : la valeur est propre à
// la connexion et change quand une autre connexion, du pool ou d'un autre processus, valide une
// écriture.
type poller struct {
	conn *sql.Conn
	last int64
}

func newPoller(ctx context.Context, db *sql.DB) (*poller, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	p := &poller{conn: conn}
	if p.last, err = p.version(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return p, nil
}

func (p *poller) version(ctx context.Context) (int64, error) {
	var v int64
	err := p.conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&v)
	return v, err
}

// changed dit si une écriture a été validée depuis l'appel précédent.
func (p *poller) changed(ctx context.Context) (bool, error) {
	v, err := p.version(ctx)
	if err != nil {
		return false, err
	}
	c := v != p.last
	p.last = v
	return c, nil
}

func (p *poller) close() error { return p.conn.Close() }

// Watch appelle changed après chaque écriture validée, vue à la sonde suivante (toutes les
// interval). Il rend nil quand ctx se termine.
func (s *Store) Watch(ctx context.Context, interval time.Duration, changed func()) error {
	p, err := newPoller(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = p.close() }()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		c, err := p.changed(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if c {
			changed()
		}
	}
}
