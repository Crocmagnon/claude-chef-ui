package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Lazy est la base vue par le serveur : il l'ouvre (OpenExisting) à la demande et tant qu'il n'y
// parvient pas, rend l'erreur qui dit quoi faire. Il suit le fichier : une base supprimée,
// remplacée ou migrée est rouverte, sans redémarrer le serveur.
type Lazy struct {
	path     string
	interval time.Duration

	// mu protège tout ce qui suit : Read et Purge tournent pendant que Watch ferme et rouvre.
	mu sync.Mutex
	s  *Store
	p  *poller
	fi os.FileInfo // le fichier ouvert, comparé à chaque sonde
	// changes compte les changements vus (ouverture, écriture, fermeture) : chaque Watch compare
	// au compte qu'il a déjà signalé, si bien qu'un changement vu par la sonde d'un abonné réveille
	// aussi les autres.
	changes uint64
	lastErr string
}

func NewLazy(path string, interval time.Duration) *Lazy {
	return &Lazy{path: path, interval: interval}
}

func (l *Lazy) Read(ctx context.Context) (board.Snapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.openLocked(ctx); err != nil {
		return board.Snapshot{}, fmt.Errorf("%w : %w", board.ErrUnavailable, err)
	}
	snap, err := l.s.Read(ctx)
	if isBusy(err) {
		return snap, fmt.Errorf("%w : %w", board.ErrUnavailable, err)
	}
	return snap, err
}

func (l *Lazy) Purge(ctx context.Context, before time.Time) (board.PurgeCounts, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.openLocked(ctx); err != nil {
		return board.PurgeCounts{}, err
	}
	return l.s.Purge(ctx, before)
}

// Update écrit dans la base du chemin, ouverte au besoin ; une base qui ne s'ouvre pas rend
// board.ErrUnavailable avec la raison. Un fichier remplacé depuis l'ouverture est rouvert
// d'abord : sans quoi l'écriture irait dans le fichier supprimé, perdue sans erreur.
func (l *Lazy) Update(ctx context.Context, fn func(board.Tx) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.s != nil {
		if fi, err := os.Stat(l.path); err != nil || !os.SameFile(fi, l.fi) {
			slog.Warn("base supprimée ou remplacée avant une écriture : rouverte", "path", l.path)
			l.closeLocked()
		}
	}
	if err := l.openLocked(ctx); err != nil {
		return fmt.Errorf("%w : %w", board.ErrUnavailable, err)
	}
	// La version est relue dans la transaction : une CLI plus récente qui a migré en place (même
	// inode) depuis la dernière sonde verrait sinon ses nouvelles colonnes effacées par un
	// INSERT OR REPLACE.
	errVersion := errors.New("version de la base changée")
	err := l.s.inTx(ctx, func(t *sql.Tx) error {
		v, err := readVersion(ctx, t)
		if err != nil {
			return err
		}
		if v > schemaVersion {
			return fmt.Errorf("%w : %w : version %d, ce binaire connaît %d", errVersion, board.ErrSchemaTooNew, v, schemaVersion)
		}
		if v != schemaVersion {
			return fmt.Errorf("%w : version %d, ce binaire connaît %d", errVersion, v, schemaVersion)
		}
		return fn(txn{ctx, t})
	})
	if errors.Is(err, errVersion) {
		slog.Warn("version de la base changée avant une écriture : fermée, écriture refusée", "path", l.path, "err", err)
		l.closeLocked()
		return fmt.Errorf("%w : %w", board.ErrUnavailable, err)
	}
	return err
}

// Watch sonde la base toutes les interval et appelle changed quand le tableau a pu changer : une
// écriture validée, la base qui s'ouvre enfin, ou le fichier supprimé ou remplacé (le Read
// suivant rend alors l'erreur ou la nouvelle base). Chaque appel de Watch est réveillé par chaque
// changement, quel que soit l'abonné dont la sonde l'a vu. Il rend nil quand ctx se termine.
func (l *Lazy) Watch(ctx context.Context, changed func()) error {
	t := time.NewTicker(l.interval)
	defer t.Stop()
	// seen part de 0 : le premier tick signale tout changement antérieur, dont une base ouverte
	// par Read.
	var seen uint64
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		// changed est appelé hors du verrou : il peut lui-même appeler Read.
		if n := l.tick(ctx); n != seen {
			seen = n
			changed()
		}
	}
}

// tick sonde la base et rend le compte des changements vus.
func (l *Lazy) tick(ctx context.Context) uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.probeLocked(ctx)
	return l.changes
}

func (l *Lazy) probeLocked(ctx context.Context) {
	if l.s == nil {
		// openLocked compte l'ouverture.
		_ = l.openLocked(ctx)
		return
	}
	if fi, err := os.Stat(l.path); err != nil || !os.SameFile(fi, l.fi) {
		slog.Warn("base supprimée ou remplacée : fermée, rouverte à la prochaine sonde", "path", l.path)
		l.closeLocked()
		l.changes++
		return
	}
	c, err := l.p.changed(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("sonde de la base en échec : fermée, rouverte à la prochaine sonde", "path", l.path, "err", err)
			l.closeLocked()
			l.changes++
		}
		return
	}
	if !c {
		return
	}
	l.changes++
	// Une CLI plus récente migre en place (même inode) : la réouverture donne le bon message.
	if v, err := readVersion(ctx, l.p.conn); err != nil || v != schemaVersion {
		slog.Warn("version de la base changée : fermée, rouverte à la prochaine sonde",
			"path", l.path, "version", v, "err", err)
		l.closeLocked()
	}
}

// openLocked ouvre la base si elle ne l'est pas. Une erreur n'est journalisée que lorsqu'elle
// change : Watch retente à chaque sonde.
func (l *Lazy) openLocked(ctx context.Context) error {
	if l.s != nil {
		return nil
	}
	// À l'arrêt, une sonde tirée avec la fin de ctx ou un dernier Read ne rouvre pas la base que
	// Close ferme, et ne journalise pas l'annulation.
	if err := ctx.Err(); err != nil {
		return err
	}
	err := l.tryOpen(ctx)
	if err != nil {
		// Une annulation pendant l'ouverture (requête de la page interrompue) ne dit rien de la base.
		if ctx.Err() != nil {
			return err
		}
		if msg := err.Error(); msg != l.lastErr {
			slog.Warn("base illisible", "path", l.path, "err", err)
			l.lastErr = msg
		}
		return err
	}
	slog.Info("base ouverte", "path", l.path)
	l.lastErr = ""
	l.changes++
	return nil
}

func (l *Lazy) tryOpen(ctx context.Context) error {
	// Le Stat précède l'ouverture : un fichier remplacé entre les deux est vu à la sonde suivante.
	fi, statErr := os.Stat(l.path)
	s, err := OpenExisting(ctx, l.path)
	if err != nil {
		return err
	}
	if statErr != nil {
		_ = s.Close()
		return statErr
	}
	p, err := newPoller(ctx, s.db)
	if err != nil {
		_ = s.Close()
		return err
	}
	l.s, l.p, l.fi = s, p, fi
	return nil
}

func (l *Lazy) closeLocked() {
	if l.s == nil {
		return
	}
	_ = l.p.close()
	_ = l.s.Close()
	l.s, l.p, l.fi = nil, nil, nil
}

// Close ferme la base ouverte, s'il y en a une.
func (l *Lazy) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeLocked()
	return nil
}
