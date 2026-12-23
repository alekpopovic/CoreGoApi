package data

import (
	"context"
	"errors"
	"time"

	"github.com/lib/pq"
)

type Permissions []string

type PermissionModel struct {
	DB DBTX
}

func (p Permissions) Include(code string) bool {
	for i := range p {
		if code == p[i] {
			return true
		}
	}
	return false
}

func (m PermissionModel) AddForUser(ctx context.Context, userID int64, codes ...string) error {
	query := `
        INSERT INTO users_permissions
        SELECT $1, permissions.id FROM permissions WHERE permissions.code = ANY($2)`

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	result, err := m.DB.ExecContext(ctx, query, userID, pq.Array(codes))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != int64(len(codes)) {
		return errors.New("unknown permission")
	}
	return err
}
