DROP INDEX movies_title_id;
DROP INDEX movies_year_id;
DROP TRIGGER movies_cleared ON movies;
DROP TRIGGER movies_added ON movies;
DROP TRIGGER movies_removed ON movies;
DROP FUNCTION count_movie_changes();
ALTER TABLE movie_revision DROP COLUMN total;
