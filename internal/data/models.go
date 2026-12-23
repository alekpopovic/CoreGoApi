package data

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var (
	ErrRole           = errors.New("invalid role")
	ErrRecordNotFound = errors.New("record not found")
	ErrEditConflict   = errors.New("edit conflict")
)

type Models struct {
	DB          *sql.DB
	Users       UserModel
	Tokens      TokenModel
	Permissions PermissionModel
	Movies      MovieModel
}

func NewModels(db *sql.DB) Models {
	return bind(db, db)
}

func bind(pool *sql.DB, db DBTX) Models {
	return Models{DB: pool,
		Users:       UserModel{DB: db},
		Tokens:      TokenModel{DB: db},
		Permissions: PermissionModel{DB: db},
		Movies:      MovieModel{DB: db},
	}
}

type DBTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (m Models) Transaction(ctx context.Context, fn func(Models) error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = fn(bind(m.DB, tx)); err != nil {
		return err
	}
	return tx.Commit()
}
