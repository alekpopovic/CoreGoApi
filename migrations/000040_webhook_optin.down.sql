DELETE FROM deliveries WHERE channel='integration';
ALTER TABLE notification_prefs DROP COLUMN webhook;
