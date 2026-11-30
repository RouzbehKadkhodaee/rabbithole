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
		if (event.key === "Escape" && search.open) {
			search.open = false;
			search.querySelector("summary").focus();
		}
	});
})();
