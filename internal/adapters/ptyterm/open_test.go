package ptyterm

import (
	"runtime"
	"testing"

	"golang.org/x/sys/unix"
)

// growThenShrink fait grossir la pile de la goroutine pour que le ramasse-miettes puisse la
// rétrécir, donc la déplacer, pendant l'appel qui suit.
//
//go:noinline
func growThenShrink(depth int) {
	var pad [64]byte
	if depth > 0 {
		growThenShrink(depth - 1)
		pad[depth%len(pad)]++
	}
}

// slaveIndex : l'index devpts de l'esclave, lu sur son numéro de périphérique (majeurs 136 à 143).
func slaveIndex(fd int) (int, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return 0, err
	}
	return int(unix.Major(st.Rdev)-136)*256 + int(unix.Minor(st.Rdev)), nil
}

// Pendant que le ramasse-miettes déplace les piles, l'esclave ouvert doit rester celui du maître,
// jamais /dev/pts/0 ou le pty d'un autre programme.
func TestOpenPTYSlaveIsTheMastersPeer(t *testing.T) {
	stop := make(chan struct{})
	gcDone := make(chan struct{})
	go func() {
		defer close(gcDone)
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
			}
		}
	}()
	defer func() { close(stop); <-gcDone }()

	const tries = 2000
	wrong := 0
	for i := range tries {
		errc := make(chan error, 1)
		go func() {
			growThenShrink(i % 2000)
			master, slave, err := openPTY()
			if err != nil {
				errc <- err
				return
			}
			defer func() { _ = master.Close(); _ = slave.Close() }()
			want, err := unix.IoctlGetUint32(int(master.Fd()), unix.TIOCGPTN)
			if err != nil {
				errc <- err
				return
			}
			got, err := slaveIndex(int(slave.Fd()))
			if err == nil && got != int(want) {
				wrong++
			}
			errc <- err
		}()
		if err := <-errc; err != nil {
			t.Fatalf("essai %d : %v", i, err)
		}
	}
	if wrong > 0 {
		t.Fatalf("%d esclaves sur %d ne sont pas le pair de leur maître", wrong, tries)
	}
}
