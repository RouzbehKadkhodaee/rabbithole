// Progressive dark/light theme toggle: applies stored preference before
// first paint (sync in <head>) and wires a header toggle button.
(function () {
	"use strict";

	var root = document.documentElement;
	var stored = null;
	try { stored = localStorage.getItem("theme"); } catch (e) { /* ignore */ }
	if (stored === "light" || stored === "dark") {
		root.setAttribute("data-theme", stored);
	}

	function currentTheme() {
		var explicit = root.getAttribute("data-theme");
		if (explicit === "light" || explicit === "dark") return explicit;
		return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
	}

	function iconSVG(theme) {
		if (theme === "dark") {
			return '<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/></svg>';
		}
		return '<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/></svg>';
	}

	function syncButton(btn) {
		var cur = currentTheme();
		var next = cur === "dark" ? "light" : "dark";
		btn.innerHTML = iconSVG(cur);
		btn.setAttribute("aria-label", "Switch to " + next + " mode");
		btn.setAttribute("title", "Switch to " + next + " mode");
	}

	document.addEventListener("DOMContentLoaded", function () {
		var nav = document.querySelector(".site-header .nav-links");
		if (!nav) return;

		var btn = document.createElement("button");
		btn.type = "button";
		btn.className = "theme-toggle";
		btn.id = "theme-toggle";
		syncButton(btn);

		btn.addEventListener("click", function () {
			var next = currentTheme() === "dark" ? "light" : "dark";
			root.setAttribute("data-theme", next);
			try { localStorage.setItem("theme", next); } catch (e) { /* ignore */ }
			syncButton(btn);
		});

		nav.appendChild(btn);
	});
})();
