// Dashboard script: delete confirmations and avatar upload.
(function () {
	"use strict";

	document.querySelectorAll("form[data-confirm]").forEach(function (form) {
		form.addEventListener("submit", function (e) {
			if (!window.confirm(form.dataset.confirm)) e.preventDefault();
		});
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
