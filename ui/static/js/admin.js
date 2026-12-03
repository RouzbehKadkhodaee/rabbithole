// Admin action menus, delete confirmations, and avatar upload.
(function () {
	"use strict";

	document.querySelectorAll("form[data-confirm]").forEach(function (form) {
		form.addEventListener("submit", function (e) {
			if (!window.confirm(form.dataset.confirm)) e.preventDefault();
		});
	});

	document.addEventListener("click", function (event) {
		document.querySelectorAll(".admin-menu[open]").forEach(function (menu) {
			if (!menu.contains(event.target)) menu.open = false;
		});
	});

	document.addEventListener("keydown", function (event) {
		if (event.key !== "Escape") return;
		var menu = event.target.closest(".admin-menu[open]");
		if (menu) {
			menu.open = false;
			menu.querySelector("summary").focus();
		}
	});

	var button = document.getElementById("avatar-btn");
	var input = document.getElementById("avatar-file");
	var form = document.getElementById("avatar-form");

	if (button && input && form) {
		button.addEventListener("click", function () { input.click(); });
		input.addEventListener("change", function () {
			if (input.files[0]) form.submit();
		});
	}
})();
