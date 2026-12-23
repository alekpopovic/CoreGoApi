package server

import "net/http"

func (app *application) currentUserHandler(w http.ResponseWriter, r *http.Request) {
	user := app.contextGetUser(r)

	if user.IsAnonymous() {
		app.authenticationRequiredResponse(w, r)
		return
	}

	if !user.Activated {
		app.inactiveAccountResponse(w, r)
		return
	}

	app.writeJSON(w, http.StatusOK, envelope{"user": user}, nil)
}
