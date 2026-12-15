package fleet

import (
	"bytes"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
)

// MaxIconBytes caps a device icon image after base64 decoding. Icons ride in
// the peer record, which every device stores and gossips, so they stay small;
// the dashboard shrinks uploads to 96x96 before sending them.
const MaxIconBytes = 24 << 10

var presetRe = regexp.MustCompile(`^preset:[a-z0-9-]{1,32}$`)

// Image types accepted for an icon, with their magic bytes. SVG is refused:
// it can carry script and needs sanitising to be safe.
var iconTypes = map[string]func([]byte) bool{
	"image/png":  func(b []byte) bool { return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) },
	"image/jpeg": func(b []byte) bool { return bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}) },
	"image/webp": func(b []byte) bool {
		return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
	},
}

// ValidateIcon accepts "", "preset:<name>" or a base64 PNG, JPEG or WebP data
// URL whose bytes match the declared type.
func ValidateIcon(icon string) error {
	if icon == "" || presetRe.MatchString(icon) {
		return nil
	}
	rest, ok := strings.CutPrefix(icon, "data:")
	if !ok {
		return errors.New("an icon is a preset or an image")
	}
	mime, data, ok := strings.Cut(rest, ";base64,")
	check := iconTypes[mime]
	if !ok || check == nil {
		return errors.New("an icon image must be PNG, JPEG or WebP")
	}
	if base64.StdEncoding.DecodedLen(len(data)) > MaxIconBytes+3 {
		return errors.New("the icon image is too large (24 KB at most)")
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return errors.New("the icon image is not valid base64")
	}
	if len(b) > MaxIconBytes {
		return errors.New("the icon image is too large (24 KB at most)")
	}
	if !check(b) {
		return errors.New("the icon image does not match its type")
	}
	return nil
}
