// Apply the preference before first paint. With no override, CSS follows the OS.
(function () {
	"use strict";

	var root = document.documentElement;
	var modes = ["system", "light", "dark"];
	var mode = "system";
	try {
		var stored = localStorage.getItem("theme");
		if (modes.includes(stored)) mode = stored;
	} catch (error) { /* Keep system preference if storage is unavailable. */ }

	function applyMode() {
		if (mode === "system") root.removeAttribute("data-theme");
		else root.setAttribute("data-theme", mode);
	}

	function iconSVG() {
		var paths = {
			system: '<rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8m-4-4v4"/>',
			light: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/>',
			dark: '<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>'
		};
		return '<svg class="i" viewBox="0 0 24 24" aria-hidden="true">' + paths[mode] + '</svg>';
	}

	function nextMode() { return modes[(modes.indexOf(mode) + 1) % modes.length]; }

	function syncButton(button) {
		var label = "Theme: " + mode + ". Switch to " + nextMode();
		button.innerHTML = iconSVG();
		button.setAttribute("aria-label", label);
		button.title = label;
	}

	applyMode();
	document.addEventListener("DOMContentLoaded", function () {
		var nav = document.querySelector(".site-header .nav-links");
		if (!nav) return;
		var button = document.createElement("button");
		button.type = "button";
		button.className = "theme-toggle";
		button.id = "theme-toggle";
		syncButton(button);

		button.addEventListener("click", function () {
			mode = nextMode();
			applyMode();
			try {
				if (mode === "system") localStorage.removeItem("theme");
				else localStorage.setItem("theme", mode);
			} catch (error) { /* Use the new preference for this page. */ }
			syncButton(button);
		});

		nav.appendChild(button);
	});
})();
