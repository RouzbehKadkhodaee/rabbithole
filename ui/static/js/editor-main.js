// Editor wiring: title, tag chips, status line, autosave, local backup,
// preview mode, saving. Loaded last.
(function () {
	"use strict";

	var Ed = window.Ed;
	if (!Ed) return;

	var form = Ed.form, editor = Ed.editor;
	var $ = Ed.$;

	var titleEl = $("#title");
	var slugEl = $("#slug");
	var introEl = $("#intro");
	var tagsInput = $("#tags");
	var publishAtInput = $("#publish-at");
	var statusEl = $("#save-status");
	var statsEl = $("#stats");
	var banner = $("#restore-banner");
	var tagsHidden = null;

	var submitting = false;
	var dirty = false;
	var autosaveOn = form.dataset.autosave === "1";
	var baseStatus = "";
	var baseIsError = false;
	var noticeTimer = null;

	// ── Status line ────────────────────────────────────────────────

	function paintStatus(text, isError) {
		if (!statusEl) return;
		statusEl.textContent = text;
		statusEl.classList.toggle("is-error", !!isError);
	}

	function setStatus(text, isError) {
		baseStatus = text;
		baseIsError = !!isError;
		if (!noticeTimer) paintStatus(text, isError);
	}

	Ed.notice = function (msg, isError) {
		paintStatus(msg, isError);
		clearTimeout(noticeTimer);
		noticeTimer = setTimeout(function () {
			noticeTimer = null;
			paintStatus(baseStatus, baseIsError);
		}, 4500);
	};

	function clock() {
		return new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
	}

	// ── Title ──────────────────────────────────────────────────────

	function autoGrow() {
		titleEl.style.height = "auto";
		titleEl.style.height = titleEl.scrollHeight + "px";
	}

	if (titleEl) {
		titleEl.addEventListener("input", function () {
			if (/\n/.test(titleEl.value)) titleEl.value = titleEl.value.replace(/\s*\n+\s*/g, " ");
			autoGrow();
			contentChanged();
		});

		titleEl.addEventListener("keydown", function (e) {
			if (e.key === "Enter") {
				e.preventDefault();
				editor.focus();
				Ed.caretToStart(editor.firstElementChild);
			}
		});

		window.addEventListener("resize", autoGrow);
	}

	// ── Tags as chips ──────────────────────────────────────────────

	var tags = [];
	var maxTags = Number(form.dataset.maxTags) || 12;
	var tagCount = $("#tag-count");

	function setupTags() {
		if (!tagsInput) return;

		var chips = document.createElement("div");
		chips.className = "chips";
		tagsInput.parentNode.insertBefore(chips, tagsInput);
		chips.appendChild(tagsInput);

		tagsHidden = document.createElement("input");
		tagsHidden.type = "hidden";
		tagsHidden.name = "tags";
		tagsInput.removeAttribute("name");
		tagsInput.parentNode.appendChild(tagsHidden);

		var existingTags = tagsInput.value;
		tagsInput.value = existingTags.split(",").filter(function (t) { return !addTag(t, true); }).join(", ");

		function addTag(raw, quiet) {
			var t = raw.trim().replace(/\s+/g, " ");
			if (!t || tags.some(function (x) { return x.toLowerCase() === t.toLowerCase(); })) return true;
			if (Array.from(t).length > 40) { if (!quiet) Ed.notice("Tags can have at most 40 characters", true); return false; }
			if (tags.length >= maxTags) { if (!quiet) Ed.notice("A post supports up to " + maxTags + " tags. Remove one before adding another.", true); return false; }
			tags.push(t);
			render();
			if (!quiet) contentChanged();
			return true;
		}

		function removeTag(i) {
			tags.splice(i, 1);
			render();
			contentChanged();
		}

		function render() {
			Ed.$$(".chip", chips).forEach(function (c) { c.remove(); });

			tags.forEach(function (t, i) {
				var chip = document.createElement("span");
				chip.className = "chip";
				chip.appendChild(document.createTextNode(t));

				var x = document.createElement("button");
				x.type = "button";
				x.setAttribute("aria-label", "Remove tag " + t);
				x.textContent = "×";
				x.addEventListener("click", function () { removeTag(i); tagsInput.focus(); });

				chip.appendChild(x);
				chips.insertBefore(chip, tagsInput);
			});

			tagsHidden.value = tags.join(", ");
			if (tagCount) tagCount.textContent = tags.length + " / " + maxTags + " tags" + (tags.length === maxTags ? " — limit reached" : "");
			tagsInput.setAttribute("aria-invalid", "false");
		}

		tagsInput.addEventListener("keydown", function (e) {
			if (e.key === "Enter" || e.key === ",") {
				e.preventDefault();
				if (addTag(tagsInput.value)) tagsInput.value = "";
				else tagsInput.setAttribute("aria-invalid", "true");
			} else if (e.key === "Backspace" && !tagsInput.value && tags.length) {
				removeTag(tags.length - 1);
			}
		});

		tagsInput.addEventListener("input", function (e) {
			if (/,/.test(tagsInput.value)) {
				tagsInput.value = tagsInput.value.split(",").filter(function (t) { return !addTag(t); }).join(", ");
			} else if (e.inputType === "insertReplacementText" || !e.inputType) {
				if (addTag(tagsInput.value)) tagsInput.value = "";
				else tagsInput.setAttribute("aria-invalid", "true");
			}
		});

		tagsInput.addEventListener("blur", function () {
			if (addTag(tagsInput.value)) tagsInput.value = "";
			else tagsInput.setAttribute("aria-invalid", "true");
		});

		render();
	}

	setupTags();

	function tagString() { return tagsHidden ? tagsHidden.value : (tagsInput ? tagsInput.value : ""); }

	// ── Stats ──────────────────────────────────────────────────────

	var statsTimer = null;

	function updateStats() {
		if (!statsEl) return;
		var s = Ed.stats();
		statsEl.textContent = s.words + (s.words === 1 ? " word" : " words") + " · " + s.minutes + " min read";
	}

	// ── Change tracking, local backup, autosave ────────────────────

	var initial = {
		title: titleEl ? titleEl.value : "",
		slug: slugEl ? slugEl.value : "",
		intro: introEl ? introEl.value : "",
		tags: "", publishAt: publishAtInput ? publishAtInput.value : "", body: ""
	};
	var backupKey = function () { return "blog-backup:" + (Ed.postId || "new"); };

	function payload() {
		return {
			title: titleEl ? titleEl.value : "",
			slug: slugEl ? slugEl.value : "",
			intro: introEl ? introEl.value : "",
			tags: tagString(),
			publishAt: publishAtInput ? publishAtInput.value : "",
			body: Ed.serialize()
		};
	}

	function differsFromInitial(p) {
		return form.dataset.hasErrors === "1" || p.title !== initial.title || p.slug !== initial.slug || p.intro !== initial.intro || p.tags !== initial.tags || p.publishAt !== initial.publishAt || p.body !== initial.body;
	}

	function updateSaveButton() {
		var save = form.querySelector('button[name="action"][value="save"]');
		if (!save) return;
		save.disabled = !dirty || !!editor.querySelector("[data-uploading]");
		save.title = dirty ? "Save changes" : "All changes are saved";
	}

	if (slugEl) slugEl.addEventListener("input", contentChanged);
	if (introEl) introEl.addEventListener("input", contentChanged);
	if (publishAtInput) {
		publishAtInput.addEventListener("change", contentChanged);
	}

	var changeTimer = null;

	function contentChanged() {
		clearTimeout(changeTimer);
		changeTimer = setTimeout(function () {
			var p = payload();
			dirty = differsFromInitial(p);
			updateSaveButton();

			if (dirty) {
				setStatus(autosaveOn ? "Editing…" : "Unsaved changes");
				writeBackup(p);
				scheduleAutosave();
			}

			if (!dirty) { clearTimeout(autosaveTimer); setStatus("All changes saved"); }
			updateStats();
		}, 250);
	}

	Ed.on("change", contentChanged);

	function writeBackup(p) {
		try { localStorage.setItem(backupKey(), JSON.stringify({ title: p.title, slug: p.slug, intro: p.intro, tags: p.tags, publishAt: p.publishAt, body: p.body, ts: Date.now() })); } catch (e) { /* storage full or blocked */ }
	}

	function clearBackup() {
		try { localStorage.removeItem(backupKey()); localStorage.removeItem("blog-backup:new"); } catch (e) { /* ignore */ }
	}

	var saving = false, pending = false, autosaveTimer = null, retryTimer = null;

	function scheduleAutosave() {
		if (!autosaveOn) return;
		clearTimeout(autosaveTimer);
		autosaveTimer = setTimeout(autosave, 1800);
	}

	function autosave() {
		if (!autosaveOn || submitting || editor.querySelector("[data-uploading]")) return;
		if (saving) { pending = true; return; }

		var p = payload();
		if (!differsFromInitial(p)) return;
		if (!Ed.postId && !p.title.trim() && !p.body) return;

		saving = true;
		setStatus("Saving…");

		var fd = new URLSearchParams();
		fd.append("id", Ed.postId || "");
		fd.append("title", p.title);
		fd.append("slug", p.slug);
		fd.append("intro", p.intro);
		fd.append("tags", p.tags);
		fd.append("publish_at", p.publishAt || "");
		fd.append("body", p.body);

		fetch("/admin/autosave", {
			method: "POST",
			headers: { "X-CSRF-Token": Ed.csrf, "Accept": "application/json" },
			body: fd
		})
			.then(function (res) {
				if (res.status === 401) throw { reason: "Session expired — copy your text, then log in again" };
				if (res.status === 409) { autosaveOn = false; throw { reason: "This post is published — press Save to keep changes", final: true }; }
				if (!res.ok) throw { reason: "Could not save — will retry" };
				return res.json();
			})
			.then(function (data) {
				if (!Ed.postId) {
					Ed.postId = data.id;
					form.dataset.postId = data.id;
					// form.action is shadowed by the buttons named "action".
					var editURL = "/admin/posts/" + data.id + "/edit";
					form.setAttribute("action", editURL);
					history.replaceState(null, "", editURL);
					var pill = $(".editor-top .pill");
					if (pill) { pill.textContent = "draft"; }
				}

				initial = p;
				delete form.dataset.hasErrors;
				dirty = differsFromInitial(payload());
				updateSaveButton();
				if (!dirty) clearBackup();
				setStatus("Draft saved " + clock());
			})
			.catch(function (err) {
				setStatus(err && err.reason ? err.reason : "Could not save — will retry", true);
				if (!(err && err.final) && autosaveOn) {
					clearTimeout(retryTimer);
					retryTimer = setTimeout(autosave, 10000);
				}
			})
			.finally(function () {
				saving = false;
				if (pending) { pending = false; autosave(); }
			});
	}

	window.addEventListener("beforeunload", function (e) {
		if (dirty && !submitting) {
			e.preventDefault();
			e.returnValue = "";
		}
	});

	// ── Restoring a local backup ───────────────────────────────────

	function checkBackup() {
		var raw = null;
		try { raw = localStorage.getItem(backupKey()); } catch (e) { return; }
		if (!raw || !banner) return;

		var b;
		try { b = JSON.parse(raw); } catch (e) { clearBackup(); return; }

		var serverTime = Number(form.dataset.updated) || 0;
		var sameAsServer = b.title === initial.title && (b.slug || "") === initial.slug && (b.intro || "") === initial.intro && b.body === initial.body && (b.tags || "") === initial.tags && (b.publishAt || "") === initial.publishAt;
		if (sameAsServer || (serverTime && b.ts <= serverTime)) { clearBackup(); return; }

		banner.hidden = false;
		banner.innerHTML = "";

		var msg = document.createElement("span");
		msg.textContent = "Unsaved changes from " + new Date(b.ts).toLocaleString([], { dateStyle: "medium", timeStyle: "short" }) + " were found on this device.";

		var restore = document.createElement("button");
		restore.type = "button";
		restore.className = "button primary";
		restore.textContent = "Restore";
		restore.addEventListener("click", function () {
			if (titleEl) { titleEl.value = b.title; autoGrow(); }
			if (slugEl && typeof b.slug === "string") slugEl.value = b.slug;
			if (introEl) introEl.value = b.intro || "";
			if (publishAtInput) publishAtInput.value = b.publishAt || "";
			Ed.load(b.body);
			Ed.initHistory();
			if (tagsHidden) {
				tags.length = 0;
				(b.tags || "").split(",").forEach(function (t) { if (t.trim()) tags.push(t.trim()); });
				tagsInput.dispatchEvent(new Event("blur"));
			}
			banner.hidden = true;
			dirty = true;
			setStatus(autosaveOn ? "Restored — saving soon" : "Restored — unsaved");
			contentChanged();
		});

		var discard = document.createElement("button");
		discard.type = "button";
		discard.className = "button";
		discard.textContent = "Discard";
		discard.addEventListener("click", function () { clearBackup(); banner.hidden = true; });

		banner.appendChild(msg);
		banner.appendChild(restore);
		banner.appendChild(discard);
	}

	// ── Preview mode ───────────────────────────────────────────────

	var previewBtn = $("#preview-btn");
	var editSurface = $("#edit-surface");
	var previewSurface = $("#preview-surface");
	var previewing = false;

	function setPreviewButton(on) {
		if (!previewBtn) return;
		previewBtn.setAttribute("aria-pressed", on ? "true" : "false");
		previewBtn.querySelector("span").textContent = on ? "Edit" : "Preview";
		previewBtn.querySelector("use").setAttribute("href", on ? "#i-pencil" : "#i-eye");
	}

	function showPreview() {
		var p = payload();
		var fd = new URLSearchParams();
		fd.append("body", p.body);

		previewBtn.disabled = true;

		fetch("/admin/preview", { method: "POST", headers: { "X-CSRF-Token": Ed.csrf }, body: fd })
			.then(function (res) { if (!res.ok) throw new Error(res.status); return res.text(); })
			.then(function (html) {
				$("#pv-title").textContent = p.title.trim() || "Untitled";
				$("#pv-intro").textContent = p.intro;
				$("#pv-intro").hidden = !p.intro.trim();

				var meta = $("#pv-meta");
				meta.innerHTML = "";
				var time = document.createElement("time");
				time.textContent = new Date().toLocaleDateString("en-GB", { day: "2-digit", month: "short", year: "numeric" });
				var mins = document.createElement("span");
				mins.textContent = Ed.stats().minutes + " min read";
				meta.appendChild(time);
				meta.appendChild(mins);
				var previewTags = $("#pv-tags");
				previewTags.textContent = "";
				tags.forEach(function (t) {
					var a = document.createElement("span");
					a.className = "tag";
					a.textContent = "#" + t;
					previewTags.appendChild(a);
				});

				$("#pv-content").innerHTML = html;

				previewing = true;
				editSurface.hidden = true;
				previewSurface.hidden = false;
				setPreviewButton(true);
				window.scrollTo({ top: 0 });
			})
			.catch(function () { Ed.notice("Could not render the preview", true); })
			.finally(function () { previewBtn.disabled = false; });
	}

	function hidePreview() {
		previewing = false;
		previewSurface.hidden = true;
		editSurface.hidden = false;
		setPreviewButton(false);
		editor.focus({ preventScroll: true });
	}

	function togglePreview() { if (previewing) hidePreview(); else showPreview(); }

	if (previewBtn) previewBtn.addEventListener("click", togglePreview);

	Ed.$$("[data-device]").forEach(function (b) {
		b.addEventListener("click", function () {
			var phone = b.dataset.device === "phone";
			$("#preview-frame").classList.toggle("is-phone", phone);
			Ed.$$("[data-device]").forEach(function (o) { o.setAttribute("aria-pressed", o === b ? "true" : "false"); });
		});
	});

	// ── Saving ─────────────────────────────────────────────────────

	form.addEventListener("submit", function (e) {
		var action = e.submitter && e.submitter.value;
		if (action !== "delete" && editor.querySelector("[data-uploading]")) {
			e.preventDefault(); Ed.notice("Wait for uploads to finish before saving", true); return;
		}
		if (action !== "delete" && tagsInput && tagsInput.value.trim()) {
			e.preventDefault(); tagsInput.focus(); Ed.notice("Add or remove the pending tag before saving", true); return;
		}

		if (action === "delete") {
			if (!window.confirm("Delete this post permanently?")) { e.preventDefault(); return; }
		} else if (titleEl && !titleEl.value.trim()) {
			e.preventDefault();
			titleEl.focus();
			Ed.notice("Give your post a title first", true);
			return;
		}

		Ed.bodyField.value = Ed.serialize();
		submitting = true;
		clearTimeout(autosaveTimer);
		clearTimeout(retryTimer);
		clearBackup();
	});

	// ── Find & Replace ─────────────────────────────────────────────

	var findBar = $("#find-bar");
	var findBtn = $("#find-btn");
	var findQ = $("#find-q");
	var replaceQ = $("#replace-q");
	var findCount = $("#find-count");
	var findCase = $("#find-case");
	var findMatches = [];
	var findIdx = -1;

	function collectMatches(q) {
		findMatches = [];
		if (!q) return;
		var matchCase = !!(findCase && findCase.checked);
		var needle = matchCase ? q : q.toLowerCase();
		var walker = document.createTreeWalker(editor, NodeFilter.SHOW_TEXT);
		var node;
		while ((node = walker.nextNode())) {
			if (node.parentElement && node.parentElement.closest("[data-ui]")) continue;
			var hay = matchCase ? node.data : node.data.toLowerCase();
			var pos = 0;
			while ((pos = hay.indexOf(needle, pos)) !== -1) {
				findMatches.push({ node: node, start: pos, end: pos + q.length });
				pos += Math.max(1, q.length);
			}
		}
	}

	function selectMatch(i) {
		if (!findMatches.length) {
			findIdx = -1;
			if (findCount) findCount.textContent = findQ && findQ.value ? "0 / 0" : "";
			return;
		}
		findIdx = ((i % findMatches.length) + findMatches.length) % findMatches.length;
		var m = findMatches[findIdx];
		var r = document.createRange();
		r.setStart(m.node, m.start);
		r.setEnd(m.node, m.end);
		var s = window.getSelection();
		s.removeAllRanges();
		s.addRange(r);
		if (m.node.parentElement) m.node.parentElement.scrollIntoView({ block: "nearest" });
		if (findCount) findCount.textContent = (findIdx + 1) + " / " + findMatches.length;
	}

	function refreshFind(keepIndex) {
		collectMatches(findQ ? findQ.value : "");
		selectMatch(keepIndex ? Math.max(0, findIdx) : 0);
	}

	function openFind() {
		if (!findBar) return;
		findBar.hidden = false;
		if (findQ) {
			findQ.focus();
			findQ.select();
			refreshFind(false);
		}
	}

	function closeFind() {
		if (!findBar) return;
		findBar.hidden = true;
		editor.focus({ preventScroll: true });
	}

	if (findBtn) findBtn.addEventListener("click", function () {
		if (findBar && findBar.hidden) openFind(); else closeFind();
	});
	if (findQ) {
		findQ.addEventListener("input", function () { refreshFind(false); });
		findQ.addEventListener("keydown", function (e) {
			if (e.key === "Enter") { e.preventDefault(); selectMatch(findIdx + (e.shiftKey ? -1 : 1)); }
			else if (e.key === "Escape") { e.preventDefault(); closeFind(); }
		});
	}
	if ($("#find-next")) $("#find-next").addEventListener("click", function () { selectMatch(findIdx + 1); });
	if ($("#find-prev")) $("#find-prev").addEventListener("click", function () { selectMatch(findIdx - 1); });
	if (findCase) findCase.addEventListener("change", function () { refreshFind(false); });
	if ($("#find-close")) $("#find-close").addEventListener("click", closeFind);

	if ($("#replace-one")) $("#replace-one").addEventListener("click", function () {
		var q = findQ ? findQ.value : "";
		if (!q) return;
		if (findIdx < 0 || !findMatches[findIdx]) refreshFind(false);
		var m = findMatches[findIdx];
		if (!m) return;
		var rep = replaceQ ? replaceQ.value : "";
		Ed.edit(function () {
			var r = document.createRange();
			r.setStart(m.node, m.start);
			r.setEnd(m.node, m.end);
			r.deleteContents();
			var tn = document.createTextNode(rep);
			r.insertNode(tn);
		});
		refreshFind(true);
	});

	if ($("#replace-all")) $("#replace-all").addEventListener("click", function () {
		var q = findQ ? findQ.value : "";
		if (!q) return;
		collectMatches(q);
		if (!findMatches.length) return;
		var rep = replaceQ ? replaceQ.value : "";
		var count = findMatches.length;
		Ed.edit(function () {
			for (var i = findMatches.length - 1; i >= 0; i--) {
				var m = findMatches[i];
				var r = document.createRange();
				r.setStart(m.node, m.start);
				r.setEnd(m.node, m.end);
				r.deleteContents();
				r.insertNode(document.createTextNode(rep));
			}
		});
		refreshFind(false);
		Ed.notice("Replaced " + count + (count === 1 ? " match" : " matches"));
	});

	document.addEventListener("keydown", function (e) {
		if (!Ed.mod(e)) return;
		var k = e.key.toLowerCase();

		if (k === "s") {
			e.preventDefault();
			var save = form.querySelector('button[name="action"][value="save"]');
			if (save && !save.disabled) form.requestSubmit(save);
		} else if (k === "p" && e.shiftKey) {
			e.preventDefault();
			togglePreview();
		} else if ((k === "f" || k === "h") && !previewing) {
			e.preventDefault();
			openFind();
		}
	});

	document.addEventListener("keydown", function (e) {
		if (e.key === "Escape" && previewing) hidePreview();
		if (e.key === "Escape" && findBar && !findBar.hidden) closeFind();
	});

	// ── Start ──────────────────────────────────────────────────────

	Ed.decorate(editor);
	Ed.normalizeBlocks();
	if (Ed.preserveManualDirs) Ed.preserveManualDirs();
	if (Ed.syncAutoDir) Ed.syncAutoDir();
	Ed.updateEmpty();
	Ed.initHistory();

	initial = {
		title: titleEl ? titleEl.value : "",
		slug: slugEl ? slugEl.value : "",
		intro: introEl ? introEl.value : "",
		tags: tagString(),
		publishAt: publishAtInput ? publishAtInput.value : "",
		body: Ed.serialize()
	};

	if (titleEl) autoGrow();
	updateStats();
	dirty = differsFromInitial(initial);
	updateSaveButton();
	checkBackup();

	if (!Ed.postId && titleEl) titleEl.focus();

	document.documentElement.dataset.editorReady = "1";
})();
