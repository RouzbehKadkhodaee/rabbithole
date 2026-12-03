// Editor core: shared state, selection helpers, undo history,
// normalization and (de)serialization. Plain JavaScript, no libraries.
//
// The editor stores clean HTML. Everything that exists only while
// editing (selection outlines, resize handles, upload spinners) is
// stripped by stripUI() before saving or taking an undo snapshot.
(function () {
	"use strict";

	var form = document.getElementById("post-editor");
	var editor = document.getElementById("editor");
	if (!form || !editor) return;

	var bus = new EventTarget();

	var Ed = window.Ed = {
		form: form,
		editor: editor,
		bodyField: document.getElementById("body-field"),
		csrf: form.querySelector('input[name="_csrf"]').value,
		postId: Number(form.dataset.postId) || 0,
		status: form.dataset.status || "",
		selected: null, // the selected "object" block (image, video, embed, divider)

		$: function (s, r) { return (r || document).querySelector(s); },
		$$: function (s, r) { return Array.prototype.slice.call((r || document).querySelectorAll(s)); },
		on: function (name, fn) { bus.addEventListener(name, function (e) { fn(e.detail); }); },
		emit: function (name, detail) { bus.dispatchEvent(new CustomEvent(name, { detail: detail })); },
		esc: function (s) {
			return String(s).replace(/[&<>"']/g, function (c) {
				return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
			});
		},
		icon: function (name) { return '<svg class="i"><use href="#i-' + name + '"/></svg>'; },
		mod: function (e) { return e.metaKey || e.ctrlKey; },
		isMac: /Mac|iPhone|iPad/.test(navigator.platform)
	};

	var OBJECT_SELECTOR = "figure.media, .embed, hr, .gallery";
	var BLOCK_TAGS = ["P", "H1", "H2", "H3", "H4", "UL", "OL", "BLOCKQUOTE", "PRE", "HR", "FIGURE", "ASIDE", "TABLE", "DETAILS"];

	Ed.isObject = function (el) {
		return !!(el && el.nodeType === 1 && el.matches(OBJECT_SELECTOR));
	};

	Ed.newParagraph = function () {
		var p = document.createElement("p");
		p.innerHTML = "<br>";
		return p;
	};

	Ed.isEmptyParagraph = function (el) {
		return !!(el && el.tagName === "P" &&
			!el.textContent.replace(/[\u200B\u00a0]/g, "").trim() &&
			!el.querySelector("img,video,iframe,hr,table,details"));
	};

	// ── Selection helpers ──────────────────────────────────────────

	Ed.selInEditor = function () {
		var s = window.getSelection();
		return s.rangeCount > 0 && editor.contains(s.anchorNode) && editor.contains(s.focusNode);
	};

	// The direct child of the editor that holds a node.
	Ed.topBlock = function (node) {
		if (!node || node === editor || !editor.contains(node)) return null;
		while (node.parentNode !== editor) node = node.parentNode;
		return node;
	};

	// The nearest text-holding block (paragraph, heading, list item…).
	Ed.innerBlock = function (node) {
		var el = node && (node.nodeType === 1 ? node : node.parentElement);
		var hit = el && el.closest("p,h1,h2,h3,h4,li,pre,figcaption,td,th,summary");
		return hit && editor.contains(hit) ? hit : null;
	};

	Ed.capture = function () {
		var s = window.getSelection();
		if (!Ed.selInEditor()) return null;
		return { a: s.anchorNode, ao: s.anchorOffset, f: s.focusNode, fo: s.focusOffset };
	};

	Ed.reapply = function (c) {
		if (!c) return;
		try { window.getSelection().setBaseAndExtent(c.a, c.ao, c.f, c.fo); } catch (e) { /* node was replaced */ }
	};

	var savedRange = null;

	Ed.saveSel = function () {
		if (Ed.selInEditor()) savedRange = window.getSelection().getRangeAt(0).cloneRange();
	};

	Ed.restoreSel = function () {
		// A live selection inside the editor is always newer than the
		// saved copy, which is only updated asynchronously.
		if (Ed.selInEditor() && editor.contains(document.activeElement)) return;

		editor.focus({ preventScroll: true });
		if (savedRange) {
			var s = window.getSelection();
			s.removeAllRanges();
			s.addRange(savedRange);
		}
	};

	// The top-level block where the caret last was, even if focus has
	// since moved to a file dialog or popover.
	Ed.savedTopBlock = function () {
		return savedRange ? Ed.topBlock(savedRange.startContainer) : null;
	};

	Ed.range = function () {
		return Ed.selInEditor() ? window.getSelection().getRangeAt(0) : null;
	};

	Ed.placeCaret = function (node, offset) {
		var r = document.createRange();
		r.setStart(node, offset);
		r.collapse(true);
		var s = window.getSelection();
		s.removeAllRanges();
		s.addRange(r);
		savedRange = r.cloneRange();
	};

	Ed.caretToStart = function (el) {
		var walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
		var t = walker.nextNode();
		if (t) Ed.placeCaret(t, 0); else Ed.placeCaret(el, 0);
	};

	Ed.caretToEnd = function (el) {
		var last = el;
		while (last.lastChild) last = last.lastChild;
		if (last.nodeType === 3) Ed.placeCaret(last, last.length);
		else if (last.nodeName === "BR" && last.parentNode) Ed.placeCaret(last.parentNode, Array.prototype.indexOf.call(last.parentNode.childNodes, last));
		else Ed.placeCaret(last, 0);
	};

	function textBetween(el, atStart) {
		var s = window.getSelection();
		if (!s.rangeCount) return "";
		var r = document.createRange();
		r.selectNodeContents(el);
		if (atStart) r.setEnd(s.anchorNode, s.anchorOffset); else r.setStart(s.anchorNode, s.anchorOffset);
		var frag = r.cloneContents();
		if (frag.querySelector && frag.querySelector("img,video,iframe,hr")) return "x";
		return r.toString().replace(/\u200B/g, "");
	}

	Ed.caretAtStart = function (el) { return window.getSelection().isCollapsed && textBetween(el, true) === ""; };
	Ed.caretAtEnd = function (el) { return window.getSelection().isCollapsed && textBetween(el, false) === ""; };

	// Replace an element by another, moving its children and keeping the
	// caret where it was.
	Ed.swap = function (oldEl, newEl) {
		var c = Ed.capture();
		while (oldEl.firstChild) newEl.appendChild(oldEl.firstChild);
		oldEl.replaceWith(newEl);
		if (c) {
			var fix = function (n) { return n === oldEl ? newEl : n; };
			Ed.reapply({ a: fix(c.a), ao: c.ao, f: fix(c.f), fo: c.fo });
		}
		return newEl;
	};

	Ed.unwrap = function (el) {
		var parent = el.parentNode;
		if (!parent) return;
		while (el.firstChild) parent.insertBefore(el.firstChild, el);
		parent.removeChild(el);
	};

	document.addEventListener("selectionchange", function () {
		Ed.saveSel();
		Ed.emit("selection");
	});

	// ── Cleaning ───────────────────────────────────────────────────

	// Remove everything that exists only while editing.
	Ed.stripUI = function (root) {
		Ed.$$("[data-ui]", root).forEach(function (n) { n.remove(); });
		Ed.$$("[data-uploading]", root).forEach(function (n) { n.remove(); });
		Ed.$$("[data-dir-manual]", root).forEach(function (n) { n.removeAttribute("data-dir-manual"); });
		Ed.$$(".is-selected, .is-active-empty, .is-uploading, .is-dragging-block", root).forEach(function (n) {
			n.classList.remove("is-selected", "is-active-empty", "is-uploading", "is-dragging-block");
			if (!n.getAttribute("class")) n.removeAttribute("class");
		});
	};

	// Chrome copies computed styles when it merges blocks; drop them.
	Ed.cleanStyles = function () {
		Ed.$$("[style]", editor).forEach(function (n) {
			if (!n.hasAttribute("data-keep-style")) n.removeAttribute("style");
		});
		Ed.$$("font", editor).forEach(function (n) {
			var c = Ed.capture();
			Ed.unwrap(n);
			Ed.reapply(c);
		});
	};

	// Make sure the document is a clean list of blocks.
	Ed.normalizeBlocks = function () {
		var c = Ed.capture();
		var changed = false;
		var run = null;

		Array.prototype.slice.call(editor.childNodes).forEach(function (node) {
			if (node.nodeType === 8) { node.remove(); return; }

			if (node.nodeType === 1 && node.tagName === "DIV" && !node.classList.contains("embed")) {
				Ed.swap(node, document.createElement("p"));
				changed = true;
				run = null;
				return;
			}

			if (node.nodeType === 1 && (BLOCK_TAGS.indexOf(node.tagName) !== -1 || node.classList.contains("embed"))) {
				run = null;
				return;
			}

			if (node.nodeType === 3 && !node.data.trim() && !run) { node.remove(); return; }

			if (!run) {
				run = document.createElement("p");
				node.parentNode.insertBefore(run, node);
				changed = true;
			}
			run.appendChild(node);
		});

		if (!editor.firstChild) {
			editor.appendChild(Ed.newParagraph());
			changed = true;
		}

		if (changed) Ed.reapply(c);
		return changed;
	};

	Ed.updateEmpty = function () {
		var only = editor.children.length === 1 && editor.firstElementChild.tagName === "P";
		var empty = only && !editor.textContent.replace(/\u200B/g, "").trim() && !editor.querySelector("img,video,iframe");
		editor.dataset.empty = empty ? "true" : "false";
	};

	Ed.updateActiveEmpty = function () {
		Ed.$$(".is-active-empty", editor).forEach(function (n) {
			n.classList.remove("is-active-empty");
			if (!n.getAttribute("class")) n.removeAttribute("class");
		});
		if (!Ed.selInEditor() || !window.getSelection().isCollapsed) return;

		var b = Ed.topBlock(window.getSelection().anchorNode);
		if (b && b.nodeType === 1 && /^(P|H1|H2|H3)$/.test(b.tagName) &&
			!b.textContent.replace(/\u200B/g, "") && !b.querySelector("img,video,iframe")) {
			b.classList.add("is-active-empty");
		}
	};

	// Promote lone images and videos to <figure>, make objects
	// non-editable and give every figure an editable caption.
	Ed.decorate = function (root) {
		Ed.$$("p > img, p > video", root).forEach(function (m) {
			var p = m.parentElement;
			if (p.parentElement !== root) return;
			var alone = Array.prototype.every.call(p.childNodes, function (n) {
				return n === m || (n.nodeType === 3 && !n.data.trim()) || n.nodeName === "BR";
			});
			if (!alone) return;
			var fig = document.createElement("figure");
			fig.className = "media a-center";
			fig.appendChild(m);
			p.replaceWith(fig);
		});

		Array.prototype.slice.call(root.children).forEach(function (el) {
			if (el.tagName === "IMG" || el.tagName === "VIDEO") {
				var fig = document.createElement("figure");
				fig.className = "media a-center";
				el.replaceWith(fig);
				fig.appendChild(el);
			}
		});

		Ed.$$("figure", root).forEach(function (fig) {
			fig.classList.add("media");
			if (!/\ba-(left|center|right)\b/.test(fig.className)) fig.classList.add("a-center");
			fig.setAttribute("contenteditable", "false");

			var cap = fig.querySelector("figcaption");
			if (!cap) { cap = document.createElement("figcaption"); fig.appendChild(cap); }
			cap.setAttribute("contenteditable", "true");
		});

		Ed.$$(".gallery", root).forEach(function (g) {
			g.setAttribute("contenteditable", "false");
		});
		Ed.$$("details", root).forEach(function (d) {
			d.setAttribute("open", "");
			if (!d.querySelector("summary")) {
				var sum = document.createElement("summary");
				sum.innerHTML = "<br>";
				d.prepend(sum);
			}
			if (d.children.length < 2) {
				d.appendChild(Ed.newParagraph());
			}
		});
		Ed.$$(".embed", root).forEach(function (e) { e.setAttribute("contenteditable", "false"); });
		Ed.$$("video", root).forEach(function (v) { v.setAttribute("controls", ""); v.setAttribute("preload", "metadata"); });
		Ed.$$("img", root).forEach(function (i) { i.setAttribute("draggable", "false"); });
	};

	// ── Serialization ──────────────────────────────────────────────

	function retag(el, tag) {
		var n = document.createElement(tag);
		while (el.firstChild) n.appendChild(el.firstChild);
		el.replaceWith(n);
	}

	Ed.serialize = function () {
		var c = editor.cloneNode(true);
		Ed.stripUI(c);

		Ed.$$("[contenteditable]", c).forEach(function (n) { n.removeAttribute("contenteditable"); });
		Ed.$$("details[open]", c).forEach(function (n) { n.removeAttribute("open"); });
		Ed.$$("[style]", c).forEach(function (n) { n.removeAttribute("style"); });
		Ed.$$("[draggable]", c).forEach(function (n) { n.removeAttribute("draggable"); });
		Ed.$$("img[loading], img[decoding]", c).forEach(function (n) { n.removeAttribute("loading"); n.removeAttribute("decoding"); });
		Ed.$$("font", c).forEach(Ed.unwrap);
		Ed.$$("b", c).forEach(function (n) { retag(n, "strong"); });
		Ed.$$("i", c).forEach(function (n) { retag(n, "em"); });
		Ed.$$("strike", c).forEach(function (n) { retag(n, "s"); });
		Ed.$$("span:not([class])", c).forEach(Ed.unwrap);
		Ed.$$("[class='']", c).forEach(function (n) { n.removeAttribute("class"); });
		Ed.$$("figcaption", c).forEach(function (cap) { if (!cap.textContent.trim()) cap.remove(); });

		var html = c.innerHTML.replace(/\u200B/g, "");
		html = html.replace(/(?:<p>(?:<br>|\s)*<\/p>\s*)+$/, "");

		return html.trim();
	};

	// A copy of the live DOM without transient UI, used for undo.
	function snapshotHTML() {
		var c = editor.cloneNode(true);
		Ed.stripUI(c);
		return c.innerHTML;
	}

	Ed.load = function (html) {
		editor.innerHTML = html && html.trim() ? html : "<p><br></p>";
		Ed.decorate(editor);
		Ed.normalizeBlocks();
		Ed.updateEmpty();
	};

	Ed.isBlank = function () {
		return !Ed.serialize();
	};

	Ed.stats = function () {
		var text = editor.textContent.replace(/\u200B/g, " ").trim();
		var words = text ? text.split(/\s+/).length : 0;
		return { words: words, minutes: Math.max(1, Math.ceil(words / 220)) };
	};

	// ── Undo / redo ────────────────────────────────────────────────
	//
	// The browser's own undo cannot see our custom edits (block
	// conversions, resizes, uploads), so the editor keeps its own stack
	// of snapshots. Typing is grouped into one step per pause.

	var hist = { stack: [], idx: -1, timer: null };

	function nodePath(node) {
		var path = [];
		while (node && node !== editor) {
			path.unshift(Array.prototype.indexOf.call(node.parentNode.childNodes, node));
			node = node.parentNode;
		}
		return path;
	}

	function nodeAt(path) {
		var n = editor;
		for (var i = 0; i < path.length; i++) {
			n = n.childNodes[path[i]];
			if (!n) return null;
		}
		return n;
	}

	function pathSel() {
		if (!Ed.selInEditor()) return null;
		var s = window.getSelection();
		return { a: nodePath(s.anchorNode), ao: s.anchorOffset, f: nodePath(s.focusNode), fo: s.focusOffset };
	}

	function applyPathSel(p) {
		if (!p) return false;
		var a = nodeAt(p.a), f = nodeAt(p.f);
		if (!a || !f) return false;
		try {
			window.getSelection().setBaseAndExtent(a, Math.min(p.ao, a.nodeType === 3 ? a.length : a.childNodes.length),
				f, Math.min(p.fo, f.nodeType === 3 ? f.length : f.childNodes.length));
			return true;
		} catch (e) { return false; }
	}

	Ed.checkpoint = function () {
		clearTimeout(hist.timer);
		// HTML snapshots merge adjacent text nodes when parsed again.
		// Normalize before saving paths so undo can restore the selection.
		editor.normalize();
		Ed.saveSel();
		var html = snapshotHTML();
		var top = hist.stack[hist.idx];

		if (top && top.html === html) { top.sel = pathSel() || top.sel; return; }

		hist.stack.length = hist.idx + 1;
		hist.stack.push({ html: html, sel: pathSel() });
		hist.idx = hist.stack.length - 1;

		if (hist.stack.length > 200) { hist.stack.shift(); hist.idx--; }
		Ed.emit("history");
	};

	Ed.scheduleCheckpoint = function () {
		clearTimeout(hist.timer);
		hist.timer = setTimeout(Ed.checkpoint, 450);
	};

	function restore(state) {
		editor.innerHTML = state.html;
		Ed.selected = null;
		Ed.emit("deselect");
		Ed.normalizeBlocks();
		Ed.updateEmpty();
		editor.focus({ preventScroll: true });
		if (!applyPathSel(state.sel)) Ed.caretToEnd(editor.lastElementChild || editor);
		Ed.saveSel();
		Ed.updateActiveEmpty();
		Ed.emit("change", { fromHistory: true });
		Ed.emit("history");
	}

	Ed.undo = function () {
		Ed.checkpoint();
		if (hist.idx <= 0) return;
		hist.idx--;
		restore(hist.stack[hist.idx]);
	};

	Ed.redo = function () {
		if (hist.idx >= hist.stack.length - 1) return;
		hist.idx++;
		restore(hist.stack[hist.idx]);
	};

	Ed.canUndo = function () { return hist.idx > 0 || (hist.idx === 0 && snapshotHTML() !== hist.stack[0].html); };
	Ed.canRedo = function () { return hist.idx < hist.stack.length - 1; };

	// Key handlers run in priority order (lowest first). A handler returns
	// true when it handled the key, "native" to let the browser act and
	// stop the chain, or anything else to pass the key on.
	var keyHandlers = [];

	Ed.addKeyHandler = function (fn, priority) {
		keyHandlers.push({ fn: fn, p: priority || 50 });
		keyHandlers.sort(function (a, b) { return a.p - b.p; });
	};

	editor.addEventListener("keydown", function (e) {
		if (e.isComposing) return;

		for (var i = 0; i < keyHandlers.length; i++) {
			var result = keyHandlers[i].fn(e);
			if (result === true) { e.preventDefault(); return; }
			if (result === "native") return;
		}
	});

	// Undo and redo work even while an image is selected.
	Ed.addKeyHandler(function (e) {
		if (!Ed.mod(e) || e.altKey) return false;
		var k = e.key.toLowerCase();
		if (k === "z") { if (e.shiftKey) Ed.redo(); else Ed.undo(); return true; }
		if (k === "y") { Ed.redo(); return true; }
		return false;
	}, 0);

	// Called after every change to the document.
	Ed.changed = function () {
		Ed.cleanStyles();
		Ed.decorate(editor);
		Ed.normalizeBlocks();
		Ed.updateEmpty();
		Ed.updateActiveEmpty();
		Ed.scheduleCheckpoint();
		Ed.emit("change", {});
	};

	// Run a structural edit as one undo step.
	Ed.edit = function (fn) {
		Ed.checkpoint();
		fn();
		Ed.changed();
		Ed.checkpoint();
	};

	editor.addEventListener("input", function () { Ed.changed(); });

	editor.addEventListener("beforeinput", function (e) {
		if (e.inputType === "historyUndo") { e.preventDefault(); Ed.undo(); }
		else if (e.inputType === "historyRedo") { e.preventDefault(); Ed.redo(); }
	});

	try { document.execCommand("defaultParagraphSeparator", false, "p"); } catch (e) { /* ignore */ }

	Ed.initHistory = function () {
		hist.stack = [];
		hist.idx = -1;
		Ed.checkpoint();
	};
})();
