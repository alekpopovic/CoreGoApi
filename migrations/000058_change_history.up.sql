CREATE TABLE change_history (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 subscription_id text NOT NULL REFERENCES subscriptions ON DELETE CASCADE,
 plan text NOT NULL, seats integer NOT NULL, due timestamptz NOT NULL, automatic boolean NOT NULL,
 state text NOT NULL, recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX change_history_subscription ON change_history(subscription_id,id DESC);
INSERT INTO change_history(subscription_id,plan,seats,due,automatic,state)
 SELECT subscription_id,plan,seats,due,automatic,state FROM plan_changes;
CREATE FUNCTION track_plan_changes() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 c plan_changes;
 outcome text;
BEGIN
 IF TG_OP='DELETE' THEN
  c:=OLD;
  SELECT CASE WHEN status='canceled' THEN 'canceled' WHEN c.state='submitted' AND provider_price=c.price AND seats=c.seats
    THEN 'confirmed' ELSE 'removed' END INTO outcome FROM subscriptions WHERE id=c.subscription_id;
  IF NOT FOUND THEN RETURN NULL; END IF;
 ELSE
  c:=NEW;
  outcome:=NEW.state;
 END IF;
 INSERT INTO change_history(subscription_id,plan,seats,due,automatic,state)
 VALUES (c.subscription_id,c.plan,c.seats,c.due,c.automatic,outcome);
 RETURN NULL;
END $$;
CREATE TRIGGER change_history_log AFTER INSERT OR UPDATE OR DELETE ON plan_changes FOR EACH ROW EXECUTE FUNCTION track_plan_changes();
