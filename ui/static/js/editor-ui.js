// Editor UI: popovers, slash menu, block menu, selection (bubble)
// toolbar, top toolbar, hover gutter and the shortcut cheat-sheet.
(function () {
	"use strict";

	var Ed = window.Ed;
	if (!Ed) return;
	var editor = Ed.editor;
	var sel = function () { return window.getSelection(); };
	var MOD = Ed.isMac ? "⌘" : "Ctrl";

	// ── Positioning ────────────────────────────────────────────────

	function rectOf(anchor) {
		if (!anchor) return Ed.selectionRect();
		return anchor.getBoundingClientRect ? anchor.getBoundingClientRect() : anchor;
	}

	Ed.selectionRect = function () {
		var r = Ed.range();
		if (r) {
			var rect = r.getBoundingClientRect();
			if (rect.width || rect.height) return rect;
			var node = r.startContainer.nodeType === 1 ? r.startContainer : r.startContainer.parentElement;
			if (node) return node.getBoundingClientRect();
		}
		return editor.getBoundingClientRect();
	};

	function place(el, rect, above) {
		el.style.visibility = "hidden";
		el.style.left = "0px";
		el.style.top = "0px";

		var w = el.offsetWidth, h = el.offsetHeight;
		var vw = window.innerWidth, vh = window.innerHeight;

		var left = rect.left + rect.width / 2 - w / 2;
		if (!above) left = rect.left;
		left = Math.max(8, Math.min(left, vw - w - 8));

		var top;
		if (above) {
			top = rect.top - h - 10;
			if (top < 8) top = rect.bottom + 10;
		} else {
			top = rect.bottom + 8;
			if (top + h > vh - 8) top = Math.max(8, rect.top - h - 8);
		}

		el.style.left = Math.round(left) + "px";
		el.style.top = Math.round(top) + "px";
		el.style.visibility = "";
	}

	// ── Popovers ───────────────────────────────────────────────────

	var pop = null;

	function closePopover() {
		if (pop) { pop.el.remove(); pop = null; }
	}

	Ed.closePopover = closePopover;

	function openPopover(anchor, content) {
		closePopover();
		closeMenu();

		var el = document.createElement("div");
		el.className = "popover";
		el.appendChild(content);
		el.addEventListener("mousedown", function (e) {
			if (!e.target.closest("input,textarea,select")) e.preventDefault();
		});

		document.body.appendChild(el);
		place(el, rectOf(anchor), false);
		pop = { el: el, anchor: anchor };

		return el;
	}

	// A small "type a value" popover (links, alt text, YouTube URL).
	Ed.askText = function (o) {
		var wrap = document.createElement("div");
		wrap.innerHTML = "<h4></h4>" +
			'<div class="popover-row"><input type="text" autocomplete="off" spellcheck="false">' +
			'<button class="button primary" type="button">OK</button></div>';

		wrap.querySelector("h4").textContent = o.title;

		var input = wrap.querySelector("input");
		input.value = o.value || "";
		input.placeholder = o.placeholder || "";

		if (o.hint) {
			var hint = document.createElement("p");
			hint.className = "hint";
			hint.textContent = o.hint;
			wrap.appendChild(hint);
		}

		(o.actions || []).forEach(function (a) {
			var b = document.createElement("button");
			b.type = "button";
			b.className = "button ghost" + (a.danger ? " danger" : "");
			b.textContent = a.label;
			b.style.marginTop = "0.5rem";
			b.addEventListener("click", a.onClick);
			wrap.appendChild(b);
		});

		openPopover(o.anchor, wrap);

		function submit() {
			var v = input.value.trim();
			if (!v && !o.allowEmpty) return;
			closePopover();
			Ed.restoreSel();
			o.onSubmit(v);
		}

		input.addEventListener("keydown", function (e) {
			if (e.key === "Enter") { e.preventDefault(); submit(); }
			else if (e.key === "Escape") { e.preventDefault(); closePopover(); Ed.restoreSel(); }
		});
		wrap.querySelector("button").addEventListener("click", submit);

		input.focus();
		input.select();
	};

	Ed.promptLink = function (anchor) {
		Ed.saveSel();
		var existing = Ed.linkAtSelection();

		Ed.askText({
			anchor: anchor,
			title: existing ? "Edit link" : "Add link",
			value: existing ? existing.getAttribute("href") : "",
			placeholder: "Paste or type a link",
			onSubmit: function (url) { Ed.setLink(url); },
			actions: existing ? [{ label: "Remove link", danger: true, onClick: function () { closePopover(); Ed.removeLink(); } }] : []
		});
	};

	Ed.on("request-link", function () { Ed.promptLink(); });

	var COLORS = ["gray", "brown", "orange", "yellow", "green", "blue", "purple", "pink", "red"];

	function colorPopover(anchor, kind) {
		Ed.saveSel();

		var wrap = document.createElement("div");
		var h = document.createElement("h4");
		h.textContent = kind === "c" ? "Text colour" : "Highlight";
		wrap.appendChild(h);

		var grid = document.createElement("div");
		grid.className = "swatches";

		var reset = document.createElement("button");
		reset.type = "button";
		reset.className = "swatch reset";
		reset.textContent = "None";
		reset.addEventListener("click", function () { closePopover(); Ed.applyClass(kind, ""); });
		grid.appendChild(reset);

		COLORS.forEach(function (name) {
			var b = document.createElement("button");
			b.type = "button";
			b.className = "swatch " + kind + "-" + name;
			b.setAttribute("aria-label", name);
			b.title = name;
			b.textContent = "A";
			b.addEventListener("click", function () { closePopover(); Ed.applyClass(kind, name); });
			grid.appendChild(b);
		});

		wrap.appendChild(grid);
		openPopover(anchor, wrap);
	}

	var FONTS = [
		["", "Default", ""], ["sans", "Sans-serif", "f-sans"],
		["serif", "Serif", "f-serif"], ["mono", "Monospace", "f-mono"],
		["vazir", "Vazirmatn (وزیرمتن)", "f-vazir"],
		["sahel", "Sahel (ساحل)", "f-sahel"], ["shabnam", "Shabnam (شبنم)", "f-shabnam"]
	];

	function fontAt(node) {
		var el = node && (node.nodeType === 1 ? node : node.parentElement);
		while (el && el !== editor) {
			var font = Array.from(el.classList).find(function (c) { return /^f-(sans|serif|mono|vazir|sahel|shabnam)$/.test(c); });
			if (font) return font.slice(2);
			el = el.parentElement;
		}
		return "";
	}

	function selectedFont() {
		var range = Ed.range();
		if (!range || !Ed.selInEditor()) return "";
		if (range.collapsed) return fontAt(range.startContainer);
		var found = new Set();
		var walker = document.createTreeWalker(editor, NodeFilter.SHOW_TEXT);
		while (walker.nextNode()) {
			var node = walker.currentNode;
			if (node.textContent.trim() && range.intersectsNode(node)) found.add(fontAt(node));
			if (found.size > 1) return null;
		}
		return found.size ? found.values().next().value : fontAt(range.startContainer);
	}

	function fontPopover(anchor) {
		Ed.saveSel();

		var wrap = document.createElement("div");
		wrap.innerHTML = "<h4>Font</h4>";

		var list = document.createElement("div");
		list.className = "font-options";

		var current = selectedFont();
		var hint = document.createElement("p");
		hint.className = "font-current";
		hint.textContent = current === null ? "Mixed fonts" : "Current: " + FONTS.find(function (f) { return f[0] === current; })[1];
		wrap.appendChild(hint);
		FONTS.forEach(function (o) {
			var b = document.createElement("button");
			b.type = "button";
			b.className = "menu-item " + o[2];
			b.classList.toggle("is-active", current === o[0]);
			b.dataset.font = o[0];
			b.setAttribute("aria-pressed", current === o[0] ? "true" : "false");
			b.textContent = o[1];
			if (current === o[0]) {
				var check = document.createElement("span");
				check.className = "font-check"; check.setAttribute("aria-hidden", "true"); check.textContent = "✓";
				b.appendChild(check);
			}
			b.addEventListener("click", function () { closePopover(); Ed.applyClass("f", o[0]); });
			list.appendChild(b);
		});

		wrap.appendChild(list);
		openPopover(anchor, wrap);
	}

	function libraryPopover(anchor) {
		Ed.saveSel();
		var wrap = document.createElement("div");
		wrap.innerHTML = '<h4>Media library</h4><p class="hint">Loading uploaded images…</p>';
		var p = openPopover(anchor, wrap);
		p.style.maxWidth = "min(24rem, 94vw)";

		fetch("/admin/media/list", { headers: { "Accept": "application/json" } })
			.then(function (res) { if (!res.ok) throw new Error(res.status); return res.json(); })
			.then(function (items) {
				if (!pop || pop.el !== p) return;
				wrap.innerHTML = "<h4>Media library</h4>";
				if (!items.length) {
					var empty = document.createElement("p");
					empty.className = "hint";
					empty.textContent = "No uploaded images yet.";
					wrap.appendChild(empty);
					return;
				}
				var grid = document.createElement("div");
				grid.className = "editor-library-grid";
				items.slice(0, 36).forEach(function (item) {
					var btn = document.createElement("button");
					btn.type = "button";
					btn.className = "library-pick-item";
					btn.title = item.key + " (" + item.size + ")";
					var img = document.createElement("img");
					img.src = item.url;
					img.alt = item.key;
					img.loading = "lazy";
					btn.appendChild(img);
					btn.addEventListener("click", function () {
						closePopover();
						Ed.insertImageURL(item.url);
					});
					grid.appendChild(btn);
				});
				wrap.appendChild(grid);
				place(p, rectOf(anchor), false);
			})
			.catch(function () {
				if (!pop || pop.el !== p) return;
				wrap.innerHTML = '<h4>Media library</h4><p class="hint">Could not load media library.</p>';
			});
	}

	function helpPopover(anchor) {
		var rows = [
			["Formatting"],
			[MOD + "+B / I / U", "Bold, italic, underline"],
			[MOD + "+Shift+X", "Strikethrough"],
			[MOD + "+E", "Inline code"],
			[MOD + "+K", "Add a link"],
			["Blocks"],
			["/", "Open the command menu"],
			[MOD + "+Alt+1/2/3", "Heading 1 / 2 / 3"],
			[MOD + "+Alt+0", "Plain text"],
			[MOD + "+Shift+7 / 8", "Numbered / bulleted list"],
			[MOD + "+Shift+↑ / ↓", "Move the block"],
			["Shift+Enter", "Line break inside a block"],
			["Markdown as you type"],
			["# ## ###  space", "Headings"],
			["- or 1.  space", "Lists"],
			["&gt;  space", "Quote"],
			["```  Enter", "Code block"],
			["---  Enter", "Divider"],
			["**bold** *italic*", "Inline formatting"],
			["~~strike~~ ==mark==", "Strikethrough, highlight"],
			["`code`", "Inline code"],
			["Anything else"],
			[MOD + "+S", "Save"],
			[MOD + "+Z / Shift+Z", "Undo / redo"],
			["Paste", "Markdown, links, screenshots"]
		];

		var dl = document.createElement("dl");
		dl.className = "shortcuts";
		rows.forEach(function (r) {
			if (r.length === 1) {
				var t = document.createElement("div");
				t.className = "shortcuts-title";
				t.textContent = r[0];
				dl.appendChild(t);
				return;
			}
			var dt = document.createElement("dt");
			dt.innerHTML = r[0];
			var dd = document.createElement("dd");
			dd.textContent = r[1];
			dl.appendChild(dt);
			dl.appendChild(dd);
		});

		var wrap = document.createElement("div");
		wrap.appendChild(dl);
		openPopover(anchor, wrap).style.maxWidth = "min(26rem, 94vw)";
	}

	// ── Menus (slash menu and block menu) ──────────────────────────

	var menu = null;

	function closeMenu() {
		if (menu) { menu.el.remove(); menu = null; }
	}

	function renderMenu() {
		var el = menu.el;
		el.innerHTML = "";

		if (!menu.items.length) {
			var none = document.createElement("div");
			none.className = "menu-empty";
			none.textContent = "No matches";
			el.appendChild(none);
			return;
		}

		var lastGroup = null;
		menu.items.forEach(function (it, i) {
			if (it.group && it.group !== lastGroup) {
				var t = document.createElement("div");
				t.className = "menu-title";
				t.textContent = it.group;
				el.appendChild(t);
				lastGroup = it.group;
			}

			var b = document.createElement("button");
			b.type = "button";
			b.className = "menu-item" + (i === menu.index ? " is-active" : "") + (it.danger ? " danger" : "");
			b.setAttribute("role", "option");
			if (it.ico) {
				var ico = document.createElement("span");
				ico.className = "ico";
				ico.textContent = it.ico;
				b.appendChild(ico);
			}
			var label = document.createElement("span");
			label.textContent = it.title;
			if (it.hint) {
				var small = document.createElement("small");
				small.textContent = it.hint;
				label.appendChild(small);
			}
			b.appendChild(label);
			b.addEventListener("mouseenter", function () { menu.index = i; highlight(); });
			b.addEventListener("click", function () { pick(i); });
			el.appendChild(b);
		});
	}

	function highlight() {
		Ed.$$(".menu-item", menu.el).forEach(function (b, i) {
			b.classList.toggle("is-active", i === menu.index);
			if (i === menu.index) b.scrollIntoView({ block: "nearest" });
		});
	}

	function pick(i) {
		var item = menu && menu.items[i];
		if (!item) return;
		var before = menu.beforeRun;
		closeMenu();
		if (before) before();
		item.run();
	}

	function openMenu(opts) {
		closeMenu();
		closePopover();

		var el = document.createElement("div");
		el.className = "menu";
		el.setAttribute("role", "listbox");
		el.addEventListener("mousedown", function (e) { e.preventDefault(); });
		document.body.appendChild(el);

		menu = { el: el, items: opts.items, index: 0, rect: opts.rect, slash: !!opts.slash, beforeRun: opts.beforeRun };
		renderMenu();
		place(el, opts.rect, false);
	}

	function setMenuItems(items) {
		menu.items = items;
		menu.index = 0;
		renderMenu();
		place(menu.el, menu.rect, false);
	}

	// Slash commands
	var COMMANDS = [
		{ group: "Basic blocks", id: "p", title: "Text", hint: "Plain paragraph", ico: "T", keys: "text paragraph plain p", run: function () { Ed.setBlockType("p"); } },
		{ group: "Basic blocks", id: "h1", title: "Heading 1", hint: "Big section title", ico: "H1", keys: "heading h1 title", run: function () { Ed.setBlockType("h1"); } },
		{ group: "Basic blocks", id: "h2", title: "Heading 2", hint: "Medium section title", ico: "H2", keys: "heading h2 subtitle", run: function () { Ed.setBlockType("h2"); } },
		{ group: "Basic blocks", id: "h3", title: "Heading 3", hint: "Small section title", ico: "H3", keys: "heading h3", run: function () { Ed.setBlockType("h3"); } },
		{ group: "Basic blocks", id: "ul", title: "Bulleted list", hint: "A simple list", ico: "•", keys: "bullet list ul unordered", run: function () { Ed.setBlockType("ul"); } },
		{ group: "Basic blocks", id: "ol", title: "Numbered list", hint: "A list with numbers", ico: "1.", keys: "number list ol ordered", run: function () { Ed.setBlockType("ol"); } },
		{ group: "Basic blocks", id: "todo", title: "To-do list", hint: "Track tasks with checkboxes", ico: "☑", keys: "todo task checklist checkbox", run: function () { Ed.setBlockType("todo"); } },
		{ group: "Basic blocks", id: "quote", title: "Quote", hint: "Pull a line out", ico: "❝", keys: "quote blockquote cite", run: function () { Ed.setBlockType("quote"); } },
		{ group: "Basic blocks", id: "callout", title: "Callout", hint: "Make a note stand out", ico: "💡", keys: "callout note tip info", run: function () { Ed.setBlockType("callout"); } },
		{ group: "Basic blocks", id: "toggle", title: "Toggle", hint: "Collapsible section", ico: "▸", keys: "toggle details collapse accordion", run: function () { Ed.setBlockType("toggle"); } },
		{ group: "Basic blocks", id: "pre", title: "Code", hint: "Monospaced code block", ico: "</>", keys: "code pre snippet", run: function () { Ed.setBlockType("pre"); } },
		{ group: "Basic blocks", id: "table", title: "Table", hint: "Rows and columns", ico: "⊞", keys: "table grid rows columns", run: function () { Ed.insertTable(); } },
		{ group: "Basic blocks", id: "divider", title: "Divider", hint: "A horizontal line", ico: "—", keys: "divider hr line separator", run: function () { Ed.insertDivider(); } },
		{ group: "Media", id: "image", title: "Image", hint: "Upload — resized and compressed for you", ico: "🖼", keys: "image picture photo upload", run: function () { Ed.pickFiles("image"); } },
		{ group: "Media", id: "library", title: "Media library", hint: "Reuse an uploaded image", ico: "🗂", keys: "library media reuse existing", run: function () { libraryPopover(menuRectForPrompt()); } },
		{ group: "Media", id: "gallery", title: "Gallery", hint: "Side-by-side images", ico: "⊞", keys: "gallery grid side by side images", run: function () { Ed.pickGallery(); } },
		{ group: "Media", id: "video", title: "Video", hint: "Upload an MP4 or WebM", ico: "▶", keys: "video movie mp4 upload", run: function () { Ed.pickFiles("video"); } },
		{ group: "Media", id: "youtube", title: "YouTube", hint: "Embed a video by link", ico: "YT", keys: "youtube embed video link", run: function () { Ed.promptYouTube(menuRectForPrompt()); } }
	];

	var lastMenuRect = null;
	function menuRectForPrompt() { return lastMenuRect || Ed.selectionRect(); }

	function filterCommands(q) {
		q = q.toLowerCase();
		if (!q) return COMMANDS;

		return COMMANDS.filter(function (c) {
			return c.title.toLowerCase().indexOf(q) === 0 || (" " + c.keys).indexOf(" " + q) !== -1;
		});
	}

	function detectSlash() {
		var s = sel();
		if (!s.isCollapsed || !Ed.selInEditor()) return null;

		var node = s.anchorNode;
		if (node.nodeType !== 3 || (node.parentElement && node.parentElement.closest("pre,code,figcaption"))) return null;

		var before = node.data.slice(0, s.anchorOffset);
		var m = /(?:^|\s|\u200B)\/([A-Za-z0-9]{0,12})$/.exec(before);
		if (!m) return null;

		return { node: node, start: before.length - m[1].length - 1, end: s.anchorOffset, query: m[1] };
	}

	function slashRect(ctx) {
		var r = document.createRange();
		r.setStart(ctx.node, ctx.start);
		r.setEnd(ctx.node, ctx.end);
		return r.getBoundingClientRect();
	}

	function removeSlashText(ctx) {
		var r = document.createRange();
		r.setStart(ctx.node, ctx.start);
		r.setEnd(ctx.node, ctx.end);
		r.deleteContents();

		var block = Ed.innerBlock(ctx.node) || Ed.topBlock(ctx.node);
		if (block && !block.firstChild) block.innerHTML = "<br>";
		if (block && block.tagName === "P" && !block.textContent.replace(/\u200B/g, "")) Ed.caretToStart(block);
	}

	function updateSlash() {
		var ctx = detectSlash();

		if (!ctx) {
			if (menu && menu.slash) closeMenu();
			return;
		}

		var items = filterCommands(ctx.query);
		var rect = slashRect(ctx);
		lastMenuRect = rect;

		if (!items.length) {
			if (menu && menu.slash) closeMenu();
			return;
		}

		if (!menu || !menu.slash) {
			openMenu({ items: items, rect: rect, slash: true });
		} else {
			menu.rect = rect;
			setMenuItems(items);
		}

		menu.beforeRun = function () {
			var fresh = detectSlash();
			removeSlashText(fresh || ctx);
		};
	}

	editor.addEventListener("input", function () { updateSlash(); });

	Ed.addKeyHandler(function (e) {
		if (!menu) return false;

		var n = menu.items.length;

		switch (e.key) {
			case "ArrowDown": if (n) { menu.index = (menu.index + 1) % n; highlight(); } return true;
			case "ArrowUp": if (n) { menu.index = (menu.index - 1 + n) % n; highlight(); } return true;
			case "Enter":
			case "Tab":
				if (!n) { closeMenu(); return false; }
				pick(menu.index);
				return true;
			case "Escape":
				closeMenu();
				return true;
		}

		return false;
	}, 1);

	// ── Block menu & hover gutter ──────────────────────────────────

	var wrap = document.getElementById("editor-wrap");
	var gutter = document.createElement("div");
	gutter.className = "gutter";
	gutter.setAttribute("contenteditable", "false");
	gutter.innerHTML =
		'<button type="button" data-g="add" aria-label="Add a block below" title="Add a block below">' + Ed.icon("plus") + "</button>" +
		'<button type="button" data-g="menu" aria-label="Block options" title="Block options">' + Ed.icon("grip") + "</button>";
	if (wrap) wrap.appendChild(gutter);

	var hoverBlock = null;
	var hideTimer = null;

	function cancelHide() {
		if (hideTimer) { clearTimeout(hideTimer); hideTimer = null; }
	}

	function scheduleHide() {
		cancelHide();
		hideTimer = setTimeout(function () { moveGutter(null); }, 140);
	}

	function blockAt(y) {
		var hit = null;
		Array.prototype.forEach.call(editor.children, function (c) {
			var r = c.getBoundingClientRect();
			if (y >= r.top - 4 && y <= r.bottom + 4) hit = c;
		});
		return hit;
	}

	function moveGutter(block) {
		hoverBlock = block;
		if (!block || !wrap) { gutter.classList.remove("is-visible"); return; }

		var top = block.getBoundingClientRect().top - wrap.getBoundingClientRect().top;
		gutter.style.top = Math.round(top + 2) + "px";
		gutter.classList.add("is-visible");
	}

	if (wrap) {
		wrap.addEventListener("mousemove", function (e) {
			cancelHide();
			if (e.target.closest && e.target.closest(".gutter")) return;
			var b = blockAt(e.clientY);
			if (b !== hoverBlock) moveGutter(b);
		});

		wrap.addEventListener("mouseleave", function (e) {
			if (e.relatedTarget && gutter.contains(e.relatedTarget)) return;
			scheduleHide();
		});
	}

	gutter.addEventListener("mouseenter", function () {
		cancelHide();
		if (hoverBlock) moveGutter(hoverBlock);
	});

	gutter.addEventListener("mouseleave", function (e) {
		if (e.relatedTarget && wrap && wrap.contains(e.relatedTarget)) return;
		scheduleHide();
	});

	gutter.addEventListener("mousedown", function (e) { e.preventDefault(); });

	var suppressNextGutterClick = false;
	var gripBtn = gutter.querySelector('[data-g="menu"]');
	if (gripBtn && wrap) {
		gripBtn.addEventListener("pointerdown", function (e) {
			var block = hoverBlock;
			if (!block || e.button !== 0) return;
			var startY = e.clientY;
			var dragging = false;
			var dropLine = null;
			var targetRef = null;
			var insertBefore = true;

			function onMove(ev) {
				if (!dragging && Math.abs(ev.clientY - startY) < 6) return;
				if (!dragging) {
					dragging = true;
					closeMenu();
					closePopover();
					block.classList.add("is-dragging-block");
					dropLine = document.createElement("div");
					dropLine.className = "drop-line";
					dropLine.setAttribute("data-ui", "");
					wrap.appendChild(dropLine);
				}

				var wrapRect = wrap.getBoundingClientRect();
				var best = null, before = true, bestDist = 1e9;
				Array.prototype.forEach.call(editor.children, function (c) {
					var r = c.getBoundingClientRect();
					var dTop = Math.abs(ev.clientY - r.top);
					var dBot = Math.abs(ev.clientY - r.bottom);
					if (dTop < bestDist) { bestDist = dTop; best = c; before = true; }
					if (dBot < bestDist) { bestDist = dBot; best = c; before = false; }
				});
				if (best) {
					targetRef = best;
					insertBefore = before;
					var br = best.getBoundingClientRect();
					var y = (before ? br.top : br.bottom) - wrapRect.top;
					dropLine.style.top = Math.round(y) + "px";
				}
			}

			function onUp() {
				window.removeEventListener("pointermove", onMove);
				window.removeEventListener("pointerup", onUp);
				window.removeEventListener("pointercancel", onUp);
				if (dropLine) dropLine.remove();
				block.classList.remove("is-dragging-block");
				if (dragging) {
					suppressNextGutterClick = true;
					setTimeout(function () { suppressNextGutterClick = false; }, 100);
					if (targetRef && targetRef !== block) {
						Ed.edit(function () {
							if (insertBefore) targetRef.before(block);
							else targetRef.after(block);
						});
						moveGutter(block);
					}
				}
			}

			window.addEventListener("pointermove", onMove);
			window.addEventListener("pointerup", onUp);
			window.addEventListener("pointercancel", onUp);
		});
	}

	gutter.addEventListener("click", function (e) {
		var btn = e.target.closest("[data-g]");
		var block = hoverBlock;
		if (!btn || !block) return;
		if (btn.dataset.g === "menu" && suppressNextGutterClick) return;

		if (btn.dataset.g === "add") {
			Ed.edit(function () {
				var target = block;
				var emptyP = block.tagName === "P" && !block.textContent.trim() && !block.querySelector("img,video");

				if (!emptyP) {
					target = Ed.newParagraph();
					block.after(target);
				}

				Ed.caretToStart(target);
			});

			var rect = Ed.selectionRect();
			lastMenuRect = rect;
			openMenu({ items: COMMANDS, rect: rect, slash: false });
			return;
		}

		blockMenu(block, btn);
	});

	function blockMenu(block, anchor) {
		var isObj = Ed.isObject(block);
		if (!isObj) Ed.caretToEnd(block); else Ed.selectObject(block);

		var items = [];
		if (!isObj) {
			COMMANDS.slice(0, 11).forEach(function (c) {
				items.push({ group: "Turn into", title: c.title, ico: c.ico, run: c.run });
			});
		}

		items.push(
			{ group: "Block", title: "Toggle RTL / LTR", ico: "⇄", run: function () { Ed.toggleDir(block); } },
			{ group: "Block", title: "Duplicate", ico: "⧉", run: function () { Ed.duplicateBlock(block); } },
			{ group: "Block", title: "Move up", ico: "↑", run: function () { Ed.moveBlock(block, -1); } },
			{ group: "Block", title: "Move down", ico: "↓", run: function () { Ed.moveBlock(block, 1); } },
			{ group: "Block", title: "Delete", ico: "✕", danger: true, run: function () { Ed.deleteBlock(block); } }
		);

		openMenu({ items: items, rect: anchor.getBoundingClientRect(), slash: false });
	}

	// ── Toolbars ───────────────────────────────────────────────────

	function act(name, anchor) {
		switch (name) {
			case "undo": Ed.undo(); break;
			case "redo": Ed.redo(); break;
			case "bold": case "italic": case "underline": case "strike": Ed.format(name); break;
			case "code": Ed.toggleCode(); break;
			case "link": Ed.promptLink(anchor); break;
			case "color": colorPopover(anchor, "c"); break;
			case "highlight": colorPopover(anchor, "bg"); break;
			case "font": fontPopover(anchor); break;
			case "dir": Ed.toggleDir(); break;
			case "image": Ed.pickFiles("image"); break;
			case "library": libraryPopover(anchor); break;
			case "video": Ed.pickFiles("video"); break;
			case "youtube": Ed.promptYouTube(anchor); break;
			case "table": Ed.insertTable(); break;
			case "divider": Ed.insertDivider(); break;
		}
	}

	var toolbar = document.getElementById("toolbar");
	var blockSelect = document.getElementById("block-type");

	if (toolbar) {
		toolbar.addEventListener("mousedown", function (e) {
			if (!e.target.closest("select")) { Ed.saveSel(); e.preventDefault(); }
		});

		toolbar.addEventListener("click", function (e) {
			var b = e.target.closest("[data-act]");
			if (b) act(b.dataset.act, b);
		});
	}

	if (blockSelect) {
		blockSelect.addEventListener("change", function () {
			var type = blockSelect.value;
			Ed.restoreSel();
			Ed.setBlockType(type);
		});
	}

	// The bubble toolbar that floats above selected text (mouse devices).
	var bubble = document.createElement("div");
	bubble.className = "bubble";
	bubble.hidden = true;
	bubble.innerHTML = [
		["bold", "bold", "Bold"], ["italic", "italic", "Italic"], ["underline", "underline", "Underline"],
		["strike", "strike", "Strikethrough"], ["code", "code", "Code"], ["link", "link", "Link"]
	].map(function (b) {
		return '<button type="button" data-act="' + b[0] + '" aria-label="' + b[2] + '" title="' + b[2] + '">' + Ed.icon(b[1]) + "</button>";
	}).join("") + '<span class="sep"></span>' + [
		["color", "color", "Text colour"], ["highlight", "highlight", "Highlight"], ["font", "font", "Font"]
	].map(function (b) {
		return '<button type="button" data-act="' + b[0] + '" aria-label="' + b[2] + '" title="' + b[2] + '">' + Ed.icon(b[1]) + "</button>";
	}).join("");
	document.body.appendChild(bubble);

	bubble.addEventListener("mousedown", function (e) { Ed.saveSel(); e.preventDefault(); });
	bubble.addEventListener("click", function (e) {
		var b = e.target.closest("[data-act]");
		if (b) act(b.dataset.act, b);
	});

	var fine = window.matchMedia("(pointer: fine)");
	var mouseDown = false;

	editor.addEventListener("mousedown", function () { mouseDown = true; bubble.hidden = true; });
	document.addEventListener("mouseup", function () {
		if (!mouseDown) return;
		mouseDown = false;
		setTimeout(refresh, 0);
	});

	function refreshBubble() {
		var s = sel();
		var show = fine.matches && !mouseDown && Ed.selInEditor() && !s.isCollapsed && !pop && !menu &&
			s.toString().trim() &&
			!(s.anchorNode.parentElement && s.anchorNode.parentElement.closest("pre,figcaption"));

		if (!show) { bubble.hidden = true; return; }

		bubble.hidden = false;
		place(bubble, Ed.range().getBoundingClientRect(), true);
	}

	// Floating table toolbar and code-language bar (kept outside #editor so
	// they never pollute serialized HTML).
	var tableBar = document.createElement("div");
	tableBar.className = "table-bar";
	tableBar.hidden = true;
	tableBar.innerHTML =
		'<button type="button" data-op="add-row">+Row</button>' +
		'<button type="button" data-op="del-row">-Row</button>' +
		'<button type="button" data-op="add-col">+Col</button>' +
		'<button type="button" data-op="del-col">-Col</button>' +
		'<button type="button" class="danger" data-op="del-table">Delete</button>';
	document.body.appendChild(tableBar);

	tableBar.addEventListener("mousedown", function (e) { Ed.saveSel(); e.preventDefault(); });
	tableBar.addEventListener("click", function (e) {
		var b = e.target.closest("[data-op]");
		if (!b) return;
		Ed.restoreSel();
		var s = sel();
		var n = s.anchorNode && (s.anchorNode.nodeType === 1 ? s.anchorNode : s.anchorNode.parentElement);
		var cell = n && n.closest("td,th");
		if (cell) Ed.tableOp(cell, b.dataset.op);
	});

	var codeBar = document.createElement("div");
	codeBar.className = "code-lang-bar";
	codeBar.hidden = true;
	var codeLangSelect = document.createElement("select");
	codeLangSelect.setAttribute("aria-label", "Code language");
	[
		["", "Plain text"], ["go", "Go"], ["javascript", "JavaScript"], ["typescript", "TypeScript"],
		["python", "Python"], ["bash", "Bash"], ["sql", "SQL"], ["html", "HTML"], ["css", "CSS"],
		["json", "JSON"], ["yaml", "YAML"], ["markdown", "Markdown"], ["rust", "Rust"], ["c", "C"], ["cpp", "C++"]
	].forEach(function (pair) {
		var opt = document.createElement("option");
		opt.value = pair[0];
		opt.textContent = pair[1];
		codeLangSelect.appendChild(opt);
	});
	codeBar.appendChild(codeLangSelect);
	document.body.appendChild(codeBar);

	var activePre = null;
	codeLangSelect.addEventListener("change", function () {
		if (activePre && editor.contains(activePre)) {
			Ed.setCodeLang(activePre, codeLangSelect.value);
		}
	});

	function refreshContextBars() {
		if (!Ed.selInEditor()) {
			tableBar.hidden = true;
			codeBar.hidden = true;
			activePre = null;
			return;
		}
		var n = sel().anchorNode;
		var el = n && (n.nodeType === 1 ? n : n.parentElement);
		var tbl = el && el.closest("table");
		if (tbl && editor.contains(tbl)) {
			tableBar.hidden = false;
			place(tableBar, tbl.getBoundingClientRect(), true);
		} else {
			tableBar.hidden = true;
		}

		var pre = el && el.closest("pre");
		if (pre && editor.contains(pre)) {
			activePre = pre;
			var code = pre.querySelector("code");
			var m = code && /\blanguage-([A-Za-z0-9_+-]+)\b/.exec(code.className || "");
			codeLangSelect.value = m ? m[1] : "";
			codeBar.hidden = false;
			var pr = pre.getBoundingClientRect();
			codeBar.style.left = Math.max(8, Math.round(pr.right - codeBar.offsetWidth - 6)) + "px";
			codeBar.style.top = Math.max(8, Math.round(pr.top + 6)) + "px";
		} else {
			codeBar.hidden = true;
			activePre = null;
		}
	}

	var queued = false;
	function refresh() {
		if (queued) return;
		queued = true;

		requestAnimationFrame(function () {
			queued = false;
			refreshBubble();
			refreshContextBars();
			refreshState();
		});
	}

	function refreshState() {
		var st = Ed.formatState();

		[toolbar, bubble].forEach(function (root) {
			if (!root) return;
			Ed.$$("[data-act]", root).forEach(function (b) {
				var a = b.dataset.act;
				if (a in st) b.classList.toggle("is-on", !!st[a]);
				if (a === "link") b.classList.toggle("is-on", st.link);
			});
		});

		if (toolbar) {
			var fontButton = Ed.$('[data-act="font"]', toolbar);
			if (fontButton && Ed.selInEditor()) {
				var font = selectedFont();
				fontButton.classList.toggle("is-on", !!font);
				fontButton.title = font === null ? "Font: mixed selection" : "Font: " + FONTS.find(function (f) { return f[0] === font; })[1];
			}
		}
		if (toolbar) {
			var undo = Ed.$('[data-act="undo"]', toolbar), redo = Ed.$('[data-act="redo"]', toolbar);
			if (undo) undo.disabled = !Ed.canUndo();
			if (redo) redo.disabled = !Ed.canRedo();
		}

		if (blockSelect && Ed.selInEditor()) {
			var t = Ed.blockType();
			if (t && t !== "object") blockSelect.value = t;
		}

		if (toolbar) {
			var dirBtn = Ed.$('[data-act="dir"]', toolbar);
			var cur = Ed.selInEditor() ? Ed.topBlock(sel().anchorNode) : null;
			if (dirBtn) dirBtn.classList.toggle("is-on", !!(cur && cur.getAttribute("dir") === "rtl"));
		}
	}

	Ed.on("selection", refresh);
	Ed.on("history", refresh);
	Ed.on("change", function () { refresh(); });
	window.addEventListener("scroll", function () { if (!bubble.hidden) refreshBubble(); }, { passive: true });
	window.addEventListener("resize", function () { closePopover(); closeMenu(); moveGutter(null); });

	var helpBtn = document.getElementById("help-btn");
	if (helpBtn) helpBtn.addEventListener("click", function () { helpPopover(helpBtn); });

	// ── Dismissing floating UI ─────────────────────────────────────

	document.addEventListener("mousedown", function (e) {
		if (pop && !pop.el.contains(e.target) && !(pop.anchor && pop.anchor.contains && pop.anchor.contains(e.target))) closePopover();
		if (menu && !menu.el.contains(e.target)) closeMenu();
	}, true);

	document.addEventListener("keydown", function (e) {
		if (e.key !== "Escape") return;
		if (pop) { closePopover(); Ed.restoreSel(); }
	});

	editor.addEventListener("blur", function () {
		setTimeout(function () {
			if (menu && menu.slash && document.activeElement !== editor) closeMenu();
		}, 120);
	});
})();
