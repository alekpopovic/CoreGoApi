package server

import (
	"api.codepop.co.rs/internal/data"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

func trustedOIDC(environment, issuer, redirect string) bool {
	if environment == "development" && issuer == "http://id.localhost:8180/realms/corego" && redirect == "http://localhost:4000/auth/callback" {
		return true
	}
	for _, raw := range []string{issuer, redirect} {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
			return false
		}
	}
	return true
}

func (a *application) federated(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	issuer := os.Getenv("OIDC_ISSUER")
	cfg := oauth2.Config{ClientID: os.Getenv("OIDC_CLIENT_ID"), ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"), RedirectURL: os.Getenv("OIDC_REDIRECT_URL"), Scopes: []string{oidc.ScopeOpenID}}
	if !trustedOIDC(a.configuration.Environment, issuer, cfg.RedirectURL) || cfg.ClientID == "" {
		a.notFoundResponse(w, r)
		return
	}
	var in struct{ State, Code, Password, MFA, Provider string }
	if err := a.readJSON(w, r, &in); err != nil {
		a.badRequestResponse(w, r, err)
		return
	}
	alias := strings.TrimSpace(os.Getenv("OIDC_SAML_ALIAS"))
	if in.Provider != "" && (in.Provider != "saml" || alias == "") {
		a.errorResponse(w, r, 422, "unknown identity provider")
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
			if !a.reconfirm(w, r, u, in.MFA) {
				return
			}
			id = u.ID
		}
		state, nonce, verifier := rand.Text(), rand.Text(), oauth2.GenerateVerifier()
		_, err = a.models.SaveState(ctx, state, verifier, nonce, id)
		opts := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)}
		if in.Provider == "saml" {
			opts = append(opts, oauth2.SetAuthURLParam("kc_idp_hint", alias))
		}
		a.respond(w, r, 200, envelope{"state": state, "url": cfg.AuthCodeURL(state, opts...)}, err)
		return
	}
	var id sql.NullInt64
	var nonce, verifier string
	err = a.models.ConsumeState(ctx, in.State, &verifier, &nonce, &id)
	if err != nil {
		a.identityError(w, r, err)
		return
	}
	if id.Valid && (u.IsAnonymous() || u.ID != id.Int64) {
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
		res, e := a.models.LinkIdentity(ctx, issuer, token.Subject, id.Int64)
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
	if err = a.models.IdentityEmail(ctx, issuer, token.Subject, &email); err != nil {
		a.identityError(w, r, err)
		return
	}
	account, err := a.models.Users.GetByEmail(ctx, email)
	if err != nil {
		a.identityError(w, r, err)
		return
	}
	a.loginAccount(w, r.WithContext(ctx), account, in.MFA)
}
func (a *application) identityError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, data.ErrRecordNotFound) {
		a.invalidCredentialsResponse(w, r)
		return
	}
	a.serverErrorResponse(w, r, err)
}
