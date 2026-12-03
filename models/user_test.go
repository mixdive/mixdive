package models

import (
	"strings"
	"testing"
)

func TestPictureURL(t *testing.T) {
	long := "https://cdn.example.com/" + strings.Repeat("a", MaxPictureLen)
	for _, c := range []struct{ in, want string }{
		{"https://cdn.example.com/ada.jpg", "https://cdn.example.com/ada.jpg"},
		{"  http://cdn.example.com/a.png?s=96  ", "http://cdn.example.com/a.png?s=96"},
		{"HTTPS://CDN.example.com/A.png", "HTTPS://CDN.example.com/A.png"},
		{"", ""},
		{"   ", ""},
		{"javascript:alert(1)", ""},
		{"JavaScript:alert(1)", ""},
		{"data:image/png;base64,AAAA", ""},
		{"/avatars/ada.png", ""},
		{"//cdn.example.com/ada.png", ""},
		{"cdn.example.com/ada.png", ""},
		{"ftp://cdn.example.com/ada.png", ""},
		{"https://", ""},
		{"https://user:secret@cdn.example.com/ada.png", ""},
		{"https://cdn.example.com/%zz", ""},
		{long, ""},
	} {
		if got := PictureURL(c.in); got != c.want {
			t.Errorf("PictureURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
