package server

import (
	"api.codepop.co.rs/internal/data"
	"bytes"
	"context"
	"encoding/json"
	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
	"github.com/julienschmidt/httprouter"
	"io"
	"net/http"
	"strings"
	"time"
)

func (a *application) passkeyRoutes(router *httprouter.Router) {
	if a.configuration.RPID == "" {
		return
	}
	for _, method := range []string{"GET", "POST", "PUT"} {
		router.HandlerFunc(method, "/v1/me/passkeys", a.requireActivatedUser(a.passkey))
	}
	router.HandlerFunc("DELETE", "/v1/me/passkeys/:id", a.requireActivatedUser(a.passkey))
	for _, method := range []string{"POST", "PUT"} {
		router.HandlerFunc(method, "/v1/tokens/passkey", a.passkey)
	}
}
func (a *application) passkey(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	u := a.contextGetUser(r)
	enroll := strings.HasPrefix(r.URL.Path, "/v1/me/")
	if !enroll {
		u = data.AnonymousUser
	}
	if r.Method == "GET" || r.Method == "DELETE" {
		var id int64
		if r.Method == "DELETE" {
			var e error
			id, e = a.readIDParam(r)
			if e != nil {
				a.notFoundResponse(w, r)
				return
			}
			if !a.reconfirm(w, r, u, "") {
				return
			}
		}
		keys, e := a.models.ManagePasskeys(ctx, u.ID, id)
		a.respond(w, r, 200, envelope{"passkeys": keys}, e)
		return
	}
	engine, err := wa.New(&wa.Config{RPID: a.configuration.RPID, RPDisplayName: "CoreGoApi", RPOrigins: []string{a.configuration.RPOrigin}, AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired, ResidentKey: protocol.ResidentKeyRequirementRequired}})
	if err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}
	var account data.PasskeyAccount
	if enroll {
		account, err = a.models.Passkeys(ctx, u.ID, "")
		if err != nil {
			a.identityError(w, r, err)
			return
		}
	}
	if r.Method == "POST" {
		var options any
		var session *wa.SessionData
		if enroll {
			var in struct{ Password string }
			if e := a.readJSON(w, r, &in); e != nil {
				a.badRequestResponse(w, r, e)
				return
			}
			if ok, e := u.Password.Matches(in.Password); e != nil || !ok || len(in.Password) > 72 {
				a.invalidCredentialsResponse(w, r)
				return
			}
			if !a.reconfirm(w, r, u, "") {
				return
			}
			options, session, err = engine.BeginRegistration(account)
		} else {
			options, session, err = engine.BeginDiscoverableLogin()
		}
		if err != nil {
			a.serverErrorResponse(w, r, err)
			return
		}
		id, e := a.models.StartCeremony(ctx, u, session)
		a.respond(w, r, 200, envelope{"ceremony": id, "options": options}, e)
		return
	}
	var in struct {
		Ceremony, Code string
		Credential     json.RawMessage
	}
	if e := a.readJSON(w, r, &in); e != nil {
		a.badRequestResponse(w, r, e)
		return
	}
	session, e := a.models.TakeCeremony(ctx, u, in.Ceremony)
	if e != nil {
		a.identityError(w, r, e)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(in.Credential))
	var key *wa.Credential
	if enroll {
		key, err = engine.FinishRegistration(account, session, r)
	} else {
		var lookup error
		key, err = engine.FinishDiscoverableLogin(func(_, handle []byte) (wa.User, error) {
			account, lookup = a.models.Passkeys(ctx, 0, string(handle))
			return account, lookup
		}, session, r)
		if lookup != nil {
			a.identityError(w, r, lookup)
			return
		}
	}
	if err != nil || key == nil || key.Authenticator.CloneWarning {
		a.invalidCredentialsResponse(w, r)
		return
	}
	if err = a.models.StorePasskey(ctx, account.User, key, enroll); err != nil {
		a.respond(w, r, 0, nil, err)
		return
	}
	if enroll {
		a.respond(w, r, 200, envelope{"message": "saved"}, nil)
		return
	}
	a.loginAccount(w, r.WithContext(ctx), account.User, in.Code)
}
