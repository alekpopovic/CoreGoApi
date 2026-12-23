package movies

import (
	"strconv"

	"api.codepop.co.rs/internal/data"
)

func MatchesVersion(movie *data.Movie, expected string) bool {
	return expected == "" || expected == strconv.FormatInt(movie.Version, 10)
}

type Patch struct {
	Title  *string  `json:"title"`
	Year   *int32   `json:"year"`
	Genres []string `json:"genres"`
}

func (input Patch) Apply(movie *data.Movie) {
	if input.Title != nil {
		movie.Title = *input.Title
	}

	if input.Year != nil {
		movie.Year = *input.Year
	}

	if input.Genres != nil {
		movie.Genres = input.Genres
	}

}
