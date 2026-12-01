// Package safemedia holds the guards shared by every place that decodes a user-supplied image or opens a user-supplied
// ZIP (quiz media, market photos, portfolio certificates, print-shop files, quiz OOXML import).
//
//   - Images: a pixel limit alone is not a memory limit. Go expands a 16-bit PNG to 8 bytes a pixel, so a 100 KB file
//     of 4000x4000 uniform pixels decodes to ~128 MB. DecodeBytes estimates the decoded size from the header (bit depth
//     read from the PNG IHDR) and Acquire lets one decode run at a time across all modules, so three upload handlers
//     cannot add up their peaks inside the container limit.
//   - ZIP: zip.NewReader loads the whole central directory before it returns, so an entry cap applied afterwards
//     (len(zr.File)) comes too late: 450 000 empty entries in a 20 MB file take 100 MB+. CheckZip reads the end-of-
//     central-directory record and refuses the file before zip.NewReader sees it.
package safemedia

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

var (
	// ErrTooBig: the image would take too much memory to decode.
	ErrTooBig = errors.New("image_decode_too_big")
	// ErrZip: the archive directory is oversized, inconsistent or uses an unsupported layout.
	ErrZip = errors.New("zip_directory")
)

// MaxDecodeBytes is the most memory one image decode may take (IMAGE_DECODE_MAX_MB, 48 by default).
func MaxDecodeBytes() int64 { return int64(config.Int("IMAGE_DECODE_MAX_MB", 48)) << 20 }

// DecodeBytes estimates the memory image.Decode needs for a file whose DecodeConfig is cfg, from the colour model
// the decoder will produce: 16-bit PNG (RGBA64 / NRGBA64) is 8 bytes a pixel, Gray16 2, CMYK and RGBA/NRGBA 4,
// YCbCr (JPEG, lossy WebP) up to 3 (4:4:4), Gray and Paletted 1.
func DecodeBytes(cfg image.Config) int64 {
	perPixel := int64(4)
	switch cfg.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model:
		perPixel = 8
	case color.Gray16Model:
		perPixel = 2
	case color.YCbCrModel:
		perPixel = 3
	case color.GrayModel:
		perPixel = 1
	}
	if _, ok := cfg.ColorModel.(color.Palette); ok {
		perPixel = 1
	}
	return int64(cfg.Width) * int64(cfg.Height) * perPixel
}

// CheckDecode reports ErrTooBig when decoding would exceed MaxDecodeBytes.
func CheckDecode(cfg image.Config) error {
	if cfg.Width < 1 || cfg.Height < 1 || DecodeBytes(cfg) > MaxDecodeBytes() {
		return ErrTooBig
	}
	return nil
}

var decodeSem = make(chan struct{}, 1)

// Acquire takes the process-wide image decode slot; call the returned function when the decode is done.
func Acquire(ctx context.Context) (release func(), err error) {
	select {
	case decodeSem <- struct{}{}:
		return func() { <-decodeSem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// CheckZip validates a ZIP before zip.NewReader reads its central directory into memory. It requires the usual
// layout (the directory ends exactly where the end-of-central-directory record starts, no ZIP64, no multi-disk),
// at most maxEntries entries, and a directory of at most maxDirBytes. Every real docx/xlsx/pptx and every
// archive/zip, Word, LibreOffice or Google Docs writer produces that layout.
func CheckZip(data []byte, maxEntries int, maxDirBytes int64) error {
	const eocdLen = 22
	if len(data) < eocdLen {
		return ErrZip
	}
	// the record sits at the end, followed only by a comment of up to 65535 bytes
	lo := max(0, len(data)-eocdLen-0xFFFF)
	pos := -1
	for i := len(data) - eocdLen; i >= lo; i-- {
		if data[i] == 'P' && data[i+1] == 'K' && data[i+2] == 5 && data[i+3] == 6 {
			if int(binary.LittleEndian.Uint16(data[i+20:]))+eocdLen+i == len(data) { // comment length matches
				pos = i
				break
			}
		}
	}
	if pos < 0 {
		return ErrZip
	}
	e := data[pos:]
	disk, cdDisk := binary.LittleEndian.Uint16(e[4:]), binary.LittleEndian.Uint16(e[6:])
	onDisk, total := binary.LittleEndian.Uint16(e[8:]), binary.LittleEndian.Uint16(e[10:])
	size, off := int64(binary.LittleEndian.Uint32(e[12:])), int64(binary.LittleEndian.Uint32(e[16:]))
	if disk != 0 || cdDisk != 0 || onDisk != total || total == 0xFFFF || size == 0xFFFFFFFF || off == 0xFFFFFFFF {
		return ErrZip // multi-disk or ZIP64: never a docx we accept
	}
	if int(total) > maxEntries || size > maxDirBytes || off+size != int64(pos) {
		return ErrZip
	}
	if int64(total)*46 > size { // a central directory header is at least 46 bytes
		return ErrZip
	}
	return nil
}
