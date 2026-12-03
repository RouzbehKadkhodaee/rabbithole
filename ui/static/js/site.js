// Small enhancements shared by public pages and the admin navigation.
(function () {
	"use strict";
	var search = document.querySelector(".nav-search");
	if (!search) return;
	search.addEventListener("toggle", function () {
		if (search.open) search.querySelector("input").focus();
	});
	document.addEventListener("click", function (event) {
		if (search.open && !search.contains(event.target)) search.open = false;
	});
	document.addEventListener("keydown", function (event) {
		if (event.defaultPrevented || event.isComposing) return;
		if (event.key === "Escape" && search.open) {
			search.open = false;
			search.querySelector("summary").focus();
			return;
		}
		if (event.target instanceof Element && (event.target.closest("input,textarea,select") || event.target.isContentEditable)) return;
		if (document.getElementById("post-editor")) return;
		var slash = event.key === "/" && !event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey;
		var shortcut = event.key.toLowerCase() === "k" && (event.metaKey || event.ctrlKey) && !event.altKey && !event.shiftKey;
		if (slash || shortcut) {
			event.preventDefault();
			search.open = true;
			search.querySelector("input").focus();
		}
	});

	var shelfSort = document.getElementById("shelf-sort");
	if (shelfSort && shelfSort.form) {
		var applyBtn = shelfSort.form.querySelector('button[type="submit"]');
		if (applyBtn) applyBtn.hidden = true;
		shelfSort.addEventListener("change", function () {
			shelfSort.form.submit();
		});
	}
})();
