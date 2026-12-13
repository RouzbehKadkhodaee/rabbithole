-- Books, films, podcasts, and projects with an append-only progress history.
CREATE TABLE library_items (
    id INT UNSIGNED NOT NULL AUTO_INCREMENT,
    kind ENUM('book','film','podcast','project') NOT NULL,
    title VARCHAR(200) NOT NULL,
    creator VARCHAR(160) NOT NULL DEFAULT '',
    cover_url VARCHAR(1000) NOT NULL DEFAULT '',
    status ENUM('active','finished','paused','abandoned') NOT NULL DEFAULT 'active',
    progress INT UNSIGNED NOT NULL DEFAULT 0,
    total INT UNSIGNED NOT NULL DEFAULT 0,
    unit ENUM('chapters','pages','episodes','percent') NOT NULL DEFAULT 'chapters',
    rating DECIMAL(2,1) NULL,
    public BOOLEAN NOT NULL DEFAULT TRUE,
    finished_at DATETIME NULL,
    created DATETIME NOT NULL,
    updated DATETIME NOT NULL,
    PRIMARY KEY (id),
    INDEX library_public_updated_idx (public, updated, id),
    INDEX library_kind_status_idx (kind, status, finished_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE library_updates (
    id INT UNSIGNED NOT NULL AUTO_INCREMENT,
    item_id INT UNSIGNED NOT NULL,
    body TEXT NOT NULL,
    progress INT UNSIGNED NOT NULL DEFAULT 0,
    total INT UNSIGNED NOT NULL DEFAULT 0,
    unit ENUM('chapters','pages','episodes','percent') NOT NULL,
    status ENUM('active','finished','paused','abandoned') NOT NULL,
    rating DECIMAL(2,1) NULL,
    public BOOLEAN NOT NULL DEFAULT TRUE,
    spoiler BOOLEAN NOT NULL DEFAULT FALSE,
    created DATETIME NOT NULL,
    PRIMARY KEY (id),
    INDEX library_updates_item_idx (item_id, public, created, id),
    CONSTRAINT library_updates_item_fk FOREIGN KEY (item_id) REFERENCES library_items(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
