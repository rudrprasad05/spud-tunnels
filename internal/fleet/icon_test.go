package fleet

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestValidateIcon(t *testing.T) {
	png := "\x89PNG\r\n\x1a\n" + "rest"
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	ok := []string{"", "preset:server", "preset:nvr-2", "data:image/png;base64," + enc(png),
		"data:image/jpeg;base64," + enc("\xff\xd8\xff\xe0x"), "data:image/webp;base64," + enc("RIFF\x00\x00\x00\x00WEBPVP8 ")}
	for _, s := range ok {
		if err := ValidateIcon(s); err != nil {
			t.Errorf("%.40q: %v", s, err)
		}
	}
	bad := []string{"preset:", "preset:Bad Name", "server", "https://x/y.png",
		"data:image/svg+xml;base64," + enc("<svg/>"), "data:image/png;base64,!!!",
		"data:image/png;base64," + enc("GIF89a"), "data:image/png," + png,
		"data:image/png;base64," + enc(png+strings.Repeat("x", MaxIconBytes))}
	for _, s := range bad {
		if err := ValidateIcon(s); err == nil {
			t.Errorf("%.40q: accepted", s)
		}
	}
}
