package terminal_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

func TestNewImageRecognisesTheFormatByItsBytes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, ext string
		data      []byte
	}{
		{"png", "png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")},
		{"jpeg", "jpg", []byte("\xff\xd8\xff\xe0\x00\x10JFIF")},
		{"gif87", "gif", []byte("GIF87a\x01\x00")},
		{"gif89", "gif", []byte("GIF89a\x01\x00")},
		{"webp", "webp", []byte("RIFF\x24\x00\x00\x00WEBPVP8 ")},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			img, err := terminal.NewImage(c.data)
			if err != nil {
				t.Fatal(err)
			}
			if img.Ext() != c.ext || !bytes.Equal(img.Data(), c.data) {
				t.Fatalf("ext %q, %d octets", img.Ext(), len(img.Data()))
			}
		})
	}
}

func TestNewImageRefusesWhatIsNotAnImage(t *testing.T) {
	t.Parallel()
	for _, data := range [][]byte{
		nil,
		[]byte("hello"),
		[]byte("<svg xmlns='http://www.w3.org/2000/svg'/>"),
		[]byte("RIFF\x24\x00\x00\x00WAVEfmt "),
		[]byte("\x89PNG"),
	} {
		if _, err := terminal.NewImage(data); !errors.Is(err, terminal.ErrNotImage) {
			t.Errorf("%q : %v, attendu ErrNotImage", data, err)
		}
	}
}

func TestNewImageRefusesTooLarge(t *testing.T) {
	t.Parallel()
	data := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, terminal.MaxImageSize)...)
	if _, err := terminal.NewImage(data); !errors.Is(err, terminal.ErrImageTooLarge) {
		t.Fatalf("%v, attendu ErrImageTooLarge", err)
	}
}
