-- Demo content for local visual review only. Not part of the schema.
-- WARNING: deletes all posts/tags/library rows in the target database.
-- Never run this against a database holding real content.
-- Usage: mysql -u root snippetbox_test < scripts/seed-demo.sql

DELETE FROM post_tags;
DELETE FROM library_updates;
DELETE FROM library_items;
DELETE FROM posts;
DELETE FROM tags;

INSERT INTO posts (title, intro, slug, body, status, created, updated, published_at) VALUES
('Why I Keep a Commonplace Book', 'Notes on keeping a public notebook of half-thoughts, borrowed ideas, and small discoveries.',
 'commonplace-book',
 '<h2>Why write into the void?</h2><p>A commonplace book is a personal index: quotes worth keeping, ideas worth returning to, questions worth asking again later. It is the oldest form of social network — a quiet one.</p><h2>What goes in</h2><p>Three things, roughly: <strong>observations</strong> from reading, <strong>questions</strong> that refused to leave me alone, and <strong>small experiments</strong> with code, language, or habit.</p><h2>Why make it public?</h2><p>Because publishing changes the texture of thinking. A note nobody will read is a diary entry; a note somebody might read is an argument with the future.</p><ul><li>Start ugly.</li><li>Link generously.</li><li>Revise in public.</li></ul>',
 'published', '2026-11-02 09:00:00', '2026-11-02 09:00:00', '2026-11-02 09:00:00'),

('Go Concurrency, One Goroutine at a Time', 'A slow walkthrough of channels, cancellation, and the small mistakes that bite.',
 'go-concurrency-goroutines',
 '<h2>The shape of a problem</h2><p>Concurrency is not parallelism. A single goroutine waiting on a channel is still doing concurrency work — the machine is idle, the mind is not.</p><h3>Channels as promises</h3><p>A channel is a promise about the future: <em>this value will arrive</em>. Select is the grammar we use to negotiate between promises.</p><h3>Cancellation</h3><p>Every goroutine that can block deserves a done channel. Leaks are patient; so are we.</p><pre><code class="language-go">ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)\ndefer cancel()</code></pre><h2>What I keep re-learning</h2><p>That the easy part is spawning work, and the hard part is stopping it.</p>',
 'published', '2026-11-20 14:30:00', '2026-11-21 08:10:00', '2026-11-20 14:30:00'),

('یادداشتی دربارهٔ خواندن', 'چرا خواندنِ آهسته، کتابخانهٔ شخصی را به باغچه تبدیل می‌کند.',
 'yadadashti-darbareye-khandan',
 '<h2>خواندنِ آهسته</h2><p>کتاب را مثل یک باغچه نگه دارید، نه مثل یک انبار. هر کتابی که می‌خوانید، دانه‌ای است که جایی در ذهن ریشه می‌دواند.</p><h2>یادداشت‌های حاشیه‌ای</h2><p>نوشتن در حاشیهٔ کتاب، گفت‌وگو با نویسنده است. کتابخانهٔ شخصی بدون حاشیه‌نویسی، کتابفروشی است نه باغ.</p><h2>دوباره خواندن</h2><p>همین کتاب را دوباره بخوانید. نسخهٔ جدیدی از کتاب را نه، نسخهٔ جدیدی از خودتان را پیدا می‌کنید.</p>',
 'published', '2026-12-01 10:15:00', '2026-12-01 10:15:00', '2026-12-01 10:15:00'),

('Shelf Notes: Three Books in December', 'Short impressions of what I finished this month.',
 'shelf-notes-december',
 '<h2>On finishing slowly</h2><p>Three books, none of them rushed. The shelf is a timeline of attention, not a trophy wall.</p><blockquote>Read what you love until you love to read what is good for you. — attributed to many, owned by no one</blockquote><p>Next month: two novels and a stubborn mathematics book.</p>',
 'published', '2026-12-08 19:00:00', '2026-12-08 19:00:00', '2026-12-08 19:00:00'),

('A draft about drafts', 'This one is not ready. Neither are most things worth reading.',
 'a-draft-about-drafts',
 '<p>Somewhere between the first paragraph and the tenth revision is the piece that wants to exist.</p>',
 'draft', '2026-12-10 12:00:00', '2026-12-10 12:00:00', NULL),

('An archived experiment', 'Kept for the history of the blog.',
 'archived-experiment',
 '<p>An early layout experiment, archived rather than deleted.</p>',
 'archived', '2026-10-01 08:00:00', '2026-10-15 08:00:00', '2026-10-01 08:00:00');

INSERT INTO tags (id, name, slug) VALUES (1, 'writing', 'writing'), (2, 'go', 'go'), (3, 'books', 'books'), (4, 'خواندن', 'khandan');

INSERT INTO post_tags (post_id, tag_id)
SELECT p.id, t.id FROM posts p, tags t
WHERE (p.slug, t.slug) IN (
  ('commonplace-book', 'writing'),
  ('go-concurrency-goroutines', 'go'),
  ('yadadashti-darbareye-khandan', 'khandan'),
  ('yadadashti-darbareye-khandan', 'books'),
  ('shelf-notes-december', 'books'),
  ('a-draft-about-drafts', 'writing'),
  ('archived-experiment', 'writing')
);

INSERT INTO library_items (kind, title, creator, status, progress, total, unit, rating, public, finished_at, created, updated) VALUES
 ('book', 'The Left Hand of Darkness', 'Ursula K. Le Guin', 'finished', 0, 0, 'chapters', 4.5, 1, '2026-11-28 12:00:00', '2026-11-10 09:00:00', '2026-11-28 12:00:00'),
 ('book', 'A Game of Names', 'fictional author', 'active', 12, 40, 'chapters', NULL, 1, NULL, '2026-12-01 09:00:00', '2026-12-09 21:00:00'),
 ('film', 'Perfect Days', 'Wim Wenders', 'finished', 0, 0, 'chapters', 4.0, 1, '2026-12-05 20:00:00', '2026-12-05 20:00:00', '2026-12-05 20:00:00'),
 ('project', 'Commonplace book v2', '', 'active', 3, 10, 'chapters', NULL, 1, NULL, '2026-11-25 09:00:00', '2026-12-10 09:00:00'),
 ('podcast', 'Slow Reading', 'various', 'active', 8, 12, 'episodes', NULL, 0, NULL, '2026-11-20 09:00:00', '2026-12-02 09:00:00');

INSERT INTO library_updates (item_id, body, progress, total, unit, status, rating, public, spoiler, created)
SELECT li.id, u.body, u.progress, u.total, u.unit, u.status, u.rating, 1, 0, u.created
FROM library_items li
JOIN (
  SELECT 'The Left Hand of Darkness' AS title, 'Finished. The ambiguity at the end is the point.' AS body, 0 AS progress, 0 AS total, 'chapters' AS unit, 'finished' AS status, 4.5 AS rating, '2026-11-28 12:00:00' AS created
  UNION ALL SELECT 'The Left Hand of Darkness', 'Halfway — the Gethenian chapters are the best thing in it.', 12, 20, 'chapters', 'active', NULL, '2026-11-20 12:00:00'
  UNION ALL SELECT 'A Game of Names', 'Started. Prologue does heavy lifting.', 3, 40, 'chapters', 'active', NULL, '2026-12-05 12:00:00'
  UNION ALL SELECT 'Perfect Days', 'Quiet film. The toilet-sink sequence lives with you.', 0, 0, 'chapters', 'finished', 4.0, '2026-12-05 20:00:00'
  UNION ALL SELECT 'Commonplace book v2', 'Rebuilt the tag pages; typography next.', 5, 10, 'chapters', 'active', NULL, '2026-12-10 09:00:00'
) u ON u.title = li.title;