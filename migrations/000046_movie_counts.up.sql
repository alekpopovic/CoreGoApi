-- Lock before taking the initial snapshot, including writes during installation.
DO $install$ BEGIN
LOCK TABLE movies IN SHARE ROW EXCLUSIVE MODE;
ALTER TABLE movie_revision ADD COLUMN total bigint NOT NULL DEFAULT 0 CHECK (total>=0);
UPDATE movie_revision SET total=(SELECT count(*) FROM movies);

CREATE FUNCTION count_movie_changes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='TRUNCATE' THEN
  UPDATE movie_revision SET total=0;
 ELSE
  UPDATE movie_revision SET total=total+(CASE TG_OP WHEN 'INSERT' THEN 1 ELSE -1 END)*(SELECT count(*) FROM changed);
 END IF;
 RETURN NULL;
END
$$;
CREATE TRIGGER movies_added AFTER INSERT ON movies REFERENCING NEW TABLE AS changed
 FOR EACH STATEMENT EXECUTE FUNCTION count_movie_changes();
CREATE TRIGGER movies_removed AFTER DELETE ON movies REFERENCING OLD TABLE AS changed
 FOR EACH STATEMENT EXECUTE FUNCTION count_movie_changes();
CREATE TRIGGER movies_cleared AFTER TRUNCATE ON movies FOR EACH STATEMENT EXECUTE FUNCTION count_movie_changes();
END $install$;
CREATE INDEX movies_year_id ON movies(year,id);
CREATE INDEX movies_title_id ON movies(title,id);
