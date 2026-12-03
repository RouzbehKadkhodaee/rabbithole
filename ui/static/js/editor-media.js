// Editor media: selecting images/videos/embeds, drag-to-resize,
// alignment, captions, uploads with progress, drag & drop.
(function () {
	"use strict";

	var Ed = window.Ed;
	if (!Ed) return;
	var editor = Ed.editor;
	var surface = document.getElementById("edit-surface");

	// ── Selecting objects ──────────────────────────────────────────

	Ed.deselect = function () {
		if (!Ed.selected) return;
		var el = Ed.selected;
		Ed.selected = null;
		el.classList.remove("is-selected");
		if (!el.getAttribute("class")) el.removeAttribute("class");
		Ed.$$("[data-ui]", el).forEach(function (n) { n.remove(); });
		Ed.emit("deselect");
	};

	Ed.on("deselect", function () {
		Ed.$$(".is-selected", editor).forEach(function (n) { if (n !== Ed.selected) n.classList.remove("is-selected"); });
	});

	Ed.selectObject = function (el) {
		Ed.deselect();
		Ed.selected = el;
		el.classList.add("is-selected");
		if (el.matches("figure.media") && !el.hasAttribute("data-uploading")) buildControls(el);

		window.getSelection().removeAllRanges();
		editor.focus({ preventScroll: true });
		Ed.emit("select-object", el);
	};

	function mediaOf(fig) { return fig.querySelector("img,video"); }

	function button(act, html, title, extra) {
		return '<button type="button" data-do="' + act + '" title="' + title + '" aria-label="' + title + '"' +
			(extra || "") + ">" + html + "</button>";
	}

	function buildControls(fig) {
		var bar = document.createElement("div");
		bar.className = "media-bar";
		bar.setAttribute("data-ui", "");
		bar.setAttribute("contenteditable", "false");

		var isImg = !!fig.querySelector("img");
		var inGallery = !!(fig.parentElement && fig.parentElement.classList.contains("gallery"));
		bar.innerHTML =
			(inGallery ? "" : (
				button("a-left", Ed.icon("left"), "Align left") +
				button("a-center", Ed.icon("center"), "Align centre") +
				button("a-right", Ed.icon("right"), "Align right") +
				'<span class="sep"></span>' +
				button("w-25", '<span class="txt">25%</span>', "Quarter width") +
				button("w-50", '<span class="txt">50%</span>', "Half width") +
				button("w-75", '<span class="txt">75%</span>', "Three-quarter width") +
				button("w-100", '<span class="txt">100%</span>', "Full width") +
				'<output class="media-size" aria-label="Custom media width" hidden></output>' +
				'<span class="sep"></span>'
			)) +
			(isImg ? button("alt", '<span class="txt">Alt</span>', "Describe this image for screen readers") + '<span class="sep"></span>' : "") +
			(isImg && !inGallery ? button("gallery", '<span class="txt">+Side</span>', "Place side-by-side in a gallery") + '<span class="sep"></span>' : "") +
			(inGallery ? button("ungroup", '<span class="txt">Split</span>', "Split out of gallery") + '<span class="sep"></span>' : "") +
			button("delete", Ed.icon("trash"), "Remove");

		fig.appendChild(bar);

		["l", "r"].forEach(function (side) {
			var h = document.createElement("span");
			h.className = "rz rz-" + side;
			h.setAttribute("data-ui", "");
			h.setAttribute("contenteditable", "false");
			h.setAttribute("role", "separator");
			h.setAttribute("aria-label", "Drag to resize");
			h.addEventListener("pointerdown", function (e) { startResize(e, side, h); });
			fig.appendChild(h);
		});

		markActive(fig);
	}

	function markActive(fig) {
		var bar = fig.querySelector(".media-bar");
		if (!bar) return;

		var m = mediaOf(fig);
		var percent = m && editor.clientWidth ? Math.round(Math.min(m.getBoundingClientRect().width, editor.clientWidth) / editor.clientWidth * 100) : 100;
		var widths = [25, 50, 75, 100];
		var custom = bar.querySelector(".media-size");
		if (custom) {
			custom.hidden = widths.includes(percent);
			custom.textContent = percent + "%";
		}
		widths.forEach(function (value) {
			var preset = bar.querySelector('[data-do="w-' + value + '"]');
			if (preset) {
				preset.classList.toggle("is-on", percent === value);
				preset.setAttribute("aria-pressed", percent === value ? "true" : "false");
			}
		});
		["a-left", "a-center", "a-right"].forEach(function (a) {
			var b = bar.querySelector('[data-do="' + a + '"]');
			if (b) b.classList.toggle("is-on", fig.classList.contains(a));
		});
	}

	function setSize(m, w, ratio) {
		m.setAttribute("width", w);
		m.setAttribute("height", Math.max(1, Math.round(w * ratio)));
		var fig = m.closest("figure.media");
		if (fig) markActive(fig);
	}

	function ratioOf(m) {
		var w = m.naturalWidth || m.videoWidth, h = m.naturalHeight || m.videoHeight;
		if (w && h) return h / w;
		var r = m.getBoundingClientRect();
		return r.width ? r.height / r.width : 0.5625;
	}

	function startResize(e, side, handle) {
		var fig = Ed.selected;
		var m = fig && mediaOf(fig);
		if (!m) return;

		e.preventDefault();
		e.stopPropagation();

		var startX = e.clientX;
		var startW = m.getBoundingClientRect().width;
		var ratio = ratioOf(m);
		var max = editor.clientWidth;
		var centred = fig.classList.contains("a-center");

		Ed.checkpoint();
		handle.setPointerCapture(e.pointerId);

		function move(ev) {
			var dx = ev.clientX - startX;
			if (side === "l") dx = -dx;

			var w = startW + dx * (centred ? 2 : 1);
			w = Math.round(Math.max(80, Math.min(max, w)));
			if (Math.abs(w - max) < 14) w = max;

			setSize(m, w, ratio);
		}

		function up() {
			handle.removeEventListener("pointermove", move);
			handle.removeEventListener("pointerup", up);
			handle.removeEventListener("pointercancel", up);
			Ed.changed();
			Ed.checkpoint();
		}

		handle.addEventListener("pointermove", move);
		handle.addEventListener("pointerup", up);
		handle.addEventListener("pointercancel", up);
	}

	Ed.on("change", function () { if (Ed.selected) markActive(Ed.selected); });
	window.addEventListener("resize", function () { if (Ed.selected) markActive(Ed.selected); });

	// Clicks on the floating bar over a selected image.
	editor.addEventListener("click", function (e) {
		var btn = e.target.closest && e.target.closest(".media-bar [data-do]");
		if (!btn || !Ed.selected) return;

		var fig = Ed.selected;
		var m = mediaOf(fig);
		var act = btn.dataset.do;

		if (act.indexOf("a-") === 0) {
			Ed.edit(function () {
				["a-left", "a-center", "a-right"].forEach(function (a) { fig.classList.remove(a); });
				fig.classList.add(act);
				markActive(fig);
			});
		} else if (act.indexOf("w-") === 0 && m) {
			Ed.edit(function () {
				var w = Math.round(editor.clientWidth * Number(act.slice(2)) / 100);
				setSize(m, w, ratioOf(m));
			});
		} else if (act === "alt" && m) {
			Ed.askText({
				anchor: btn,
				title: "Image description (alt text)",
				value: m.getAttribute("alt") || "",
				placeholder: "Describe the image for people using screen readers",
				hint: "Leave empty if the image is purely decorative.",
				allowEmpty: true,
				onSubmit: function (text) {
					Ed.edit(function () { m.setAttribute("alt", text); });
				}
			});
		} else if (act === "gallery") {
			var next = fig.nextElementSibling, prev = fig.previousElementSibling;
			var partner = (next && next.matches("figure.media")) ? next : ((prev && prev.matches("figure.media")) ? prev : null);
			if (partner) {
				Ed.edit(function () {
					var gal = document.createElement("div");
					gal.className = "gallery";
					gal.setAttribute("contenteditable", "false");
					fig.replaceWith(gal);
					if (partner === prev) { gal.appendChild(partner); gal.appendChild(fig); }
					else { gal.appendChild(fig); gal.appendChild(partner); }
					Ed.deselect();
				});
			} else {
				Ed.edit(function () {
					var gal = document.createElement("div");
					gal.className = "gallery";
					gal.setAttribute("contenteditable", "false");
					fig.replaceWith(gal);
					gal.appendChild(fig);
					Ed.deselect();
					pendingGalleryEl = gal;
				});
				Ed.pickFiles("image");
			}
		} else if (act === "ungroup") {
			var gal = fig.parentElement;
			if (gal && gal.classList.contains("gallery")) {
				Ed.edit(function () {
					var kids = Ed.$$("figure.media", gal);
					var ref = gal;
					kids.forEach(function (k) { ref.after(k); ref = k; });
					gal.remove();
					Ed.deselect();
				});
			}
		} else if (act === "delete") {
			var parentGal = fig.parentElement;
			if (parentGal && parentGal.classList.contains("gallery")) {
				Ed.edit(function () {
					fig.remove();
					Ed.selected = null;
					Ed.emit("deselect");
					var left = Ed.$$("figure.media", parentGal);
					if (left.length === 1) parentGal.replaceWith(left[0]);
					else if (left.length === 0) parentGal.remove();
				});
			} else {
				Ed.deleteBlock(fig);
			}
		}
	});

	// Keep the editor focused when pressing buttons on the bar.
	editor.addEventListener("mousedown", function (e) {
		var ui = e.target.closest && e.target.closest("[data-ui]");
		if (ui) { e.preventDefault(); return; }

		var obj = e.target.closest && e.target.closest("figure.media, .embed, hr");

		if (!obj) {
			Ed.deselect();
			if (e.target === editor && editor.lastElementChild && Ed.isObject(editor.lastElementChild)) {
				var p = Ed.newParagraph();
				editor.appendChild(p);
				setTimeout(function () { Ed.caretToStart(p); }, 0);
			}
			return;
		}

		// Clicking a caption edits the caption; it does not select the image.
		if (e.target.closest("figcaption")) { Ed.deselect(); return; }

		if (obj.matches("figure.media") && obj.hasAttribute("data-uploading")) return;

		// Videos keep their native controls working.
		if (!(e.target.tagName === "VIDEO")) e.preventDefault();
		Ed.selectObject(obj);
	});

	document.addEventListener("mousedown", function (e) {
		if (!Ed.selected) return;
		if (editor.contains(e.target) || e.target.closest(".menu,.popover,.bubble")) return;
		Ed.deselect();
	});

	Ed.addKeyHandler(function (e) {
		var obj = Ed.selected;
		if (!obj) return false;

		var next = obj.nextElementSibling, prev = obj.previousElementSibling;

		switch (e.key) {
			case "Backspace":
			case "Delete":
				Ed.deleteBlock(obj);
				return true;
			case "Enter":
				Ed.deselect();
				if (next && !Ed.isObject(next)) {
					Ed.caretToStart(next);
				} else {
					Ed.edit(function () {
						var p = Ed.newParagraph();
						obj.after(p);
						Ed.caretToStart(p);
					});
				}
				return true;
			case "ArrowDown":
			case "ArrowRight":
				Ed.deselect();
				if (next) {
					if (Ed.isObject(next)) Ed.selectObject(next);
					else Ed.caretToStart(next);
				}
				return true;
			case "ArrowUp":
			case "ArrowLeft":
				Ed.deselect();
				if (prev) {
					if (Ed.isObject(prev)) Ed.selectObject(prev);
					else Ed.caretToEnd(prev);
				}
				return true;
			case "Escape":
				Ed.deselect();
				return true;
		}

		if (!Ed.mod(e) && e.key.length === 1) {
			Ed.deselect();
			if (next) Ed.caretToStart(next);
		}

		return false;
	}, 5);

	// ── Uploading ──────────────────────────────────────────────────

	var EXT_FOR_TYPE = { "image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "video/mp4": ".mp4", "video/webm": ".webm" };

	function kindOf(file) {
		if (/^video\//.test(file.type) || /\.(mp4|webm)$/i.test(file.name)) return "video";
		if (/^image\//.test(file.type) || /\.(png|jpe?g|gif|webp)$/i.test(file.name)) return "image";
		return null;
	}

	function uploadName(file) {
		return /\.[A-Za-z0-9]+$/.test(file.name) ? file.name : "upload" + (EXT_FOR_TYPE[file.type] || "");
	}

	function send(fd, onProgress) {
		return new Promise(function (resolve, reject) {
			var x = new XMLHttpRequest();
			x.open("POST", "/admin/media");
			x.setRequestHeader("X-CSRF-Token", Ed.csrf);
			x.setRequestHeader("Accept", "application/json");
			x.responseType = "json";
			x.upload.onprogress = function (e) { if (e.lengthComputable) onProgress(e.loaded / e.total); };
			x.onload = function () {
				if (x.status >= 200 && x.status < 300 && x.response) resolve(x.response);
				else reject({ status: x.status });
			};
			x.onerror = function () { reject({ status: 0 }); };
			x.send(fd);
		});
	}

	function reasonFor(status) {
		return {
			0: "network error",
			401: "your session expired — log in again in another tab",
			413: "the file is too large",
			415: "that file type is not supported"
		}[status] || "server error";
	}

	function placeholder(file, kind) {
		var fig = document.createElement("figure");
		fig.className = "media a-center is-uploading";
		fig.setAttribute("contenteditable", "false");
		fig.setAttribute("data-uploading", "1");

		var url = null;
		if (kind === "image") {
			var img = document.createElement("img");
			url = URL.createObjectURL(file);
			img.src = url;
			img.alt = "";
			fig.appendChild(img);
		} else {
			var box = document.createElement("div");
			box.className = "upload-placeholder";
			fig.appendChild(box);
		}

		var label = document.createElement("div");
		label.className = "upload-progress";
		label.setAttribute("data-ui", "");
		label.setAttribute("role", "status");
		label.textContent = "Uploading…";
		fig.appendChild(label);

		return { fig: fig, label: label, url: url };
	}

	function uploadOne(file, after) {
		var kind = kindOf(file);
		if (!kind) {
			Ed.notice("Unsupported file: " + file.name);
			return Promise.resolve(after);
		}

		var ph = placeholder(file, kind);
		Ed.checkpoint();
		Ed.insertObject(ph.fig, after);
		Ed.changed();

		var fd = new FormData();
		fd.append("file", file, uploadName(file));

		return send(fd, function (p) { ph.label.textContent = p >= 1 ? "Processing…" : "Uploading " + Math.round(p * 100) + "%"; })
			.then(function (data) {
				if (!editor.contains(ph.fig)) return null;

				var fig = ph.fig;
				fig.classList.remove("is-uploading");
				fig.removeAttribute("data-uploading");
				ph.label.remove();

				if (kind === "image") {
					var img = fig.querySelector("img");
					img.src = data.url;
					if (data.width) { img.setAttribute("width", data.width); img.setAttribute("height", data.height); }
					if (ph.url) setTimeout(function () { URL.revokeObjectURL(ph.url); }, 4000);
				} else {
					var video = document.createElement("video");
					video.setAttribute("controls", "");
					video.setAttribute("preload", "metadata");
					video.src = data.url;
					fig.replaceChild(video, fig.querySelector(".upload-placeholder"));
				}

				Ed.decorate(editor);
				Ed.changed();
				Ed.checkpoint();
				Ed.notice(data.note ? file.name + ": " + data.note : "Added " + file.name);

				return fig;
			})
			.catch(function (err) {
				if (editor.contains(ph.fig)) { ph.fig.remove(); Ed.changed(); }
				Ed.notice("Upload failed: " + reasonFor(err && err.status), true);
				return after;
			});
	}

	var queue = Promise.resolve();
	var pendingGalleryEl = null;
	var wantNewGallery = false;

	function dedupeFiles(files) {
		var seen = {};
		return files.filter(function (f) {
			var k = (f.name || "") + ":" + f.size + ":" + (f.type || "");
			if (seen[k]) return false;
			seen[k] = true;
			return true;
		});
	}

	function insertIntoGallery(gal, fig) {
		if (!gal || !editor.contains(gal)) return;
		gal.appendChild(fig);
	}

	// Upload files one after another so they keep their order.
	Ed.uploadFiles = function (files, after) {
		Ed.saveSel();
		files = dedupeFiles(files);
		if (!files.length) return;

		var targetGallery = pendingGalleryEl;
		pendingGalleryEl = null;

		if (!targetGallery && wantNewGallery && files.length >= 1) {
			wantNewGallery = false;
			targetGallery = document.createElement("div");
			targetGallery.className = "gallery";
			targetGallery.setAttribute("contenteditable", "false");
			Ed.edit(function () {
				Ed.insertObject(targetGallery, after);
			});
		}
		wantNewGallery = false;

		files.forEach(function (file) {
			queue = queue.then(function () {
				if (targetGallery && editor.contains(targetGallery)) {
					return uploadOneToGallery(file, targetGallery);
				}
				return uploadOne(file, after).then(function (fig) { if (fig) after = fig; });
			});
		});
	};

	function uploadOneToGallery(file, gal) {
		if (kindOf(file) !== "image") {
			Ed.notice("Galleries only accept images");
			return Promise.resolve(null);
		}
		var ph = placeholder(file, "image");
		Ed.checkpoint();
		insertIntoGallery(gal, ph.fig);
		Ed.changed();

		var fd = new FormData();
		fd.append("file", file, uploadName(file));
		return send(fd, function (p) { ph.label.textContent = p >= 1 ? "Processing…" : "Uploading " + Math.round(p * 100) + "%"; })
			.then(function (data) {
				if (!editor.contains(ph.fig)) return null;
				var fig = ph.fig;
				fig.classList.remove("is-uploading");
				fig.removeAttribute("data-uploading");
				ph.label.remove();
				var img = fig.querySelector("img");
				img.src = data.url;
				if (data.width) { img.setAttribute("width", data.width); img.setAttribute("height", data.height); }
				if (ph.url) setTimeout(function () { URL.revokeObjectURL(ph.url); }, 4000);
				Ed.decorate(editor);
				Ed.changed();
				Ed.checkpoint();
				return fig;
			})
			.catch(function (err) {
				if (editor.contains(ph.fig)) { ph.fig.remove(); Ed.changed(); }
				Ed.notice("Upload failed: " + reasonFor(err && err.status), true);
				return null;
			});
	}

	Ed.pickGallery = function () {
		wantNewGallery = true;
		Ed.pickFiles("image");
	};

	Ed.pickFiles = function (kind) {
		Ed.saveSel();
		document.getElementById(kind === "video" ? "file-video" : "file-image").click();
	};

	Ed.insertImageURL = function (url) {
		if (!url) return;
		Ed.restoreSel();
		Ed.edit(function () {
			var fig = document.createElement("figure");
			fig.className = "media a-center";
			var img = document.createElement("img");
			img.src = url;
			img.alt = "";
			fig.appendChild(img);
			Ed.insertObject(fig);
		});
	};

	["file-image", "file-video"].forEach(function (id) {
		var input = document.getElementById(id);
		if (!input) return;

		input.addEventListener("change", function () {
			var files = Array.prototype.slice.call(input.files);
			input.value = "";
			if (files.length) Ed.uploadFiles(files);
		});
	});

	Ed.promptYouTube = function (anchor) {
		Ed.saveSel();
		Ed.askText({
			anchor: anchor,
			title: "Embed a YouTube video",
			placeholder: "https://www.youtube.com/watch?v=…",
			onSubmit: function (url) {
				var id = Ed.youtubeId(url);
				if (!id) { Ed.notice("That does not look like a YouTube link", true); return; }
				Ed.insertEmbed(id);
			}
		});
	};

	// ── Drag & drop files ──────────────────────────────────────────

	function hasFiles(e) {
		return e.dataTransfer && Array.prototype.indexOf.call(e.dataTransfer.types || [], "Files") !== -1;
	}

	function blockAtPoint(y) {
		var hit = null;
		Array.prototype.forEach.call(editor.children, function (child) {
			if (child.getBoundingClientRect().top <= y) hit = child;
		});
		return hit;
	}

	if (surface) {
		surface.addEventListener("dragover", function (e) {
			if (!hasFiles(e)) return;
			e.preventDefault();
			surface.classList.add("is-dragging");
		});

		["dragleave", "dragend"].forEach(function (name) {
			surface.addEventListener(name, function (e) {
				if (e.relatedTarget && surface.contains(e.relatedTarget)) return;
				surface.classList.remove("is-dragging");
			});
		});

		surface.addEventListener("drop", function (e) {
			surface.classList.remove("is-dragging");
			if (!hasFiles(e)) return;

			e.preventDefault();
			var files = Array.prototype.slice.call(e.dataTransfer.files);
			Ed.uploadFiles(files, blockAtPoint(e.clientY));
		});
	}

	// A file dropped outside the page area must not navigate away.
	document.addEventListener("dragover", function (e) { if (hasFiles(e)) e.preventDefault(); });
	document.addEventListener("drop", function (e) { if (hasFiles(e) && !(surface && surface.contains(e.target))) e.preventDefault(); });
})();
