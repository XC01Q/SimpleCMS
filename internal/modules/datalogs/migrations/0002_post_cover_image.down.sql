-- Revert optional cover image column on datalog posts.
ALTER TABLE posts DROP COLUMN cover_image_id;
