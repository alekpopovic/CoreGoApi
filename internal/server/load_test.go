package server

import (
	"api.codepop.co.rs/internal/data"
	"database/sql"
	"fmt"
	"net/http/httptest"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMovieLoad(t *testing.T) {
	if os.Getenv("COREGO_LOAD") != "1" {
		t.Skip("make load-local")
	}
	f := setup(t)
	f.register("load@example.org")
	f.login("load@example.org")
	rows := 100000
	if os.Getenv("COREGO_MILLION") == "1" {
		rows = 1000000
	}
	_, err := f.models.DB.ExecContext(t.Context(), `INSERT INTO movies(title,year,genres) SELECT 'Sample '||i,2020,ARRAY['drama'] FROM generate_series(1,$1::integer) i`, rows)
	if err != nil {
		t.Fatal(err)
	}
	filters := data.Filters{Page: 1, PageSize: 20, Sort: "id", SortSafelist: []string{"id"}}
	_, meta, err := f.models.Movies.GetAll(t.Context(), "", []string{}, filters)
	if err != nil || meta.TotalRecords != rows {
		t.Fatalf("expected %d rows, got %d, error %v", rows, meta.TotalRecords, err)
	}
	for _, cursor := range []bool{false, true} {
		var wg sync.WaitGroup
		durations := make([]time.Duration, 200)
		var failed atomic.Int32
		for worker := range 8 {
			wg.Go(func() {
				for i := worker; i < len(durations); i += 8 {
					r := httptest.NewRequest("GET", fmt.Sprintf("/v1/movies?after=100&cursor=%t", cursor), nil)
					r.Header.Set("Authorization", "Bearer "+f.bearer)
					w := httptest.NewRecorder()
					start := time.Now()
					f.handler.ServeHTTP(w, r)
					durations[i] = time.Since(start)
					if w.Code != 200 {
						failed.Add(1)
					}
				}
			})
		}
		wg.Wait()
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		t.Logf("cursor=%t n=200 p95=%v p99=%v failures=%d", cursor, durations[189], durations[197], failed.Load())
		if durations[189] > 500*time.Millisecond || durations[197] > time.Second {
			t.Error("movie read latency exceeded p95 or p99 budget")
		}
		if failed.Load() > 0 {
			t.Fatal("load errors")
		}
	}
}

func BenchmarkMoviePage(b *testing.B) {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		b.Skip("make load-local")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	m := data.NewModels(db)
	for _, cursor := range []bool{false, true} {
		b.Run(fmt.Sprintf("cursor=%t", cursor), func(b *testing.B) {
			f := data.Filters{Page: 1, PageSize: 20, After: 100, Sort: "id", SortSafelist: []string{"id"}, Cursor: cursor}
			for b.Loop() {
				if _, _, err := m.Movies.GetAll(b.Context(), "", []string{}, f); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestMovieCountsAcrossStatements(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	tx, err := f.models.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		"INSERT INTO movies(title,year,genres) SELECT 'Count test',2020,ARRAY['drama'] FROM generate_series(1,20)",
		"UPDATE movies SET year=2021 WHERE title='Count test'",
		"DELETE FROM movies WHERE title='Count test'",
		"DELETE FROM movies WHERE false",
		"TRUNCATE movies CASCADE",
	} {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
		var ok bool
		if err = tx.QueryRowContext(ctx, "SELECT total=(SELECT count(*) FROM movies) FROM movie_revision").Scan(&ok); err != nil || !ok {
			t.Fatal("count mismatch", err)
		}
	}
}
