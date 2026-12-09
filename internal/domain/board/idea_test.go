package board_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func ideaService(t *testing.T, project string) (*board.Service, *memStore) {
	t.Helper()
	s, m, _ := newService(t)
	if err := s.AddProject(context.Background(), board.Gabriel, board.Project{ID: board.ID(project), Title: "Projet"}); err != nil {
		t.Fatal(err)
	}
	return s, m
}

func TestAddIdeaIDFromTitle(t *testing.T) {
	t.Parallel()
	s, _ := ideaService(t, "web")
	id, err := s.AddIdea(context.Background(), board.Gabriel, "web", "Élan vers l'été", "le texte")
	if err != nil || id != "web-elan-vers-l-ete" {
		t.Fatalf("AddIdea = %q, %v", id, err)
	}
	snap, err := s.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Items) != 1 || snap.Items[0].ID != id || snap.Items[0].Title != "Élan vers l'été" ||
		snap.Items[0].Text != "le texte" || snap.Items[0].State != board.ItemValidate {
		t.Errorf("carte : %+v", snap.Items)
	}
}

// Deux idées au même titre : la seconde prend le premier suffixe libre, jusqu'à -9.
func TestAddIdeaTakenGetsSuffix(t *testing.T) {
	t.Parallel()
	s, _ := ideaService(t, "web")
	for i, want := range []board.ID{"web-idee", "web-idee-2", "web-idee-3", "web-idee-4", "web-idee-5",
		"web-idee-6", "web-idee-7", "web-idee-8", "web-idee-9"} {
		if id, err := s.AddIdea(context.Background(), board.Gabriel, "web", "Idée", ""); err != nil || id != want {
			t.Fatalf("idée %d : %q, %v ; veut %q", i+1, id, err, want)
		}
	}
	if _, err := s.AddIdea(context.Background(), board.Gabriel, "web", "Idée", ""); !errors.Is(err, board.ErrExists) {
		t.Errorf("dixième idée au même titre : %v, veut ErrExists", err)
	}
}

func TestAddIdeaWithoutLettersStillGetsAnID(t *testing.T) {
	t.Parallel()
	s, _ := ideaService(t, "web")
	if id, err := s.AddIdea(context.Background(), board.Gabriel, "web", "???", ""); err != nil || id != "web-idee" {
		t.Errorf("AddIdea = %q, %v", id, err)
	}
}

// Un projet long : l'identifiant raccourcit le titre pour tenir, suffixe compris.
func TestAddIdeaLongProjectGetsValidID(t *testing.T) {
	t.Parallel()
	project := strings.Repeat("p", 100)
	s, _ := ideaService(t, project)
	title := board.Title(strings.Repeat("t", 60))
	for _, suffix := range []string{"", "-2"} {
		id, err := s.AddIdea(context.Background(), board.Gabriel, board.ID(project), title, "")
		if err != nil {
			t.Fatalf("AddIdea%s : %v", suffix, err)
		}
		if want := project + "-" + strings.Repeat("t", 128-len(project)-1-2) + suffix; string(id) != want {
			t.Errorf("id = %q, veut %q", id, want)
		}
	}
}

// La borne : un projet de 121 octets laisse la place de « idee » et du suffixe -9 ; à 122, aucun
// titre ne tient et le refus le dit.
func TestAddIdeaProjectLengthBound(t *testing.T) {
	t.Parallel()
	project := strings.Repeat("p", 121)
	s, _ := ideaService(t, project)
	id, err := s.AddIdea(context.Background(), board.Gabriel, board.ID(project), "Idée", "")
	if err != nil || id != board.ID(project+"-idee") {
		t.Errorf("projet de 121 octets : %q, %v", id, err)
	}

	project = strings.Repeat("p", 122)
	s, _ = ideaService(t, project)
	_, err = s.AddIdea(context.Background(), board.Gabriel, board.ID(project), "Idée", "")
	if !errors.Is(err, board.ErrInvalid) || !strings.Contains(err.Error(), "projet") {
		t.Errorf("projet de 122 octets : err = %v", err)
	}
}
