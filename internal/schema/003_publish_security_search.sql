-- Scheduled publishing, full-text search, login history, and admin settings.

ALTER TABLE posts ADD COLUMN publish_at DATETIME NULL AFTER published_at;
ALTER TABLE posts ADD INDEX posts_status_publish_idx (status, publish_at, id);
ALTER TABLE posts ADD FULLTEXT INDEX posts_fulltext (title, body);

CREATE TABLE IF NOT EXISTS login_events (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ip VARCHAR(64) NOT NULL,
    user_agent VARCHAR(255) NOT NULL DEFAULT '',
    success TINYINT(1) NOT NULL DEFAULT 0,
    reason VARCHAR(64) NOT NULL DEFAULT '',
    created DATETIME NOT NULL,
    PRIMARY KEY (id),
    INDEX login_events_created_idx (created)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS settings (
    k VARCHAR(64) NOT NULL,
    v TEXT NOT NULL,
    updated DATETIME NOT NULL,
    PRIMARY KEY (k)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
