document.querySelectorAll("[data-image-upload]").forEach(function (field) {
	"use strict";
	var form = field.closest("form");
	var file = field.querySelector("[data-image-file]");
	var url = field.querySelector("[data-image-url]");
	var preview = field.querySelector("[data-image-preview]");
	var remove = field.querySelector("[data-image-remove]");
	var status = field.querySelector("[data-image-status]");
	var submit = form.querySelector('button[type="submit"]');

	function showImage(value) {
		url.value = value;
		preview.hidden = remove.hidden = !value;
		if (value) preview.src = value;
		else preview.removeAttribute("src");
	}

	remove.addEventListener("click", function () {
		showImage("");
		status.textContent = "Image removed. Save to apply.";
	});

	file.addEventListener("change", async function () {
		var selected = file.files[0];
		if (!selected) return;

		var body = new FormData();
		body.append("file", selected);
		file.disabled = remove.disabled = submit.disabled = true;
		field.setAttribute("aria-busy", "true");
		status.textContent = "Uploading image…";
		try {
			var response = await fetch("/admin/media?kind=image", {
				method: "POST",
				headers: {
					"Accept": "application/json",
					"X-CSRF-Token": form.elements._csrf.value
				},
				body: body
			});
			if (!response.ok) throw new Error("Upload failed");
			var image = await response.json();
			if (image.kind !== "image" || !image.url.startsWith("/media/")) throw new Error("Invalid image");
			showImage(image.url);
			status.textContent = "Image ready. Save to apply.";
		} catch (error) {
			status.textContent = "Couldn’t upload the image. Try a JPEG, PNG, WebP, or GIF under 32 MB.";
		} finally {
			file.value = "";
			file.disabled = remove.disabled = submit.disabled = false;
			field.removeAttribute("aria-busy");
		}
	});
});
