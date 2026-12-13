-- Append the new option so existing episodes and other units keep their values.
ALTER TABLE library_items
    MODIFY COLUMN unit ENUM('chapters','pages','episodes','percent','minutes') NOT NULL DEFAULT 'chapters';

ALTER TABLE library_updates
    MODIFY COLUMN unit ENUM('chapters','pages','episodes','percent','minutes') NOT NULL;
