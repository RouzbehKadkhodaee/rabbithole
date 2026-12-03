document.querySelectorAll("[data-image-upload]").forEach(function (field) {
	"use strict";
	var form = field.closest("form");
	var file = field.querySelector("[data-image-file]");
	var url = field.querySelector("[data-image-url]");
	var preview = field.querySelector("[data-image-preview]");
	var remove = field.querySelector("[data-image-remove]");
	var libraryBtn = field.querySelector("[data-image-library]");
	var picker = field.querySelector("[data-image-picker]");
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

	if (libraryBtn && picker) {
		libraryBtn.addEventListener("click", async function () {
			if (!picker.hidden) { picker.hidden = true; return; }
			picker.textContent = "Loading library…";
			picker.hidden = false;
			try {
				var res = await fetch("/admin/media/list", { headers: { "Accept": "application/json" } });
				if (!res.ok) throw new Error(res.status);
				var items = await res.json();
				picker.textContent = "";
				if (!items.length) {
					picker.textContent = "No uploaded images yet.";
					return;
				}
				items.slice(0, 36).forEach(function (item) {
					var btn = document.createElement("button");
					btn.type = "button";
					btn.className = "library-pick-item";
					btn.title = item.key + " (" + item.size + ")";
					var img = document.createElement("img");
					img.src = item.url;
					img.alt = item.key;
					img.loading = "lazy";
					btn.appendChild(img);
					btn.addEventListener("click", function () {
						showImage(item.url);
						picker.hidden = true;
						status.textContent = "Image ready. Save to apply.";
					});
					picker.appendChild(btn);
				});
			} catch (e) {
				picker.textContent = "Could not load media library.";
			}
		});
	}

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
