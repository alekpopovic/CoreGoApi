package data

import "context"

// Cleanup reserves the maintenance window in the same transaction as the deletes.
// A failed run rolls back its reservation so another worker can retry.
func (m Models) Cleanup(ctx context.Context, days int) (bool, error) {
	claimed := false
	err := m.Transaction(ctx, func(tx Models) error {
		db := tx.Users.DB
		result, err := db.ExecContext(ctx, `INSERT INTO sync_jobs(name,due) VALUES('maintenance',now()+interval '55 minutes')
 ON CONFLICT(name) DO UPDATE SET due=excluded.due WHERE sync_jobs.due<=now()`)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		claimed = true
		if days > 0 {
			for _, query := range []string{
				"DELETE FROM configuration_history WHERE id IN (SELECT id FROM configuration_history WHERE created_at<now()-$1::int*interval '1 day' ORDER BY created_at LIMIT 10000)",
				"DELETE FROM role_history WHERE id IN (SELECT id FROM role_history WHERE created_at<now()-$1::int*interval '1 day' ORDER BY created_at LIMIT 10000)",
				"DELETE FROM audit_events WHERE id IN (SELECT id FROM audit_events WHERE created_at<now()-$1::int*interval '1 day' ORDER BY created_at LIMIT 10000)",
				"DELETE FROM org_events WHERE id IN (SELECT id FROM org_events WHERE created_at<now()-$1::int*interval '1 day' ORDER BY created_at LIMIT 10000)",
			} {
				if _, err = db.ExecContext(ctx, query, days); err != nil {
					return err
				}
			}
		}
		_, err = db.ExecContext(ctx, `DELETE FROM paddle_inbox WHERE processed_at<now()-interval '90 days';
 UPDATE billing_accounts SET checkout_url=NULL,selection=NULL,attempt=NULL,reserved_until=NULL WHERE reserved_until<=now();
 DELETE FROM checkout_scopes WHERE attempt IN (SELECT attempt FROM checkout_scopes WHERE retired_at<now()-interval '90 days' ORDER BY retired_at LIMIT 10000) AND retired_at<now()-interval '90 days';
 DELETE FROM exports WHERE expires<=now();
DELETE FROM invitations WHERE expiry<=now();
DELETE FROM email_changes WHERE expires<=now();
DELETE FROM trusted_devices WHERE expires<=now();
DELETE FROM ceremonies WHERE expires<=now();
DELETE FROM api_keys WHERE expires<=now();
DELETE FROM movie_requests WHERE created_at<now()-interval '1 day';
DELETE FROM oauth_states WHERE expiry<=now();
DELETE FROM refresh_history WHERE deadline<=now();
DELETE FROM login_attempts WHERE started<now()-interval '1 day';
 DELETE FROM tokens WHERE expiry<=now()`)
		return err
	})
	return claimed && err == nil, err
}
