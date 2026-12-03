// Editor blocks: block types, inline formatting, markdown shortcuts,
// keyboard behaviour and paste handling.
(function () {
	"use strict";

	var Ed = window.Ed;
	if (!Ed) return;
	var editor = Ed.editor;
	var sel = function () { return window.getSelection(); };

	var TAG_TYPE = { P: "p", H1: "h1", H2: "h2", H3: "h3", H4: "h3", UL: "ul", OL: "ol", BLOCKQUOTE: "quote", ASIDE: "callout", PRE: "pre", DETAILS: "toggle", TABLE: "table" };

	Ed.youtubeId = function (url) {
		var m = /(?:youtube\.com\/(?:watch\?(?:[^#\s]*&)?v=|shorts\/|embed\/)|youtu\.be\/)([A-Za-z0-9_-]{5,20})/.exec(url || "");
		return m ? m[1] : null;
	};

	// ── Block types ────────────────────────────────────────────────

	Ed.blockType = function (top) {
		top = top || Ed.topBlock(sel().anchorNode);
		if (!top) return null;
		if (Ed.isObject(top)) return "object";
		if (top.tagName === "UL" && top.classList.contains("todo")) return "todo";
		return TAG_TYPE[top.tagName] || "p";
	};

	function contentOf(el) {
		switch (el.tagName) {
			case "PRE":
				return Ed.esc(el.textContent.replace(/\u200B/g, "")).replace(/\n/g, "<br>");
			case "BLOCKQUOTE":
			case "ASIDE":
				return Array.prototype.map.call(el.children, function (c) { return c.innerHTML; }).join("<br>") || el.innerHTML;
			case "DETAILS":
				var sum = el.querySelector("summary");
				return sum ? sum.innerHTML : el.innerHTML;
			case "UL":
			case "OL":
				return Array.prototype.map.call(el.children, function (li) { return li.innerHTML; }).join("<br>");
			default:
				return el.innerHTML;
		}
	}

	function make(type, html, lang) {
		var el;
		html = html || "<br>";

		switch (type) {
			case "h1": case "h2": case "h3":
				el = document.createElement(type);
				el.innerHTML = html;
				break;
			case "quote":
				el = document.createElement("blockquote");
				el.innerHTML = "<p>" + html + "</p>";
				break;
			case "callout":
				el = document.createElement("aside");
				el.className = "callout";
				el.innerHTML = "<p>" + html + "</p>";
				break;
			case "toggle":
				el = document.createElement("details");
				el.setAttribute("open", "");
				el.innerHTML = "<summary>" + html + "</summary><p><br></p>";
				break;
			case "pre":
				el = document.createElement("pre");
				var code = document.createElement("code");
				if (lang) code.className = "language-" + lang;
				var tmp = document.createElement("div");
				tmp.innerHTML = html;
				Ed.$$("br", tmp).forEach(function (b) { b.replaceWith("\n"); });
				code.textContent = (tmp.textContent || "").replace(/\n$/, "") || "\u200B";
				el.appendChild(code);
				break;
			case "todo":
				el = document.createElement("ul");
				el.className = "todo";
				el.innerHTML = "<li>" + html + "</li>";
				break;
			case "ul": case "ol":
				el = document.createElement(type);
				el.innerHTML = "<li>" + html + "</li>";
				break;
			default:
				el = document.createElement("p");
				el.innerHTML = html;
		}

		return el;
	}

	function sameListKind(a, b) {
		return a && b && a.tagName === b.tagName &&
			a.classList.contains("todo") === b.classList.contains("todo");
	}

	function mergeLists(list) {
		var prev = list.previousElementSibling;
		if (sameListKind(prev, list)) {
			while (list.firstChild) prev.appendChild(list.firstChild);
			list.remove();
			list = prev;
		}

		var next = list.nextElementSibling;
		if (sameListKind(next, list)) {
			while (next.firstChild) list.appendChild(next.firstChild);
			next.remove();
		}

		return list;
	}

	function splitList(list, li) {
		var before = [], after = [], seen = false;
		Array.prototype.forEach.call(list.children, function (ch) {
			if (ch === li) seen = true; else (seen ? after : before).push(ch);
		});

		function build(items) {
			if (!items.length) return null;
			var l = list.cloneNode(false);
			items.forEach(function (i) { l.appendChild(i); });
			return l;
		}

		return { before: build(before), after: build(after) };
	}

	// Turn the block holding the caret into another type.
	Ed.setBlockType = function (type) {
		var s = sel();
		var top = Ed.topBlock(s.anchorNode);
		if (!top || Ed.isObject(top) || Ed.blockType(top) === type) return;

		var inner = Ed.innerBlock(s.anchorNode);
		var isList = top.tagName === "UL" || top.tagName === "OL";
		var wantsList = type === "ul" || type === "ol" || type === "todo";

		Ed.edit(function () {
			var el, focus;

			if (isList && inner && inner.tagName === "LI") {
				if (wantsList) {
					var targetList = document.createElement(type === "ol" ? "ol" : "ul");
					if (type === "todo") targetList.className = "todo";
					el = Ed.swap(top, targetList);
					if (type !== "todo") Ed.$$("li.done", el).forEach(function (li) { li.classList.remove("done"); });
					mergeLists(el);
					return;
				}

				var parts = splitList(top, inner);
				el = make(type, inner.innerHTML);
				top.replaceWith.apply(top, [parts.before, el, parts.after].filter(Boolean));
				Ed.caretToEnd(type === "toggle" ? el.querySelector("summary") : el);
				return;
			}

			el = make(type, contentOf(top));
			top.replaceWith(el);
			focus = wantsList ? el.firstElementChild : (type === "toggle" ? el.querySelector("summary") : el);
			if (wantsList) mergeLists(el);
			Ed.caretToEnd(focus);
		});
	};

	Ed.insertTable = function () {
		Ed.restoreSel();
		var top = Ed.savedTopBlock() || Ed.topBlock(sel().anchorNode) || editor.lastElementChild;
		Ed.edit(function () {
			var tbl = document.createElement("table");
			tbl.innerHTML = "<thead><tr><th>Header 1</th><th>Header 2</th></tr></thead>" +
				"<tbody><tr><td><br></td><td><br></td></tr><tr><td><br></td><td><br></td></tr></tbody>";
			if (Ed.isEmptyParagraph(top)) top.replaceWith(tbl);
			else if (top && editor.contains(top)) top.after(tbl);
			else editor.appendChild(tbl);
			if (!tbl.nextElementSibling) tbl.after(Ed.newParagraph());
			Ed.caretToStart(tbl.querySelector("th"));
		});
	};

	Ed.tableOp = function (cell, op) {
		var tbl = cell && cell.closest("table");
		var row = cell && cell.closest("tr");
		if (!tbl || !row) return;
		var colIdx = Array.prototype.indexOf.call(row.children, cell);
		var isHead = row.parentNode.tagName === "THEAD";

		Ed.edit(function () {
			if (op === "del-table") {
				var p = Ed.newParagraph();
				tbl.replaceWith(p);
				Ed.caretToStart(p);
				return;
			}
			if (op === "add-row") {
				var newRow = document.createElement("tr");
				for (var i = 0; i < row.children.length; i++) {
					var td = document.createElement("td");
					td.innerHTML = "<br>";
					newRow.appendChild(td);
				}
				if (isHead) {
					var tbody = tbl.querySelector("tbody");
					if (!tbody) { tbody = document.createElement("tbody"); tbl.appendChild(tbody); }
					tbody.prepend(newRow);
				} else {
					row.after(newRow);
				}
				Ed.caretToStart(newRow.children[Math.min(colIdx, newRow.children.length - 1)]);
				return;
			}
			if (op === "del-row") {
				var rows = Ed.$$("tr", tbl);
				if (rows.length <= 1) {
					var p2 = Ed.newParagraph();
					tbl.replaceWith(p2);
					Ed.caretToStart(p2);
					return;
				}
				var nextFocus = row.nextElementSibling || row.previousElementSibling;
				row.remove();
				if (nextFocus && nextFocus.children[0]) Ed.caretToStart(nextFocus.children[0]);
				return;
			}
			if (op === "add-col") {
				Ed.$$("tr", tbl).forEach(function (r) {
					var c = document.createElement(r.parentNode.tagName === "THEAD" ? "th" : "td");
					c.innerHTML = r.parentNode.tagName === "THEAD" ? "Header" : "<br>";
					var ref = r.children[colIdx];
					if (ref) ref.after(c); else r.appendChild(c);
				});
				if (row.children[colIdx + 1]) Ed.caretToStart(row.children[colIdx + 1]);
				return;
			}
			if (op === "del-col") {
				if (row.children.length <= 1) {
					var p3 = Ed.newParagraph();
					tbl.replaceWith(p3);
					Ed.caretToStart(p3);
					return;
				}
				Ed.$$("tr", tbl).forEach(function (r) {
					if (r.children[colIdx]) r.children[colIdx].remove();
				});
				var f = row.children[Math.max(0, colIdx - 1)];
				if (f) Ed.caretToStart(f);
			}
		});
	};

	Ed.setCodeLang = function (pre, lang) {
		var code = pre && pre.querySelector("code");
		if (!code) return;
		Ed.edit(function () {
			if (lang) code.className = "language-" + lang;
			else code.removeAttribute("class");
		});
	};

	// ── Block operations (used by the block menu) ──────────────────

	var RTL_RE = /[\u0591-\u07FF\uFB1D-\uFDFD\uFE70-\uFEFC]/;
	var LTR_RE = /[A-Za-z\u00C0-\u02B8]/;

	function isRTLFirst(text) {
		for (var i = 0; i < text.length; i++) {
			var ch = text[i];
			if (RTL_RE.test(ch)) return true;
			if (LTR_RE.test(ch)) return false;
		}
		return false;
	}

	Ed.preserveManualDirs = function () {
		Array.prototype.forEach.call(editor.children, function (el) {
			if (Ed.isObject(el) || el.tagName === "PRE") return;
			var cur = el.getAttribute("dir");
			if (!cur) return;
			if ((cur === "rtl") !== isRTLFirst(el.textContent || "")) {
				el.setAttribute("data-dir-manual", "1");
			}
		});
	};

	Ed.syncAutoDir = function () {
		Array.prototype.forEach.call(editor.children, function (el) {
			if (Ed.isObject(el) || el.tagName === "PRE" || el.hasAttribute("data-dir-manual")) return;
			if (isRTLFirst(el.textContent || "")) {
				if (el.getAttribute("dir") !== "rtl") el.setAttribute("dir", "rtl");
			} else if (el.getAttribute("dir") === "rtl") {
				el.removeAttribute("dir");
			}
		});
	};

	Ed.on("change", Ed.syncAutoDir);

	Ed.toggleDir = function (block) {
		Ed.restoreSel();
		block = block || Ed.topBlock(sel().anchorNode);
		if (!block || Ed.isObject(block)) return;

		Ed.edit(function () {
			var cur = block.getAttribute("dir");
			var next = cur === "rtl" ? "ltr" : "rtl";
			block.setAttribute("dir", next);
			block.setAttribute("data-dir-manual", "1");
		});
	};

	Ed.moveBlock = function (block, dir) {
		var sibling = dir < 0 ? block.previousElementSibling : block.nextElementSibling;
		if (!sibling) return;

		Ed.edit(function () {
			var c = Ed.capture();
			if (dir < 0) sibling.before(block); else sibling.after(block);
			Ed.reapply(c);
		});
	};

	Ed.duplicateBlock = function (block) {
		Ed.edit(function () {
			var copy = block.cloneNode(true);
			Ed.stripUI(copy);
			block.after(copy);
			if (!Ed.isObject(copy)) Ed.caretToEnd(copy);
		});
	};

	Ed.deleteBlock = function (block) {
		Ed.edit(function () {
			var next = block.nextElementSibling || block.previousElementSibling;
			block.remove();
			Ed.selected = null;
			Ed.emit("deselect");
			Ed.normalizeBlocks();
			if (next && editor.contains(next) && !Ed.isObject(next)) Ed.caretToStart(next);
			else if (editor.firstElementChild) Ed.caretToStart(editor.firstElementChild);
		});
	};

	// Insert a non-editable block (image, video, embed, divider) after
	// the block holding the caret, or in place of an empty paragraph.
	Ed.insertObject = function (obj, after) {
		var top = after || Ed.savedTopBlock() || Ed.topBlock(sel().anchorNode) || editor.lastElementChild;

		if (Ed.isEmptyParagraph(top)) {
			top.replaceWith(obj);
		} else if (top && editor.contains(top)) {
			top.after(obj);
		} else {
			editor.appendChild(obj);
		}

		if (!obj.nextElementSibling) {
			obj.after(Ed.newParagraph());
		}

		Ed.normalizeBlocks();
		return obj;
	};

	Ed.insertDivider = function () {
		Ed.edit(function () {
			var hr = Ed.insertObject(document.createElement("hr"));
			Ed.caretToStart(hr.nextElementSibling);
		});
	};

	Ed.insertEmbed = function (id) {
		Ed.edit(function () {
			var div = document.createElement("div");
			div.className = "embed";
			div.setAttribute("contenteditable", "false");
			div.innerHTML = '<iframe src="https://www.youtube-nocookie.com/embed/' + id +
				'" title="Embedded video" loading="lazy" allowfullscreen></iframe>';
			var obj = Ed.insertObject(div);
			Ed.caretToStart(obj.nextElementSibling);
		});
	};

	// ── Inline formatting ──────────────────────────────────────────

	var CMD = { bold: "bold", italic: "italic", underline: "underline", strike: "strikeThrough" };

	Ed.format = function (name) {
		Ed.restoreSel();
		Ed.checkpoint();
		document.execCommand(CMD[name]);
		Ed.changed();
		Ed.checkpoint();
	};

	Ed.formatState = function () {
		var state = {};
		var inEditor = Ed.selInEditor();

		Object.keys(CMD).forEach(function (k) {
			try { state[k] = inEditor && document.queryCommandState(CMD[k]); } catch (e) { state[k] = false; }
		});

		var node = inEditor ? sel().anchorNode : null;
		var el = node && (node.nodeType === 1 ? node : node.parentElement);
		state.code = !!(el && el.closest("code") && !el.closest("pre"));
		state.link = !!(el && el.closest("a"));

		return state;
	};

	function leafBlocks(range) {
		return Ed.$$("p,h1,h2,h3,h4,li,figcaption,td,th", editor).filter(function (el) {
			return range.intersectsNode(el) && !el.querySelector("p,h1,h2,h3,h4,li,td,th") && !el.closest("pre");
		});
	}

	// Move a selection marker to the block boundary, splitting any inline
	// wrappers so only the selected part of their styling is replaced.
	function liftBoundary(marker, block) {
		while (marker.parentNode !== block) {
			var left = marker.parentNode;
			var right = left.cloneNode(false);
			var tail = document.createRange();
			tail.selectNodeContents(left);
			tail.setStartAfter(marker);
			right.appendChild(tail.extractContents());
			left.after(marker, right);
			left.normalize();
			right.normalize();
			if (!left.hasChildNodes()) left.remove();
			if (!right.hasChildNodes()) right.remove();
		}
	}

	function wrapSelection(build) {
		Ed.restoreSel();
		var range = Ed.range();
		if (!range || range.collapsed) {
			if (Ed.notice) Ed.notice("Select some text first");
			return false;
		}

		Ed.checkpoint();
		var sc = range.startContainer, so = range.startOffset;
		var ec = range.endContainer, eo = range.endOffset;
		var backward = sel().anchorNode !== sc || sel().anchorOffset !== so;
		var selectionStart, selectionEnd;

		leafBlocks(range).forEach(function (block) {
			var sub = document.createRange();
			sub.selectNodeContents(block);
			if (block.contains(sc)) sub.setStart(sc, so);
			if (block.contains(ec)) sub.setEnd(ec, eo);
			if (!sub.toString()) return;

			var start = document.createComment("");
			var end = document.createComment("");
			var boundary = sub.cloneRange();
			boundary.collapse(false);
			boundary.insertNode(end);
			boundary = sub.cloneRange();
			boundary.collapse(true);
			boundary.insertNode(start);
			liftBoundary(start, block);
			liftBoundary(end, block);

			sub.setStartAfter(start);
			sub.setEndBefore(end);
			var fragment = sub.extractContents();
			sub.insertNode(build(fragment));

			if (!selectionStart) {
				selectionStart = document.createRange();
				selectionStart.setStartAfter(start);
				selectionStart.collapse(true);
			}
			selectionEnd = document.createRange();
			selectionEnd.setStartBefore(end);
			selectionEnd.collapse(true);
			start.remove();
			end.remove();
		});

		if (!selectionStart) return false;
		var anchor = backward ? selectionEnd : selectionStart;
		var focus = backward ? selectionStart : selectionEnd;
		sel().setBaseAndExtent(anchor.startContainer, anchor.startOffset, focus.startContainer, focus.startOffset);
		Ed.changed();
		Ed.checkpoint();
		return true;
	}

	function stripKind(frag, kind) {
		Ed.$$("span", frag).forEach(function (span) {
			Array.prototype.slice.call(span.classList).forEach(function (c) {
				if (c.indexOf(kind + "-") === 0) span.classList.remove(c);
			});
			if (!span.classList.length) {
				span.removeAttribute("class");
				if (!span.attributes.length) Ed.unwrap(span);
			}
		});
	}

	// kind is "c" (text colour), "bg" (highlight) or "f" (font); an empty
	// name removes that kind of formatting.
	Ed.applyClass = function (kind, name) {
		// Fonts belong on list items so their markers inherit the same font.
		if (kind === "f") {
			Ed.restoreSel();
			var range = Ed.range();
			var items = range ? Ed.$$("li", editor).filter(function (li) { return range.intersectsNode(li); }) : [];
			if (items.length) {
				Ed.edit(function () {
					items.forEach(function (li) {
						Array.from(li.classList).forEach(function (c) { if (c.indexOf("f-") === 0) li.classList.remove(c); });
						stripKind(li, "f");
						if (name) li.classList.add("f-" + name);
						if (!li.className) li.removeAttribute("class");
					});
				});
				return true;
			}
		}

		return wrapSelection(function (frag) {
			stripKind(frag, kind);

			if (!name) {
				var holder = document.createDocumentFragment();
				holder.appendChild(frag);
				return holder;
			}

			var span = document.createElement("span");
			span.className = kind + "-" + name;
			span.appendChild(frag);
			return span;
		});
	};

	Ed.toggleCode = function () {
		Ed.restoreSel();
		var r = Ed.range();
		if (!r) return;

		var node = r.commonAncestorContainer;
		var el = node.nodeType === 1 ? node : node.parentElement;
		var code = el && el.closest("code");

		if (code && !code.closest("pre")) {
			Ed.edit(function () {
				var c = Ed.capture();
				Ed.unwrap(code);
				Ed.reapply(c);
			});
			return;
		}

		wrapSelection(function (frag) {
			Ed.$$("code", frag).forEach(Ed.unwrap);
			var c = document.createElement("code");
			c.appendChild(frag);
			return c;
		});
	};

	// ── Links ──────────────────────────────────────────────────────

	Ed.linkAtSelection = function () {
		if (!Ed.selInEditor()) return null;
		var n = sel().anchorNode;
		var el = n && (n.nodeType === 1 ? n : n.parentElement);
		return el ? el.closest("a") : null;
	};

	Ed.normalizeUrl = function (raw) {
		var url = (raw || "").trim();
		if (!url) return null;
		if (/^(https?:|mailto:)/i.test(url) || /^[/#]/.test(url)) return url;
		if (/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(url)) return "mailto:" + url;
		if (/^[a-z][a-z0-9+.-]*:/i.test(url)) return null; // javascript:, data: …
		return "https://" + url;
	};

	Ed.setLink = function (raw) {
		var url = Ed.normalizeUrl(raw);
		if (!url) { if (Ed.notice) Ed.notice("That link is not allowed"); return; }

		Ed.restoreSel();
		Ed.checkpoint();

		var existing = Ed.linkAtSelection();
		var r = Ed.range();

		if (existing && r && r.collapsed) {
			existing.setAttribute("href", url);
		} else if (r && r.collapsed) {
			document.execCommand("insertHTML", false, '<a href="' + Ed.esc(url) + '">' + Ed.esc(raw.trim()) + "</a>");
		} else {
			document.execCommand("createLink", false, url);
		}

		Ed.changed();
		Ed.checkpoint();
	};

	Ed.removeLink = function () {
		Ed.restoreSel();
		Ed.checkpoint();
		document.execCommand("unlink");
		Ed.changed();
		Ed.checkpoint();
	};

	// ── Markdown shortcuts while typing ────────────────────────────

	var BLOCK_SHORTCUTS = { "#": "h1", "##": "h2", "###": "h3", "-": "ul", "*": "ul", "+": "ul", ">": "quote" };

	function blockShortcut() {
		var top = Ed.topBlock(sel().anchorNode);
		if (!top || top.tagName !== "P") return;

		var text = top.textContent.replace(/[\u00a0\u200B]/g, " ");
		var tm = /^\[([ xX]?)\]\s$/.exec(text);
		if (tm && Ed.caretAtEnd(top)) {
			Ed.edit(function () {
				var el = make("todo", "");
				if (tm[1].toLowerCase() === "x") el.firstElementChild.classList.add("done");
				top.replaceWith(el);
				var focus = el.firstElementChild;
				mergeLists(el);
				Ed.caretToEnd(focus);
			});
			return;
		}

		var m = /^(#{1,3}|[-*+]|\d{1,3}\.|>)\s$/.exec(text);
		if (!m || !Ed.caretAtEnd(top)) return;

		var type = /\d/.test(m[1]) ? "ol" : BLOCK_SHORTCUTS[m[1]];

		Ed.edit(function () {
			var el = make(type, "");
			top.replaceWith(el);
			var focus = type === "ul" || type === "ol" ? el.firstElementChild : el;
			if (focus !== el) mergeLists(el);
			Ed.caretToEnd(focus);
		});
	}

	// Click checkbox zone of ul.todo > li to toggle done state.
	editor.addEventListener("mousedown", function (e) {
		var li = e.target && e.target.closest && e.target.closest("ul.todo > li");
		if (!li || !editor.contains(li)) return;
		var rect = li.getBoundingClientRect();
		var isRTL = getComputedStyle(li).direction === "rtl";
		var hit = isRTL ? (e.clientX >= rect.right - 28) : (e.clientX <= rect.left + 28);
		if (hit) {
			e.preventDefault();
			Ed.edit(function () { li.classList.toggle("done"); });
		}
	});

	var INLINE_RULES = [
		{ re: /\*\*([^*\s](?:[^*]*[^*\s])?)\*\*$/, tag: "strong", delim: 2 },
		{ re: /(?:^|[^*\\])\*([^*\s](?:[^*]*[^*\s])?)\*$/, tag: "em", delim: 1 },
		{ re: /(?:^|[\s(])_([^_\s](?:[^_]*[^_\s])?)_$/, tag: "em", delim: 1 },
		{ re: /~~([^~\s](?:[^~]*[^~\s])?)~~$/, tag: "s", delim: 2 },
		{ re: /==([^=\s](?:[^=]*[^=\s])?)==$/, tag: "mark", delim: 2 },
		{ re: /`([^`]+)`$/, tag: "code", delim: 1 }
	];

	function inlineShortcut() {
		var s = sel();
		var node = s.anchorNode;
		if (!node || node.nodeType !== 3 || !s.isCollapsed) return;
		if (node.parentElement.closest("pre,code")) return;

		var before = node.data.slice(0, s.anchorOffset);

		for (var i = 0; i < INLINE_RULES.length; i++) {
			var rule = INLINE_RULES[i];
			var m = rule.re.exec(before);
			if (!m) continue;

			var inner = m[1];
			var start = before.length - (inner.length + 2 * rule.delim);

			Ed.edit(function () {
				var r = document.createRange();
				r.setStart(node, start);
				r.setEnd(node, s.anchorOffset);
				r.deleteContents();

				var el = document.createElement(rule.tag);
				el.textContent = inner;
				r.insertNode(el);

				// A zero-width spacer lets the caret sit after the new
				// element without typing into it. It is stripped on save.
				var spacer = document.createTextNode("\u200B");
				el.after(spacer);
				Ed.placeCaret(spacer, 1);
			});

			return;
		}
	}

	editor.addEventListener("input", function (e) {
		if (e.isComposing || e.inputType !== "insertText" || !e.data || !sel().isCollapsed) return;
		if (e.data === " ") blockShortcut();
		else if ("*_~=`".indexOf(e.data) !== -1) inlineShortcut();
	});

	// ── Keyboard ───────────────────────────────────────────────────

	function newParagraphAfter(block) {
		var p = Ed.newParagraph();
		block.after(p);
		Ed.caretToStart(p);
		return p;
	}

	// Browsers turn a typed "\n" into <br> inside editable areas, so a
	// code block gets a real newline character inserted by hand. At the
	// very end a zero-width space gives the new empty line a caret.
	function insertCodeNewline(pre) {
		var r = sel().getRangeAt(0);
		r.deleteContents();

		var atEnd = Ed.caretAtEnd(pre);
		var node = document.createTextNode(atEnd ? "\n\u200B" : "\n");
		r.insertNode(node);

		Ed.placeCaret(node, node.length);
		Ed.changed();
	}

	function onKey(e) {
		var key = e.key, mod = Ed.mod(e);
		var s = sel();
		if (!Ed.selInEditor()) return false;

		// Inside an image caption: Enter finishes the caption.
		var cap = e.target && e.target.closest && e.target.closest("figcaption");
		if (cap) {
			if (key === "Enter") {
				var after = cap.closest("figure").nextElementSibling;
				if (after) Ed.caretToStart(after);
				return true;
			}
			return false;
		}

		if (mod && !e.altKey) {
			var k = key.toLowerCase();
			if (k === "z") { if (e.shiftKey) Ed.redo(); else Ed.undo(); return true; }
			if (k === "y") { Ed.redo(); return true; }
			if (k === "b") { Ed.format("bold"); return true; }
			if (k === "i") { Ed.format("italic"); return true; }
			if (k === "u") { Ed.format("underline"); return true; }
			if (k === "e") { Ed.toggleCode(); return true; }
			if (k === "x" && e.shiftKey) { Ed.format("strike"); return true; }
			if (k === "k") { Ed.emit("request-link"); return true; }
			if (e.shiftKey && e.code === "Digit7") { Ed.setBlockType("ol"); return true; }
			if (e.shiftKey && e.code === "Digit8") { Ed.setBlockType("ul"); return true; }
			if (e.shiftKey && (key === "ArrowUp" || key === "ArrowDown")) {
				var cur = Ed.topBlock(s.anchorNode);
				if (cur) Ed.moveBlock(cur, key === "ArrowUp" ? -1 : 1);
				return true;
			}
		}

		if (mod && e.altKey) {
			var map = { Digit0: "p", Digit1: "h1", Digit2: "h2", Digit3: "h3" };
			if (map[e.code]) { Ed.setBlockType(map[e.code]); return true; }
		}

		var top = Ed.topBlock(s.anchorNode);
		var inner = Ed.innerBlock(s.anchorNode);
		if (!top) return false;

		if (key === "Enter" && e.shiftKey && !mod) {
			if (top.tagName === "PRE") return false;
			document.execCommand("insertLineBreak");
			return true;
		}

		if (key === "Enter" && !e.shiftKey && !mod && s.isCollapsed) {
			// Code block: Enter inserts a new line; Enter on an empty
			// last line leaves the block.
			if (top.tagName === "PRE") {
				var text = top.textContent.replace(/\u200B/g, "");
				if (Ed.caretAtEnd(top) && /\n$/.test(text)) {
					Ed.edit(function () {
						var code = top.querySelector("code") || top;
						code.textContent = text.replace(/\n+$/, "");
						newParagraphAfter(top);
					});
				} else {
					insertCodeNewline(top);
				}
				return true;
			}

			if (top.tagName === "P") {
				var t = top.textContent.replace(/[\u200B\u00a0]/g, " ").trim();

				if (/^(---|\*\*\*|___)$/.test(t)) {
					Ed.edit(function () {
						var hr = Ed.insertObject(document.createElement("hr"), top);
						Ed.caretToStart(hr.nextElementSibling);
					});
					return true;
				}

				var cm = /^```([A-Za-z0-9_+-]*)$/.exec(t);
				if (cm) {
					Ed.edit(function () {
						var pre = make("pre", "", cm[1]);
						top.replaceWith(pre);
						Ed.caretToEnd(pre);
					});
					return true;
				}
			}

			// Inside <details>: Enter in <summary> moves to body; Enter on empty last <p> exits.
			if (top.tagName === "DETAILS" && inner && inner.tagName === "SUMMARY") {
				var bodyP = top.querySelector("p");
				if (!bodyP) {
					Ed.edit(function () {
						bodyP = Ed.newParagraph();
						top.appendChild(bodyP);
					});
				}
				Ed.caretToStart(bodyP);
				return true;
			}
			if (top.tagName === "DETAILS" && inner && inner.tagName === "P" &&
				!inner.textContent.trim() && inner === top.lastElementChild && top.children.length > 2) {
				Ed.edit(function () {
					inner.remove();
					newParagraphAfter(top);
				});
				return true;
			}

			if (inner && (inner.tagName === "TD" || inner.tagName === "TH")) {
				document.execCommand("insertLineBreak");
				return true;
			}

			// Empty last paragraph of a quote or callout: step out of it.
			if ((top.tagName === "BLOCKQUOTE" || top.tagName === "ASIDE") && inner && inner.tagName === "P" &&
				!inner.textContent.trim() && inner === top.lastElementChild && top.children.length > 1) {
				Ed.edit(function () {
					inner.remove();
					newParagraphAfter(top);
				});
				return true;
			}

			if ((top.tagName === "BLOCKQUOTE" || top.tagName === "ASIDE") && inner && !inner.textContent.trim() && top.children.length === 1) {
				Ed.edit(function () {
					var p = Ed.newParagraph();
					top.replaceWith(p);
					Ed.caretToStart(p);
				});
				return true;
			}

			// New block after a heading is always plain text.
			if (/^H[1-4]$/.test(top.tagName) && Ed.caretAtEnd(top)) {
				Ed.edit(function () { newParagraphAfter(top); });
				return true;
			}

			return false;
		}

		if (key === "Backspace" && s.isCollapsed) {
			var start = inner || top;

			if (Ed.caretAtStart(start)) {
				if (/^H[1-4]$/.test(top.tagName) || top.tagName === "PRE" ||
					((top.tagName === "BLOCKQUOTE" || top.tagName === "ASIDE") && inner === top.firstElementChild)) {
					Ed.setBlockType("p");
					return true;
				}

				var prev = top.previousElementSibling;
				var next = top.nextElementSibling;
				if (Ed.isEmptyParagraph(top) && ((prev && Ed.isObject(prev)) || (next && Ed.isObject(next)))) {
					Ed.edit(function () { top.remove(); });
					if (prev && Ed.isObject(prev)) Ed.selectObject(prev);
					else if (prev && !Ed.isObject(prev)) Ed.caretToEnd(prev);
					else if (next && Ed.isObject(next)) Ed.selectObject(next);
					return true;
				}

				if (top.tagName === "P" && prev && Ed.isObject(prev)) {
					Ed.selectObject(prev);
					return true;
				}
			}
			return false;
		}

		if (key === "Delete" && s.isCollapsed) {
			var next = top.nextElementSibling;
			var prev = top.previousElementSibling;
			if (Ed.isEmptyParagraph(top) && ((next && Ed.isObject(next)) || (prev && Ed.isObject(prev)))) {
				Ed.edit(function () { top.remove(); });
				if (next && Ed.isObject(next)) Ed.selectObject(next);
				else if (next && !Ed.isObject(next)) Ed.caretToStart(next);
				else if (prev && Ed.isObject(prev)) Ed.selectObject(prev);
				return true;
			}
			if (next && Ed.isObject(next) && Ed.caretAtEnd(inner || top)) {
				Ed.selectObject(next);
				return true;
			}
			return false;
		}

		if (key === "Tab" && !mod) {
			if (inner && (inner.tagName === "TD" || inner.tagName === "TH")) {
				var tbl = inner.closest("table");
				var cells = Ed.$$("th,td", tbl);
				var idx = cells.indexOf(inner);
				var nextIdx = e.shiftKey ? idx - 1 : idx + 1;
				if (nextIdx >= 0 && nextIdx < cells.length) {
					Ed.caretToStart(cells[nextIdx]);
				} else if (!e.shiftKey && nextIdx === cells.length) {
					Ed.tableOp(inner, "add-row");
				}
				return true;
			}
			if (top.tagName === "PRE") {
				document.execCommand("insertText", false, "  ");
				return true;
			}
			if (inner && inner.tagName === "LI") {
				Ed.checkpoint();
				document.execCommand(e.shiftKey ? "outdent" : "indent");
				Ed.changed();
				return true;
			}
		}

		return false;
	}

	Ed.addKeyHandler(onKey, 20);

	// ── Paste ──────────────────────────────────────────────────────

	var ALLOWED_PASTE = /^(P|H1|H2|H3|H4|UL|OL|LI|BLOCKQUOTE|PRE|CODE|STRONG|EM|U|S|DEL|A|BR|HR|SUB|SUP|MARK|TABLE|THEAD|TBODY|TR|TH|TD)$/;
	var BLOCKISH = /^(DIV|SECTION|ARTICLE|HEADER|FOOTER|MAIN|ASIDE|FIGURE|FIGCAPTION|DL|DD|DT|CENTER)$/;

	function cleanPaste(html) {
		// Rename event-handler and style attributes before parsing, so
		// the browser never treats them as live (and so never reports a
		// policy violation for content we are about to discard anyway).
		html = html.replace(/(\s)on(\w+)\s*=/gi, "$1data-x-$2=").replace(/(\s)style\s*=/gi, "$1data-s=");

		var doc = new DOMParser().parseFromString(html, "text/html");

		function styleOf(node) {
			var s = (node.getAttribute && node.getAttribute("data-s")) || "";
			var deco = /text-decoration[^;]*/i.exec(s);
			return {
				fontWeight: /font-weight:\s*(bold|[6-9]00)/i.test(s) ? "bold" : (/font-weight:\s*normal/i.test(s) ? "normal" : ""),
				fontStyle: /font-style:\s*italic/i.test(s) ? "italic" : "",
				textDecoration: deco ? deco[0] : ""
			};
		}

		function walk(node) {
			if (node.nodeType === 3) return Ed.esc(node.data.replace(/\u00a0/g, " "));
			if (node.nodeType !== 1) return "";

			var tag = node.tagName;
			if (/^(SCRIPT|STYLE|META|LINK|TITLE|HEAD|IFRAME|OBJECT|EMBED|SVG|NOSCRIPT|IMG|VIDEO|INPUT|BUTTON|SELECT|TEXTAREA|FORM)$/.test(tag)) return "";

			var inner = Array.prototype.map.call(node.childNodes, walk).join("");
			var st = styleOf(node);

			if (tag === "B" || tag === "STRONG") {
				return st.fontWeight === "normal" ? inner : "<strong>" + inner + "</strong>";
			}
			if (tag === "I") tag = "EM";
			if (tag === "STRIKE") tag = "S";

			if (tag === "SPAN") {
				if (/^(bold|[6-9]00)$/.test(st.fontWeight)) inner = "<strong>" + inner + "</strong>";
				if (st.fontStyle === "italic") inner = "<em>" + inner + "</em>";
				if (/underline/.test(st.textDecoration || "")) inner = "<u>" + inner + "</u>";
				if (/line-through/.test(st.textDecoration || "")) inner = "<s>" + inner + "</s>";
				return inner;
			}

			if (tag === "A") {
				var href = Ed.normalizeUrl(node.getAttribute("href"));
				return href && /^(https?:|mailto:)/i.test(href) ? '<a href="' + Ed.esc(href) + '">' + inner + "</a>" : inner;
			}

			if (BLOCKISH.test(tag)) {
				return /<(p|h[1-4]|ul|ol|pre|blockquote|table)[\s>]/i.test(inner) ? inner : (inner.trim() ? "<p>" + inner + "</p>" : "");
			}

			if (!ALLOWED_PASTE.test(tag)) return inner;

			var t = tag.toLowerCase();
			if (t === "br" || t === "hr") return "<" + t + ">";
			return "<" + t + ">" + inner + "</" + t + ">";
		}

		return walk(doc.body);
	}

	function looksLikeMarkdown(text) {
		return /^\s{0,3}#{1,6}\s+\S/m.test(text) || /^\s*[-*+]\s+\S/m.test(text) || /^\s*\d+[.)]\s+\S/m.test(text) ||
			/^>\s?\S/m.test(text) || /^```/m.test(text) || /\*\*[^*\n]+\*\*/.test(text) ||
			/\[[^\]\n]+\]\([^)\s]+\)/.test(text) || /^\|.+\|\s*$/m.test(text) || /^(-{3,}|\*{3,})\s*$/m.test(text);
	}

	function insertHTML(html) {
		Ed.checkpoint();
		document.execCommand("insertHTML", false, html);
		Ed.decorate(editor);
		Ed.changed();
		Ed.checkpoint();
	}

	function insertPlain(text) {
		var lines = text.replace(/\r\n?/g, "\n").split(/\n{2,}/);
		var html = lines.map(function (para) {
			return "<p>" + Ed.esc(para).replace(/\n/g, "<br>") + "</p>";
		}).join("");

		if (lines.length === 1) document.execCommand("insertText", false, text);
		else insertHTML(html);
	}

	editor.addEventListener("paste", function (e) {
		var cd = e.clipboardData;
		if (!cd) return;

		if (e.target.closest && e.target.closest("figcaption")) {
			e.preventDefault();
			document.execCommand("insertText", false, cd.getData("text/plain").replace(/\s+/g, " "));
			return;
		}

		var files = Array.prototype.filter.call(cd.files || [], function (f) { return /^(image|video)\//.test(f.type); });
		if (!files.length && cd.items) {
			Array.prototype.forEach.call(cd.items, function (it) {
				if (it.kind === "file" && /^(image|video)\//.test(it.type)) {
					var f = it.getAsFile();
					if (f) files.push(f);
				}
			});
		}
		if (files.length) {
			e.preventDefault();
			Ed.uploadFiles(files);
			return;
		}

		var text = cd.getData("text/plain");
		var html = cd.getData("text/html");
		e.preventDefault();

		if (e.target.closest && e.target.closest("pre")) {
			document.execCommand("insertText", false, text);
			return;
		}

		var trimmed = text.trim();

		if (/^https?:\/\/\S+$/.test(trimmed)) {
			var top = Ed.topBlock(sel().anchorNode);
			var yt = Ed.youtubeId(trimmed);

			if (yt && top && top.tagName === "P" && !top.textContent.trim()) {
				Ed.insertEmbed(yt);
			} else if (sel().isCollapsed) {
				insertHTML('<a href="' + Ed.esc(trimmed) + '">' + Ed.esc(trimmed) + "</a>");
			} else {
				Ed.setLink(trimmed);
			}
			return;
		}

		var rich = /<(h[1-6]|ul|ol|li|strong|b|em|i|a|table|blockquote|pre)[\s>]/i.test(html || "");

		if (text && looksLikeMarkdown(text) && !rich) {
			var fd = new URLSearchParams();
			fd.append("text", text);
			fetch("/admin/markdown", { method: "POST", headers: { "X-CSRF-Token": Ed.csrf, "Accept": "text/html" }, body: fd })
				.then(function (res) { if (!res.ok) throw new Error(res.status); return res.text(); })
				.then(insertHTML)
				.catch(function () { insertPlain(text); });
			return;
		}

		if (html) {
			var cleaned = cleanPaste(html);
			if (cleaned.trim()) { insertHTML(cleaned); return; }
		}

		insertPlain(text);
	});

	// Dropped text is inserted as plain text, never as markup.
	editor.addEventListener("drop", function (e) {
		if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length) return;
		var text = e.dataTransfer && e.dataTransfer.getData("text/plain");
		e.preventDefault();
		if (text) document.execCommand("insertText", false, text);
	});
})();
