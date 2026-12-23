package server

import (
	"net/http"
)

func (app *application) healthCheckHandler(w http.ResponseWriter, r *http.Request) {
	type system struct {
		Environment string `json:"environment"`
		Version     string `json:"version"`
	}
	env := struct {
		Status string `json:"status"`
		Info   system `json:"system_info"`
	}{"available", system{app.configuration.Environment, version}}

	err := app.writeJSON(w, http.StatusOK, env, nil)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}
