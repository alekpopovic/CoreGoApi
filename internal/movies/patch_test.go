package movies

import (
	"testing"

	"api.codepop.co.rs/internal/data"
)

func TestPatch(t *testing.T) {
	m := &data.Movie{Version: 32}
	if !MatchesVersion(m, "32") || MatchesVersion(m, "10") || !MatchesVersion(m, "") {
		t.Fatal("expected decimal version")
	}
	year := int32(1999)
	title := "Film"
	Patch{Title: &title, Year: &year, Genres: []string{"drama"}}.Apply(m)
	if m.Year != year || m.Title != title || len(m.Genres) != 1 {
		t.Fatal("incomplete update")
	}
}
