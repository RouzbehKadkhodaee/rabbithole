-- Server-side post history: a snapshot of title, intro, slug, body and
-- tags is stored before every explicit save, so any edit can be undone
-- from the admin. The newest 20 revisions per post are kept.
CREATE TABLE IF NOT EXISTS post_revisions (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    post_id INT UNSIGNED NOT NULL,
    title VARCHAR(200) NOT NULL,
    intro VARCHAR(400) NOT NULL DEFAULT '',
    slug VARCHAR(191) NOT NULL,
    body MEDIUMTEXT NOT NULL,
    tags VARCHAR(600) NOT NULL DEFAULT '',
    created DATETIME NOT NULL,
    PRIMARY KEY (id),
    INDEX post_revisions_post_idx (post_id, id),
    CONSTRAINT post_revisions_post_fk FOREIGN KEY (post_id) REFERENCES posts (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;