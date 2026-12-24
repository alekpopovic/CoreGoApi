ALTER TABLE invitations ADD COLUMN seat_requested boolean NOT NULL DEFAULT false;
CREATE INDEX requested_seats ON invitations(org_id,expiry) WHERE seat_requested;
CREATE FUNCTION required_seats(team bigint) RETURNS integer LANGUAGE sql STABLE AS $$
 SELECT ((SELECT count(*) FROM members WHERE org_id=team) +
 (SELECT count(*) FROM invitations WHERE org_id=team AND seat_requested AND expiry>now()))::integer
$$;
