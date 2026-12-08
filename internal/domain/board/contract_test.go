package board_test

import (
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board/boardtest"
)

func TestMemStoreKeepsTheTxContract(t *testing.T) {
	boardtest.RunTxContract(t, func(*testing.T) board.Store { return newMem() })
}
