// Mobile-friendly progress entry without a separate editor or frontend framework.
(function () {
	"use strict";
	var form=document.getElementById("progress-form");
	if(form){
		var select=document.getElementById("update-item");
		function populate(preserve){
			var option=select.selectedOptions[0];if(!option||!option.value)return;
			var data=option.dataset, progress=document.getElementById("quick-progress");
			document.getElementById("quick-progress-field").hidden=data.kind==="film";
			document.getElementById("quick-progress-label").textContent=({chapters:"Current chapter",pages:"Current page",episodes:"Current episode",percent:"Progress (%)"})[data.unit]||"Progress";
			document.getElementById("quick-total").textContent=Number(data.total)>0?"of "+data.total+(data.unit==="percent"?"%":" "+data.unit):"Total not set";
			progress.max=Number(data.total)>0?data.total:"1000000";
			if(!preserve){progress.value=data.progress;document.getElementById("quick-status").value=data.status;document.getElementById("quick-rating").value=data.rating;}
		}
		select.addEventListener("change",function(){populate(false);});populate(form.dataset.hasNote==="1");
		var note=document.getElementById("quick-note"),dirty=false;
		note.addEventListener("input",function(){dirty=!!note.value.trim();});
		form.addEventListener("submit",function(){if(form.checkValidity())dirty=false;});
		window.addEventListener("beforeunload",function(event){if(dirty){event.preventDefault();event.returnValue="";}});
	}
	var metadata=document.getElementById("library-form");
	if(metadata){
		var kind=document.getElementById("item-kind"),unit=document.getElementById("item-unit");
		function syncProgress(){
			document.getElementById("item-progress-fields").hidden=kind.value==="film";
			var total=document.getElementById("item-total");
			if(unit.value==="percent")total.value="100";
			total.readOnly=unit.value==="percent";
		}
		kind.addEventListener("change",function(){if(kind.value==="project"||kind.value==="film")unit.value="percent";else if(kind.value==="podcast")unit.value="episodes";else unit.value="chapters";syncProgress();});
		unit.addEventListener("change",syncProgress);syncProgress();
	}
})();
