package organizations

import (
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/validator"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

var ErrDenied = errors.New("membership required")

type Input struct {
	Before            int64 `json:"-"`
	Name, Email, Role string
	Settings, Payload json.RawMessage
}
type Result struct {
	Next   int64
	ID     int64
	Record json.RawMessage
}

func Execute(ctx context.Context, m data.Models, u *data.User, id int64, action, member string, input Input, quotas bool) (Result, error) {
	var result Result
	err := m.Transaction(ctx, func(tx data.Models) error {

		if action == "create" {
			if strings.TrimSpace(input.Name) == "" {
				return data.ErrEditConflict
			}
			if quotas {
				if e := checkQuota(ctx, tx, u.ID, 0); e != nil {
					return e
				}
			}
			if e := tx.CreateOrganization(ctx, input.Name, u.ID, &id); e != nil {
				return e
			}
			e := tx.AddOwner(ctx, id, u.ID)

			result.ID = id
			return e
		}
		if action == "accept" {
			var role string
			if e := tx.ConsumeInvite(ctx, id, u.Email, &role); e != nil {
				return e
			}
			if quotas {
				if e := tx.MemberCapacity(ctx, id); e != nil {
					return e
				}
			}
			e := tx.AddMember(ctx, id, u.ID, role)
			return e
		}
		var role string
		if e := tx.MemberRole(ctx, id, u.ID, &role); e != nil {
			return e
		}
		if e := tx.ScopeOrganization(ctx, id); e != nil {
			return e
		}
		if action == "resources" || action == "add" {
			if action == "resources" {
				return tx.Resources(ctx, id, input.Before, &result.Record, &result.Next)
			}
			if role == "reader" || len(input.Payload) == 0 {
				return ErrDenied
			}
			if quotas {
				if e := checkQuota(ctx, tx, u.ID, id); e != nil {
					return e
				}
			}
			var resource int64
			e := tx.AddResource(ctx, id, string(input.Payload), &resource)

			result.ID = resource
			return e
		}
		if action == "read" {
			return tx.Organization(ctx, id, role, &result.Record)
		}
		if role != "owner" {
			return ErrDenied
		}
		switch action {
		case "settings":
			if len(input.Settings) == 0 {
				return data.ErrEditConflict
			}
			e := tx.OrganizationSettings(ctx, id, string(input.Settings))
			return e
		case "invitations":
			if !validator.PermittedValue(input.Role, "reader", "editor") || !validator.Matches(input.Email, validator.EmailRX) {
				return data.ErrEditConflict
			}
			e := tx.Invite(ctx, id, input.Email, input.Role)
			return e
		case "delete":
			e := tx.DeleteOrganization(ctx, id, u.ID)
			return e
		case "remove":

			e := tx.RemoveMember(ctx, id, member)
			return e
		default:
			return ErrDenied
		}
	})

	if errors.Is(err, sql.ErrNoRows) {
		err = data.ErrRecordNotFound
	}
	return result, err
}

var ErrQuota = errors.New("plan quota reached")

func checkQuota(ctx context.Context, tx data.Models, user, org int64) error {
	owner, used, err := tx.Usage(ctx, user, org)
	if err != nil {
		return err
	}
	plan, err := tx.Limits(ctx, owner, org)
	if err != nil {
		return err
	}
	limit := plan.Organizations
	if org != 0 {
		limit = plan.Resources
	}

	if used >= limit {
		return ErrQuota
	}
	return nil
}
