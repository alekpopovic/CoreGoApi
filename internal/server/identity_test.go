package server

import (
	"api.codepop.co.rs/internal/data"
	"database/sql"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
)

func TestIdentityFailures(t *testing.T) {
	a := application{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for err, status := range map[error]int{sql.ErrNoRows: 401, data.ErrRecordNotFound: 401, sql.ErrConnDone: 500} {
		w := httptest.NewRecorder()
		a.identityError(w, httptest.NewRequest("POST", "/", nil), err)
		if w.Code != status {
			t.Fatal(w.Code)
		}
	}
}
