package storage

import (
	"bytes"
	"testing"
)

func TestLocal(t *testing.T) {
	l, err := NewLocal(t.TempDir(), "https://api.example.com/")
	if err != nil {
		t.Fatal(err)
	}
	link, err := l.Upload("media", "t1/products/p1/a.jpg", []byte("img"))
	if err != nil {
		t.Fatal(err)
	}
	if link != "https://api.example.com/files/media/t1/products/p1/a.jpg" {
		t.Fatalf("link %q", link)
	}
	got, err := l.Download("media", "t1/products/p1/a.jpg")
	if err != nil || !bytes.Equal(got, []byte("img")) {
		t.Fatalf("download %q %v", got, err)
	}
	if err := l.Delete("media", "t1/products/p1/a.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := l.Delete("media", "t1/products/p1/a.jpg"); err != nil {
		t.Fatalf("second delete: %v", err)
	}
	for _, bad := range []string{"../x", "a/../../x", "/etc/passwd", ".hidden", "a//b", "a\\b", ""} {
		if _, err := l.Upload("media", bad, nil); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
