// Article-only enhancements. Reading, section links, and contents work without JS.
(function () {
	"use strict";
	var body = document.getElementById("article-body");
	if (!body) return;
	var header = document.querySelector(".site-header");
	var progress = document.getElementById("reading-progress");
	var headings = Array.from(body.querySelectorAll("h1[id],h2[id],h3[id],h4[id]"));
	var contents = Array.from(document.querySelectorAll(".table-of-contents a"));
	var mobileContents = document.querySelector(".mobile-contents details");
	if (mobileContents) mobileContents.open = false;
	if (progress) progress.hidden = false;

	headings.forEach(function (heading) {
		var link = document.createElement("a");
		link.className = "heading-anchor";
		link.href = "#" + encodeURIComponent(heading.id);
		link.textContent = "#";
		link.setAttribute("aria-label", "Link to section: " + heading.textContent);
		heading.tabIndex = -1;
		heading.appendChild(link);
	});
	contents.forEach(function (link) {
		link.addEventListener("click", function () {
			if (mobileContents && mobileContents.contains(link)) mobileContents.open = false;
			var heading = document.getElementById(decodeURIComponent(link.hash.slice(1)));
			if (heading) {
				var parent = heading.parentElement;
				while (parent && parent !== body) { if (parent.tagName === "DETAILS") parent.open = true; parent = parent.parentElement; }
				requestAnimationFrame(function () { heading.focus({preventScroll:true}); });
			}
		});
	});

	var queued = false;
	function updateReading() {
		queued = false;
		var offset = header ? header.getBoundingClientRect().height + 24 : 24;
		var bounds = body.getBoundingClientRect();
		var distance = bounds.height - window.innerHeight + offset;
		var value = distance > 0 ? (offset - bounds.top) / distance * 100 : (bounds.bottom <= window.innerHeight ? 100 : 0);
		if (progress) progress.value = Math.max(0, Math.min(100, value));
		var active = null;
		for (var i = 0; i < headings.length; i++) {
			if (!headings[i].getClientRects().length) continue;
			if (headings[i].getBoundingClientRect().top <= offset + 48) active = headings[i];
			else break;
		}
		contents.forEach(function (link) {
			var selected = active && decodeURIComponent(link.hash.slice(1)) === active.id;
			if (selected) link.setAttribute("aria-current", "location");
			else link.removeAttribute("aria-current");
		});
	}
	function scheduleReading() {
		if (!queued) { queued = true; requestAnimationFrame(updateReading); }
	}
	window.addEventListener("scroll", scheduleReading, {passive:true});
	window.addEventListener("resize", scheduleReading);
	window.addEventListener("load", scheduleReading);
	if (window.ResizeObserver) new ResizeObserver(scheduleReading).observe(body);
	updateReading();
	if (document.fonts) document.fonts.ready.then(scheduleReading);

	var status = document.createElement("p");
	status.className = "sr-only";
	status.setAttribute("role", "status");
	body.after(status);

	body.querySelectorAll("pre").forEach(function (pre) {
		var code = pre.querySelector("code");
		if (!code) return;
		var block = document.createElement("div");
		block.className = "code-block";
		var tools = document.createElement("div");
		tools.className = "code-tools";
		var language = document.createElement("span");
		var match = code.className.match(/(?:^|\s)language-([\w+-]+)/);
		language.textContent = match ? match[1] : "Code";
		var copy = document.createElement("button");
		copy.type = "button"; copy.className = "code-copy"; copy.textContent = "Copy";
		copy.setAttribute("aria-label", "Copy code");
		function selectCode() {
			var range = document.createRange();
			range.selectNodeContents(code);
			var selection = window.getSelection();
			selection.removeAllRanges(); selection.addRange(range);
			status.textContent = "Code selected. Press Control+C or Command+C to copy.";
		}
		copy.addEventListener("click", function () {
			if (!navigator.clipboard) { selectCode(); return; }
			navigator.clipboard.writeText(code.textContent).then(function () {
				copy.textContent = "Copied"; status.textContent = "Code copied to clipboard.";
				setTimeout(function () { copy.textContent = "Copy"; }, 1800);
			}).catch(selectCode);
		});
		tools.append(language, copy); pre.before(block); block.append(tools, pre);
	});

	var copyLink = document.getElementById("copy-post-link");
	if (copyLink) {
		var share = copyLink.parentElement;
		var copyStatus = share.querySelector('[role="status"]');
		var linkField = share.querySelector("input");
		share.hidden = false;
		var copyResetTimer = null;
		copyLink.addEventListener("click", async function () {
			var canonical = document.querySelector('link[rel="canonical"]');
			var url = new URL(canonical ? canonical.href : location.href);
			url.hash = "";
			try {
				await navigator.clipboard.writeText(url.href);
				linkField.hidden = true;
				copyLink.textContent = "Copied";
				copyStatus.textContent = "Link copied.";
				clearTimeout(copyResetTimer);
				copyResetTimer = setTimeout(function () {
					copyLink.textContent = "Copy link";
					copyStatus.textContent = "";
				}, 1800);
			} catch (error) {
				linkField.value = url.href;
				linkField.hidden = false;
				linkField.select();
				copyStatus.textContent = "Copy the selected link.";
			}
		});
	}

	if (typeof HTMLDialogElement === "undefined") return;
	var images = Array.from(body.querySelectorAll("img")).filter(function (image) {
		return !(image.closest("picture") || image).closest("a,button");
	});
	if (!images.length) return;

	function viewerButton(label, className) {
		var button = document.createElement("button");
		button.type = "button";
		button.className = className;
		button.textContent = label;
		return button;
	}

	var viewer = document.createElement("dialog");
	viewer.className = "image-viewer";
	viewer.setAttribute("aria-label", "Image preview");
	var close = viewerButton("Close ×", "viewer-close");
	var enlarged = document.createElement("img");
	var mediaButton = viewerButton("", "viewer-media");
	mediaButton.appendChild(enlarged);
	var caption = document.createElement("p");
	caption.className = "viewer-caption";
	var navigation = document.createElement("div");
	navigation.className = "viewer-navigation";
	navigation.hidden = images.length < 2;
	var previous = viewerButton("← Previous", "button");
	var next = viewerButton("Next →", "button");
	var counter = document.createElement("span");
	counter.setAttribute("role", "status");
	navigation.append(previous, counter, next);
	viewer.append(close, mediaButton, caption, navigation);
	document.body.appendChild(viewer);

	var opener = null;
	var current = 0;
	function show(index) {
		current = (index + images.length) % images.length;
		var image = images[current];
		enlarged.src = image.currentSrc || image.src;
		enlarged.alt = image.alt;
		var action = images.length > 1 ? "Next image" : "Close image preview";
		mediaButton.setAttribute("aria-label", image.alt ? image.alt + ". " + action : action);
		var figure = image.closest("figure");
		var description = figure && figure.querySelector("figcaption");
		caption.textContent = description ? description.textContent : image.alt;
		caption.hidden = !caption.textContent;
		counter.textContent = (current + 1) + " of " + images.length;
	}
	close.addEventListener("click", function () { viewer.close(); });
	previous.addEventListener("click", function () { show(current - 1); });
	next.addEventListener("click", function () { show(current + 1); });
	mediaButton.addEventListener("click", function () {
		if (images.length > 1) show(current + 1);
		else viewer.close();
	});
	viewer.addEventListener("keydown", function (event) {
		if (images.length < 2 || (event.key !== "ArrowLeft" && event.key !== "ArrowRight")) return;
		event.preventDefault();
		show(current + (event.key === "ArrowRight" ? 1 : -1));
	});
	viewer.addEventListener("click", function (event) { if (event.target === viewer) viewer.close(); });
	viewer.addEventListener("close", function () {
		document.documentElement.classList.remove("has-image-viewer");
		enlarged.removeAttribute("src");
		if (opener) opener.focus({preventScroll:true});
	});
	images.forEach(function (image, index) {
		var media = image.closest("picture") || image;
		var button = viewerButton("", "image-zoom");
		button.setAttribute("aria-haspopup", "dialog");
		button.setAttribute("aria-label", image.alt ? "Enlarge image: " + image.alt : "Enlarge image");
		media.before(button);
		button.appendChild(media);
		button.addEventListener("click", function () {
			opener = button;
			show(index);
			viewer.showModal();
			close.focus();
			document.documentElement.classList.add("has-image-viewer");
		});
	});
})();
