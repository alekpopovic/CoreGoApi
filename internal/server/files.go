package server

import (
	"api.codepop.co.rs/internal/storage"
	"crypto/rand"
	"database/sql"
	"errors"
	"github.com/julienschmidt/httprouter"
	"io"
	"net/http"
	"time"
)

func (a *application) upload(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		a.errorResponse(w, r, 422, "invalid upload or over 5 MiB")
		return
	}
	mime := http.DetectContentType(b)
	switch mime {
	case "image/png", "image/jpeg", "application/pdf":
	default:
		a.errorResponse(w, r, 422, "expected PNG, JPEG or PDF")
		return
	}
	id := rand.Text()
	q := r.URL.Query()
	var expiry any
	if q.Get("temporary") == "true" {
		expiry = time.Now().Add(24 * time.Hour)
	}
	remote := storage.Configured()
	if remote {
		if err = storage.Put(r.Context(), id, mime, b); err != nil {
			a.serverErrorResponse(w, r, err)
			return
		}
		b = nil
	}
	_, err = a.models.DB.ExecContext(r.Context(), "INSERT INTO files VALUES($1,$2,$3,$4,$5,$6,$7)", id, a.contextGetUser(r).ID, q.Get("public") == "true", mime, b, remote, expiry)
	if err != nil && remote {
		_ = storage.Delete(r.Context(), id)
	}
	a.respond(w, r, 201, envelope{"id": id}, err)
}
func (a *application) download(w http.ResponseWriter, r *http.Request) {
	id := httprouter.ParamsFromContext(r.Context()).ByName("key")
	var b []byte
	var mime string
	var remote bool
	err := a.models.DB.QueryRowContext(r.Context(), "SELECT content,mime,remote FROM files WHERE id=$1 AND owner IS NOT NULL AND (public OR owner=$2) AND (expires IS NULL OR expires>now())", id, a.contextGetUser(r).ID).Scan(&b, &mime, &remote)
	if errors.Is(err, sql.ErrNoRows) {
		a.notFoundResponse(w, r)
		return
	} else if err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}
	if remote {
		url, err := storage.Link(r.Context(), id)
		if err != nil {
			a.serverErrorResponse(w, r, err)
			return
		}
		http.Redirect(w, r, url, http.StatusFound)
		return
	}
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Content-Type", mime)
	_, _ = w.Write(b)
}
func (a *application) deleteFile(w http.ResponseWriter, r *http.Request) {
	id := httprouter.ParamsFromContext(r.Context()).ByName("key")
	res, err := a.models.DB.ExecContext(r.Context(), "UPDATE files SET owner=NULL WHERE id=$1 AND owner=$2", id, a.contextGetUser(r).ID)
	if err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		a.notFoundResponse(w, r)
		return
	} else if err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}
	w.WriteHeader(204)
}
