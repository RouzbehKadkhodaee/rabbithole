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

	// Copy URL buttons on dashboard and media library.
	document.querySelectorAll("[data-copy-url]").forEach(function (btn) {
		var original = btn.textContent;
		btn.addEventListener("click", function () {
			var url = new URL(btn.dataset.copyUrl, location.origin).href;
			if (!navigator.clipboard) return;
			navigator.clipboard.writeText(url).then(function () {
				btn.textContent = "Copied!";
				setTimeout(function () { btn.textContent = original; }, 1600);
			}).catch(function () {});
		});
	});

	// Show / hide password toggles.
	document.querySelectorAll("[data-toggle-pw]").forEach(function (btn) {
		var target = document.getElementById(btn.dataset.togglePw);
		if (!target) return;
		btn.addEventListener("click", function () {
			var show = target.type === "password";
			target.type = show ? "text" : "password";
			btn.textContent = show ? "Hide" : "Show";
			btn.setAttribute("aria-label", show ? "Hide password" : "Show password");
		});
	});

	// Auto-submit 6-digit TOTP inputs when completed.
	document.querySelectorAll("[data-totp-auto]").forEach(function (input) {
		var submitted = false;
		input.addEventListener("input", function () {
			var digits = input.value.replace(/\D/g, "");
			if (digits !== input.value) input.value = digits;
			if (!submitted && digits.length === 6 && input.form) {
				submitted = true;
				input.form.submit();
			}
		});
	});

	// Character counters on site-pages fields.
	document.querySelectorAll("[data-char-count]").forEach(function (field) {
		var max = Number(field.getAttribute("maxlength")) || 0;
		if (!max) return;
		var counter = document.createElement("small");
		counter.className = "field-help char-counter";
		field.after(counter);
		function sync() {
			var len = Array.from(field.value).length;
			counter.textContent = len + " / " + max;
			counter.classList.toggle("is-near-limit", len >= max * 0.9);
		}
		field.addEventListener("input", sync);
		sync();
	});

	// Markdown preview toggles on site-pages.
	document.querySelectorAll("[data-md-preview]").forEach(function (btn) {
		var ta = document.getElementById(btn.dataset.mdPreview);
		var preview = document.getElementById(btn.dataset.mdPreview + "-preview");
		if (!ta || !preview) return;
		var csrf = ta.form && ta.form.elements._csrf ? ta.form.elements._csrf.value : "";
		btn.addEventListener("click", async function () {
			var showing = !preview.hidden;
			if (showing) {
				preview.hidden = true;
				ta.hidden = false;
				btn.textContent = "Preview";
				return;
			}
			btn.disabled = true;
			try {
				var fd = new URLSearchParams();
				fd.append("text", ta.value);
				var res = await fetch("/admin/markdown", {
					method: "POST",
					headers: { "X-CSRF-Token": csrf, "Accept": "text/html" },
					body: fd
				});
				if (!res.ok) throw new Error(res.status);
				preview.innerHTML = await res.text();
				ta.hidden = true;
				preview.hidden = false;
				btn.textContent = "Edit";
			} catch (e) {
				preview.hidden = true;
				ta.hidden = false;
			} finally {
				btn.disabled = false;
			}
		});
	});
})();
