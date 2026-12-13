-- Optional author-written introduction shown beneath a post's title.
ALTER TABLE posts ADD COLUMN intro VARCHAR(400) NOT NULL DEFAULT '' AFTER title;

-- Include the introduction in full-text post search.
ALTER TABLE posts DROP INDEX posts_fulltext,
    ADD FULLTEXT INDEX posts_fulltext (title, intro, body);
