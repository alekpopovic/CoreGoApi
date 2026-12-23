package server

import (
	"api.codepop.co.rs/internal/cache"
	"errors"
	"fmt"
	"net/http"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/movies"
	"api.codepop.co.rs/internal/validator"
)

func (app *application) createMovieHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title  string   `json:"title"`
		Year   int32    `json:"year"`
		Genres []string `json:"genres"`
	}

	err := app.readJSON(w, r, &input)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	movie := &data.Movie{
		Title:  input.Title,
		Year:   input.Year,
		Genres: input.Genres,
	}

	v := validator.New()

	if data.ValidateMovie(v, movie); !v.Valid() {
		app.failedValidationResponse(w, r, v.Errors)
		return
	}

	key := r.Header.Get("Idempotency-Key")
	if len(key) > 128 {
		app.errorResponse(w, r, 422, "key too long")
		return
	}
	err = app.models.CreateMovie(r.Context(), app.contextGetUser(r).ID, key, movie)
	if errors.Is(err, data.ErrEditConflict) {
		app.editConflictResponse(w, r)
		return
	}
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}

	if e := app.cache.InvalidateMovies(r.Context()); e != nil {
		app.logger.Warn("movie cache invalidation failed")
	}
	headers := make(http.Header)
	headers.Set("Location", fmt.Sprintf("/v1/movies/%d", movie.ID))

	err = app.writeJSON(w, http.StatusCreated, envelope{"movie": movie}, headers)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) showMovieHandler(w http.ResponseWriter, r *http.Request) {
	id, err := app.readIDParam(r)

	if err != nil || id < 1 {
		app.notFoundResponse(w, r)
		return
	}

	movie, err := app.models.Movies.Get(r.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, data.ErrRecordNotFound):
			app.notFoundResponse(w, r)
		default:
			app.serverErrorResponse(w, r, err)
		}
		return
	}

	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", movie.Version))
	err = app.writeJSON(w, http.StatusOK, envelope{"movie": movie}, nil)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) updateMovieHandler(w http.ResponseWriter, r *http.Request) {
	id, err := app.readIDParam(r)
	if err != nil {
		app.notFoundResponse(w, r)
		return
	}

	movie, err := app.models.Movies.Get(r.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, data.ErrRecordNotFound):
			app.notFoundResponse(w, r)
		default:
			app.serverErrorResponse(w, r, err)
		}
		return
	}

	if tag := r.Header.Get("If-Match"); tag != "" && tag != "*" && tag != fmt.Sprintf("\"%d\"", movie.Version) {
		app.errorResponse(w, r, 412, "stale movie version")
		return
	}
	if !movies.MatchesVersion(movie, r.Header.Get("X-Expected-Version")) {
		app.editConflictResponse(w, r)
		return
	}
	var input movies.Patch
	err = app.readJSON(w, r, &input)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	input.Apply(movie)
	v := validator.New()

	if data.ValidateMovie(v, movie); !v.Valid() {
		app.failedValidationResponse(w, r, v.Errors)
		return
	}

	err = app.models.Movies.Update(r.Context(), movie)
	if err != nil {
		switch {
		case errors.Is(err, data.ErrEditConflict):
			app.editConflictResponse(w, r)
		default:
			app.serverErrorResponse(w, r, err)
		}
		return
	}

	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", movie.Version))
	if e := app.cache.InvalidateMovies(r.Context()); e != nil {
		app.logger.Warn("movie cache invalidation failed")
	}
	err = app.writeJSON(w, http.StatusOK, envelope{"movie": movie}, nil)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) deleteMovieHandler(w http.ResponseWriter, r *http.Request) {
	id, err := app.readIDParam(r)
	if err != nil {
		app.notFoundResponse(w, r)
		return
	}

	err = app.models.Movies.Delete(r.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, data.ErrRecordNotFound):
			app.notFoundResponse(w, r)
		default:
			app.serverErrorResponse(w, r, err)
		}
		return
	}

	if e := app.cache.InvalidateMovies(r.Context()); e != nil {
		app.logger.Warn("movie cache invalidation failed")
	}
	err = app.writeJSON(w, http.StatusOK, envelope{"message": localize(w, r, "movie successfully deleted")}, nil)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) listMoviesHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title  string
		Genres []string
		data.Filters
	}

	v := validator.New()

	qs := r.URL.Query()

	input.Title = app.readString(qs, "title", "")
	input.Genres = app.readCSV(qs, "genres", []string{})

	switch qs.Get("cursor") {
	case "true":
		input.Cursor = true
	case "", "false":
	default:
		v.AddError("cursor", "must be true or false")
	}
	input.After = app.readInt(qs, "after", 0, v)
	input.Page = app.readInt(qs, "page", 1, v)
	input.PageSize = app.readInt(qs, "page_size", 20, v)
	input.Sort = app.readString(qs, "sort", "id")
	input.SortSafelist = []string{"id", "title", "year", "-id", "-title", "-year"}

	if data.ValidateFilters(v, input.Filters); !v.Valid() {
		app.failedValidationResponse(w, r, v.Errors)
		return
	}

	var page cache.Page
	var key string
	if app.cache != nil {
		if revision, e := app.models.Movies.Revision(r.Context()); e == nil {
			page, key = app.cache.MoviePage(r.Context(), []any{revision, input})
		}
	}
	if page.Movies != nil {
		if e := app.writeJSON(w, 200, page, nil); e != nil {
			app.logError(r, e)
		}
		return
	}
	movies, metadata, err := app.models.Movies.GetAll(r.Context(), input.Title, input.Genres, input.Filters)

	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}

	page = cache.Page{Movies: movies, Metadata: metadata}
	app.cache.SavePage(r.Context(), key, page)
	err = app.writeJSON(w, 200, page, nil)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}
