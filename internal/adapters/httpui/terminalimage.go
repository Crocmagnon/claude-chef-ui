package httpui

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

// terminalImage sert POST /api/terminal/images : la page y envoie l'image collée dans le
// terminal (le corps est l'image), le serveur la dépose sur sa machine, celle de claude, et rend
// son chemin, que la page colle dans le terminal. Même exigence que l'ouverture du terminal.
func (s *server) terminalImage(w http.ResponseWriter, r *http.Request) {
	auth, ok := s.requireFreshAuth(w, r)
	if !ok {
		return
	}
	if r.Header.Get("Origin") == "" {
		slog.Warn("image collée refusée : sans en-tête Origin", "user", auth.user, "adresse", clientAddr(r))
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "écriture refusée : origine absente"})
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, terminal.MaxImageSize))
	if err != nil {
		if mbe := (*http.MaxBytesError)(nil); errors.As(err, &mbe) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": terminal.ErrImageTooLarge.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "image incomplète"})
		return
	}
	img, err := terminal.NewImage(data)
	if err != nil {
		slog.Info("image collée refusée", "raison", err, "octets", len(data), "type_annonce", r.Header.Get("Content-Type"), "user", auth.user, "adresse", clientAddr(r))
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"error": err.Error()})
		return
	}
	path, err := s.term.cfg.Images.Save(img)
	if err != nil {
		slog.Warn("image collée : dépôt impossible", "erreur", err, "octets", len(data), "user", auth.user)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "dépôt de l'image impossible sur le serveur"})
		return
	}
	slog.Info("image collée déposée", "chemin", path, "octets", len(data), "user", auth.user, "methode", auth.method, "adresse", clientAddr(r))
	writeJSON(w, http.StatusOK, map[string]any{"path": path})
}
