package httpui

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

type fakeImages struct {
	mu    sync.Mutex
	saved []terminal.Image
	err   error
}

func (f *fakeImages) Save(img terminal.Image) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.saved = append(f.saved, img)
	return "/tmp/images/image-1." + img.Ext(), nil
}

// imageHandler : un serveur avec terminal et dépôt d'images, dont la porte pose l'authentification a.
func imageHandler(t *testing.T, images terminal.ImageStore, a termAuth) http.Handler {
	t.Helper()
	protect := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(withTermAuth(r.Context(), a)))
		})
	}
	return New(t.Context(), Deps{
		Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Protect: protect,
		Terminal: &TerminalConfig{Spawner: &recordingSpawner{}, Images: images},
	})
}

const pngBytes = "\x89PNG\r\n\x1a\nreste"

func postImage(t *testing.T, h http.Handler, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/terminal/images", bytes.NewReader(body))
	req.Header.Set("Origin", "http://"+req.Host)
	req.Header.Set("Content-Type", "image/png")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTerminalImageIsSavedAndItsPathReturned(t *testing.T) {
	t.Parallel()
	images := &fakeImages{}
	w := postImage(t, imageHandler(t, images, localBasic()), []byte(pngBytes))
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var got struct{ Path string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Path != "/tmp/images/image-1.png" {
		t.Fatalf("%s %v", w.Body.String(), err)
	}
	if len(images.saved) != 1 || string(images.saved[0].Data()) != pngBytes {
		t.Fatalf("%v", images.saved)
	}
}

func TestTerminalImageRefusals(t *testing.T) {
	t.Parallel()
	now := time.Now()
	tests := []struct {
		name   string
		auth   termAuth
		body   []byte
		code   int
		substr string
	}{
		{"connexion trop ancienne", oidcAuth(now, 13*time.Hour), []byte(pngBytes), http.StatusForbidden, `"reauth":true`},
		{"pas une image", localBasic(), []byte("<svg/>"), http.StatusUnsupportedMediaType, "pas une image"},
		{"vide", localBasic(), nil, http.StatusUnsupportedMediaType, "pas une image"},
		{"trop grande", localBasic(), append([]byte(pngBytes), make([]byte, terminal.MaxImageSize)...), http.StatusRequestEntityTooLarge, "Mio"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			images := &fakeImages{}
			w := postImage(t, imageHandler(t, images, c.auth), c.body)
			if w.Code != c.code || !strings.Contains(w.Body.String(), c.substr) || len(images.saved) != 0 {
				t.Fatalf("%d %s, %d images déposées", w.Code, w.Body.String(), len(images.saved))
			}
		})
	}
}

func TestTerminalImageStoreFailureIs500(t *testing.T) {
	t.Parallel()
	w := postImage(t, imageHandler(t, &fakeImages{err: errors.New("disque plein")}, localBasic()), []byte(pngBytes))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "disque plein") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestTerminalImageRouteAbsentWithoutStoreOrTerminal(t *testing.T) {
	t.Parallel()
	for name, cfg := range map[string]*TerminalConfig{"sans terminal": nil, "sans dépôt": {Spawner: &recordingSpawner{}}} {
		h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Terminal: cfg})
		if w := postImage(t, h, []byte(pngBytes)); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s : %d", name, w.Code)
		}
	}
}

func TestTerminalImageWithoutOriginIsRefused(t *testing.T) {
	t.Parallel()
	images := &fakeImages{}
	req := httptest.NewRequest(http.MethodPost, "/api/terminal/images", bytes.NewReader([]byte(pngBytes)))
	req.Header.Set("Content-Type", "image/png")
	rec := httptest.NewRecorder()
	imageHandler(t, images, localBasic()).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || len(images.saved) != 0 {
		t.Fatalf("%d %s, %d images déposées", rec.Code, rec.Body.String(), len(images.saved))
	}
}
