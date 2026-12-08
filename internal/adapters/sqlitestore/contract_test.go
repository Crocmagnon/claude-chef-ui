package sqlitestore

import (
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board/boardtest"
)

func TestStoreKeepsTheTxContract(t *testing.T) {
	t.Parallel()
	boardtest.RunTxContract(t, func(t *testing.T) board.Store { return open(t, migratedPath(t)) })
}
