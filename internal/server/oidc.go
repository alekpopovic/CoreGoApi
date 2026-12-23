package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

func (a *application) federated(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	issuer := os.Getenv("OIDC_ISSUER")
	cfg := oauth2.Config{ClientID: os.Getenv("OIDC_CLIENT_ID"), ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"), RedirectURL: os.Getenv("OIDC_REDIRECT_URL"), Scopes: []string{oidc.ScopeOpenID}}
	if !strings.HasPrefix(issuer, "https://") || !strings.HasPrefix(cfg.RedirectURL, "https://") || cfg.ClientID == "" {
		a.notFoundResponse(w, r)
		return
	}
	var in struct{ State, Code, Password, MFA string }
	if err := a.readJSON(w, r, &in); err != nil {
		a.badRequestResponse(w, r, err)
		return
	}
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}
	cfg.Endpoint = provider.Endpoint()
	u := a.contextGetUser(r)
	if in.State == "" {
		var id any
		if !u.IsAnonymous() {
			if ok, e := u.Password.Matches(in.Password); e != nil || !ok || !u.Activated || len(in.Password) > 72 {
				a.invalidCredentialsResponse(w, r)
				return
			}
			id = u.ID
		}
		state, nonce, verifier := rand.Text(), rand.Text(), oauth2.GenerateVerifier()
		_, err = a.models.DB.ExecContext(ctx, "INSERT INTO oauth_states VALUES($1,$2,$3,$4,now()+interval '5 minutes')", state, verifier, nonce, id)
		a.respond(w, r, 200, envelope{"state": state, "url": cfg.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))}, err)
		return
	}
	var id sql.NullInt64
	var nonce, verifier string
	err = a.models.DB.QueryRowContext(ctx, "DELETE FROM oauth_states WHERE state=$1 AND expiry>now() RETURNING verifier,nonce,user_id", in.State).Scan(&verifier, &nonce, &id)
	if err != nil || id.Valid && (u.IsAnonymous() || u.ID != id.Int64) {
		a.invalidCredentialsResponse(w, r)
		return
	}
	tok, err := cfg.Exchange(ctx, in.Code, oauth2.VerifierOption(verifier))
	if err != nil {
		a.invalidCredentialsResponse(w, r)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	token, err := provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(ctx, raw)
	if err != nil || token.Nonce != nonce || token.Subject == "" {
		a.invalidCredentialsResponse(w, r)
		return
	}
	if id.Valid {
		res, e := a.models.DB.ExecContext(ctx, "INSERT INTO identities VALUES($1,$2,$3) ON CONFLICT DO NOTHING", issuer, token.Subject, id.Int64)
		if e != nil {
			a.serverErrorResponse(w, r, e)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			a.editConflictResponse(w, r)
			return
		}
		a.respond(w, r, 201, envelope{"message": "linked"}, nil)
		return
	}
	var email string
	if err = a.models.DB.QueryRowContext(ctx, "SELECT email FROM users JOIN identities ON users.id=user_id WHERE issuer=$1 AND subject=$2", issuer, token.Subject).Scan(&email); err != nil {
		a.invalidCredentialsResponse(w, r)
		return
	}
	account, err := a.models.Users.GetByEmail(ctx, email)
	if err != nil {
		a.invalidCredentialsResponse(w, r)
		return
	}
	pair, err := a.authService().Login(ctx, account, in.MFA)
	a.credentials(w, r, pair, err)
}
