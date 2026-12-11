-- 7-language i18n translation group links on posts & constructs
ALTER TABLE posts ADD COLUMN translation_group TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_posts_translation_group ON posts(translation_group);

ALTER TABLE constructs ADD COLUMN lang TEXT NOT NULL DEFAULT '';
ALTER TABLE constructs ADD COLUMN translation_group TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_constructs_translation_group ON constructs(translation_group);
