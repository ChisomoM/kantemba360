package flows

import (
	"fmt"
	"testing"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
)

func rows(n int) []channel.ListRow {
	out := make([]channel.ListRow, n)
	for i := range out {
		out[i] = channel.ListRow{ID: fmt.Sprint(i)}
	}
	return out
}

func TestPageRows(t *testing.T) {
	cases := []struct {
		n, page, want int
		more          bool
	}{
		{3, 0, 3, false},
		{10, 0, 10, false}, // ten fit when there is no next page
		{11, 0, 9, true},
		{11, 1, 2, false},
		{19, 1, 10, false},
		{25, 1, 9, true},
		{5, 4, 5, false}, // a page past the end starts again
	}
	for _, c := range cases {
		got, more := pageRows(rows(c.n), c.page)
		if len(got) != c.want || more != c.more {
			t.Errorf("%d rows, page %d: got %d more=%v, want %d more=%v", c.n, c.page, len(got), more, c.want, c.more)
		}
	}
}

func TestClip(t *testing.T) {
	if got := clip("Nshima with T-bone and rape", 24); len([]rune(got)) != 24 || got[len(got)-3:] != "…" {
		t.Fatalf("clip: %q", got)
	}
	if got := clip("Chibuku", 24); got != "Chibuku" {
		t.Fatalf("short clip: %q", got)
	}
}
