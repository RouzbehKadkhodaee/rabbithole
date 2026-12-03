// Mobile-friendly progress entry without a separate editor or frontend framework.
(function () {
	"use strict";
	var form = document.getElementById("progress-form");
	if (form) {
		var select = form.elements.id;
		var progress = form.elements.progress;
		var status = form.elements.status;
		var rating = form.elements.rating;
		var note = form.elements.note;
		var save = form.querySelector('button[type="submit"]');

		function changedFields() {
			var item = select.selectedOptions[0].dataset;
			return {
				status: status.value !== "" && status.value !== item.status,
				progress: item.kind !== "film" && progress.value !== "" && Number(progress.value) !== Number(item.progress),
				rating: rating.value !== "" && (item.rating === "" || Number(rating.value) !== Number(item.rating))
			};
		}

		function syncSave() {
			var changes = changedFields();
			save.disabled = !select.value || !(changes.status || changes.progress || changes.rating || note.value.trim());
		}

		form.addEventListener("formdata", function (event) {
			var changes = changedFields();
			Object.keys(changes).forEach(function (key) {
				if (!changes[key]) event.formData.delete(key);
			});
		});

		function populate(preserve) {
			var item = select.selectedOptions[0].dataset;
			document.getElementById("quick-progress-field").hidden = item.kind === "film";
			progress.disabled = item.kind === "film";
			document.getElementById("quick-progress-label").textContent =
				({chapters: "Current chapter", pages: "Current page", episodes: "Current episode", minutes: "Minutes listened", percent: "Progress (%)"})[item.unit] || "Progress";
			document.getElementById("quick-total").textContent = Number(item.total) > 0
				? "of " + item.total + (item.unit === "percent" ? "%" : " " + item.unit)
				: (select.value ? "Total not set" : "");
			progress.max = Number(item.total) > 0 ? item.total : "1000000";
			if (!preserve) {
				progress.value = item.progress || "";
				status.value = item.status || "";
				rating.value = item.rating || "";
			}
			syncSave();
		}

		var submitted = false;
		select.addEventListener("change", function () { populate(false); });
		form.addEventListener("input", syncSave);
		form.addEventListener("change", syncSave);
		form.addEventListener("submit", function (event) {
			if (save.disabled) event.preventDefault();
			else submitted = true;
		});
		window.addEventListener("beforeunload", function (event) {
			if (!submitted && note.value.trim()) {
				event.preventDefault();
				event.returnValue = "";
			}
		});
		populate(form.dataset.restoredDraft === "1");
	}
	var metadata = document.getElementById("library-form");
	if (metadata) {
		var kind = document.getElementById("item-kind");
		var unit = document.getElementById("item-unit");
		var total = document.getElementById("item-total");
		var progressLabel = document.getElementById("item-progress-label");
		var totalLabel = document.getElementById("item-total-label");

		function syncProgress() {
			document.getElementById("item-progress-fields").hidden = kind.value === "film";
			if (unit.value === "percent") total.value = "100";
			total.readOnly = unit.value === "percent";
			progressLabel.textContent = unit.value === "minutes" ? "Minutes listened" : "Current progress";
			totalLabel.textContent = unit.value === "minutes" ? "Total minutes" : "Total";
		}

		kind.addEventListener("change", function () {
			unit.value = ({film: "percent", project: "percent", podcast: "minutes"})[kind.value] || "chapters";
			total.value = "0";
			syncProgress();
		});
		unit.addEventListener("change", syncProgress);
		syncProgress();
	}
})();
