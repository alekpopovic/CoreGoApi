package server

import (
	"api.codepop.co.rs/internal/storage"
	"context"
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
	a.saveFile(w, r, b)
}

var stagingSlots = make(chan struct{}, 2)

func (a *application) staging(w http.ResponseWriter, r *http.Request) {
	if !storage.Configured() {
		a.notFoundResponse(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	owner := a.contextGetUser(r).ID
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if r.Method == "POST" {
		form, e := storage.Stage(ctx, owner)
		if e == nil {
			e = a.models.ReserveObject(ctx, form["ticket"].(string), owner, true)
		}
		a.respond(w, r, 200, envelope{"upload": form}, e)
		return
	}
	select {
	case stagingSlots <- struct{}{}:
		defer func() { <-stagingSlots }()
	default:
		a.errorResponse(w, r, 503, "upload capacity reached")
		return
	}
	var input struct{ Ticket string }
	if e := a.readJSON(w, r, &input); e != nil {
		a.badRequestResponse(w, r, e)
		return
	}
	b, e := storage.ReadStage(ctx, owner, input.Ticket)
	if errors.Is(e, storage.ErrStage) {
		a.notFoundResponse(w, r)
		return
	}
	if e != nil {
		a.serverErrorResponse(w, r, e)
		return
	}
	if err := a.models.ConsumeStage(ctx, input.Ticket, owner); err != nil {
		a.respond(w, r, 0, nil, err)
		return
	}
	a.saveFile(w, r.WithContext(ctx), b)
	if storage.DiscardStage(ctx, owner, input.Ticket) != nil {
		a.logger.Warn("staging cleanup failed")
	}
}

func (a *application) saveFile(w http.ResponseWriter, r *http.Request, b []byte) {
	var err error
	mime := http.DetectContentType(b)
	switch mime {
	case "image/png", "image/jpeg", "application/pdf":
	default:
		a.errorResponse(w, r, 422, "expected PNG, JPEG or PDF")
		return
	}
	if addr := a.configuration.Clamd; addr != "" {
		if err := storage.Scan(r.Context(), addr, b); err != nil {
			if err == storage.ErrInfected {
				a.errorResponse(w, r, 422, "unsafe upload")
			} else {
				a.errorResponse(w, r, 503, "scanner unavailable")
			}
			return
		}
	}
	id := rand.Text()
	q := r.URL.Query()
	var expiry any
	if q.Get("temporary") == "true" {
		expiry = time.Now().Add(24 * time.Hour)
	}
	size := int64(len(b))
	enforce := a.configuration.Features["quotas"]
	if enforce {
		var e error
		enforce, e = a.models.Enabled(r.Context(), "quotas")
		if e != nil {
			a.serverErrorResponse(w, r, e)
			return
		}
	}
	remote := storage.Configured()
	if remote {
		if err = a.models.ReserveObject(r.Context(), id, a.contextGetUser(r).ID, false); err != nil {
			a.serverErrorResponse(w, r, err)
			return
		}
		if err = storage.Put(r.Context(), id, mime, b); err != nil {
			a.serverErrorResponse(w, r, err)
			return
		}
		b = nil
	}
	err = a.models.StoreUpload(r.Context(), a.contextGetUser(r), size, enforce, id, mime, q.Get("public") == "true", remote, b, expiry)
	// Leave deletion to the worker if the database commit outcome is unknown.
	a.respond(w, r, 201, envelope{"id": id}, err)
}
func (a *application) download(w http.ResponseWriter, r *http.Request) {
	id := httprouter.ParamsFromContext(r.Context()).ByName("key")
	var b []byte
	var mime string
	var remote bool
	err := a.models.ReadFile(r.Context(), id, a.contextGetUser(r).ID, &b, &mime, &remote)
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
	res, err := a.models.RemoveFile(r.Context(), id, a.contextGetUser(r).ID)
	if err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		a.notFoundResponse(w, r)
		return
	} else if err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}
	w.WriteHeader(204)
}
