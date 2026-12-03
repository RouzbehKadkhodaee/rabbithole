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
		var decBtn = document.getElementById("quick-dec");
		var incBtn = document.getElementById("quick-inc");

		// Group shelf options by status so active items always appear first.
		(function groupOptions() {
			var groups = [
				["active", "In progress"],
				["paused", "On hold"],
				["finished", "Finished / watched"],
				["abandoned", "Set aside"]
			];
			var selectedVal = select.value;
			var opts = Array.prototype.slice.call(select.querySelectorAll("option[data-status]"));
			if (!opts.length) return;
			opts.forEach(function (o) { o.remove(); });
			groups.forEach(function (g) {
				var matching = opts.filter(function (o) { return o.dataset.status === g[0]; });
				if (!matching.length) return;
				var og = document.createElement("optgroup");
				og.label = g[1];
				matching.forEach(function (o) { og.appendChild(o); });
				select.appendChild(og);
			});
			select.value = selectedVal;
		})();

		function changedFields() {
			var opt = select.selectedOptions[0];
			var item = opt ? opt.dataset : {};
			return {
				status: status.value !== "" && status.value !== item.status,
				progress: item.kind !== "film" && progress.value !== "" && Number(progress.value) !== Number(item.progress),
				rating: rating.value !== "" && (item.rating === "" || Number(rating.value) !== Number(item.rating))
			};
		}

		function syncTotalHelp() {
			var opt = select.selectedOptions[0];
			var item = opt ? opt.dataset : {};
			var total = Number(item.total) || 0;
			var totalEl = document.getElementById("quick-total");
			if (!totalEl) return;
			if (!select.value) { totalEl.textContent = ""; return; }
			if (total > 0) {
				var cur = Math.max(0, Number(progress.value) || 0);
				var pct = Math.min(100, Math.round(cur / total * 100));
				totalEl.textContent = "of " + total + (item.unit === "percent" ? "%" : " " + item.unit + " (" + pct + "%)");
			} else {
				totalEl.textContent = "Total not set";
			}
		}

		function syncSave() {
			var changes = changedFields();
			save.disabled = !select.value || !(changes.status || changes.progress || changes.rating || note.value.trim());
			syncTotalHelp();
		}

		form.addEventListener("formdata", function (event) {
			var changes = changedFields();
			Object.keys(changes).forEach(function (key) {
				if (!changes[key]) event.formData.delete(key);
			});
		});

		function populate(preserve) {
			var opt = select.selectedOptions[0];
			var item = opt ? opt.dataset : {};
			document.getElementById("quick-progress-field").hidden = item.kind === "film";
			progress.disabled = item.kind === "film";
			if (decBtn) decBtn.disabled = !select.value || item.kind === "film";
			if (incBtn) incBtn.disabled = !select.value || item.kind === "film";
			document.getElementById("quick-progress-label").textContent =
				({chapters: "Current chapter", pages: "Current page", episodes: "Current episode", minutes: "Minutes listened", percent: "Progress (%)"})[item.unit] || "Progress";
			progress.max = Number(item.total) > 0 ? item.total : "1000000";
			if (!preserve) {
				progress.value = item.progress || "";
				status.value = item.status || "";
				rating.value = item.rating || "";
			}
			syncSave();
		}

		function stepProgress(delta) {
			if (progress.disabled) return;
			var maxVal = Number(progress.max) || 1000000;
			var next = Math.max(0, Math.min(maxVal, (Number(progress.value) || 0) + delta));
			progress.value = String(next);
			syncSave();
		}
		if (decBtn) decBtn.addEventListener("click", function () { stepProgress(-1); });
		if (incBtn) incBtn.addEventListener("click", function () { stepProgress(1); });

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

	var shelfList = document.getElementById("admin-shelf-list");
	if (shelfList) {
		var filterQ = document.getElementById("shelf-admin-filter");
		var filterKind = document.getElementById("shelf-admin-kind");
		var filterStatus = document.getElementById("shelf-admin-status");
		var items = Array.prototype.slice.call(shelfList.querySelectorAll("article"));
		function applyShelfFilter() {
			var q = (filterQ && filterQ.value || "").trim().toLowerCase();
			var k = filterKind ? filterKind.value : "";
			var s = filterStatus ? filterStatus.value : "";
			items.forEach(function (card) {
				var okKind = !k || card.dataset.kind === k;
				var okStatus = !s || card.dataset.status === s;
				var okQ = !q || (card.dataset.search || "").toLowerCase().indexOf(q) !== -1;
				card.hidden = !(okKind && okStatus && okQ);
			});
		}
		if (filterQ) filterQ.addEventListener("input", applyShelfFilter);
		if (filterKind) filterKind.addEventListener("change", applyShelfFilter);
		if (filterStatus) filterStatus.addEventListener("change", applyShelfFilter);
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
