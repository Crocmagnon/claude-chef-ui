package terminal

import (
	"bytes"
	"errors"
	"fmt"
)

// MaxImageSize borne une image collée dans le terminal : une capture 4K en PNG en fait moins de 20.
const MaxImageSize = 32 << 20

var (
	// ErrNotImage : les octets ne commencent pas comme un PNG, un JPEG, un GIF ou un WebP.
	ErrNotImage = errors.New("pas une image PNG, JPEG, GIF ou WebP")
	// ErrImageTooLarge : plus de MaxImageSize octets.
	ErrImageTooLarge = fmt.Errorf("image de plus de %d Mio", MaxImageSize>>20)
)

// Image est une image collée dans le terminal. claude ne lit pas le presse-papiers du poste de la
// page : elle lui parvient comme un fichier sur sa machine, dont la page colle le chemin.
type Image struct {
	data []byte
	ext  string
}

// NewImage reconnaît le format par les premiers octets, pas par ce que la page annonce.
func NewImage(data []byte) (Image, error) {
	if len(data) > MaxImageSize {
		return Image{}, ErrImageTooLarge
	}
	ext := imageExt(data)
	if ext == "" {
		return Image{}, ErrNotImage
	}
	return Image{data: data, ext: ext}, nil
}

func imageExt(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "jpg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "gif"
	case len(b) >= 12 && bytes.HasPrefix(b, []byte("RIFF")) && string(b[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}

// Data rend les octets de l'image.
func (i Image) Data() []byte { return i.data }

// Ext rend l'extension de son format, sans point.
func (i Image) Ext() string { return i.ext }

// ImageStore dépose une image collée sur la machine de claude et rend son chemin absolu.
type ImageStore interface {
	Save(Image) (path string, err error)
}
