// Refresh cached listening metadata only while the Now page is visible.
(function(){
	"use strict";
	var card=document.getElementById("listening-card");if(!card)return;
	var timer=null,controller=null;
	function safeURL(value,prefix){return typeof value==="string"&&value.indexOf(prefix)===0?value:"";}
	function paintTime(selector, value, shouldShow) {
		var line = card.querySelector(selector);
		var date = value ? new Date(value) : null;
		line.hidden = !shouldShow || !date || !(date.getUTCFullYear() > 1);
		if (line.hidden) return;
		var time = line.querySelector("time");
		time.dateTime = value;
		time.textContent = date.toLocaleString("en-GB", {
			day: "2-digit", month: "short", year: "numeric",
			hour: "2-digit", minute: "2-digit", timeZone: card.dataset.timezone || "UTC"
		});
	}
	function paint(view){
		var track=view.track||{},favorites=view.favorites||[];
		card.hidden=!track.name&&!favorites.length;
		var row=card.querySelector(".listening-track");row.hidden=!track.name;
		card.querySelector("[data-listening-status]").textContent=view.playing?"Playing now":"Recently played";
		card.querySelector(".listening-dot").classList.toggle("is-playing",!!view.playing);
		card.querySelector(".track-name").textContent=track.name||"";
		card.querySelector(".track-artist").textContent=track.artist||"";
		card.querySelector(".track-link").href=safeURL(track.url,"https://open.spotify.com/")||"https://open.spotify.com/";
		var art=card.querySelector(".track-art"),image=safeURL(track.artwork,"https://");art.hidden=!image;if(image)art.src=image;else art.removeAttribute("src");
		var list=card.querySelector(".listening-favorites ol");list.textContent="";
		card.querySelector(".listening-favorites").hidden=!favorites.length;
		favorites.forEach(function (item) {
			var li = document.createElement("li");
			var link = document.createElement("a");
			var copy = document.createElement("span");
			var name = document.createElement("strong");
			var artist = document.createElement("span");
			link.href = safeURL(item.url, "https://open.spotify.com/") || "https://open.spotify.com/";
			link.rel = "noopener noreferrer";
			var artwork = safeURL(item.artwork, "https://");
			if (artwork) {
				var cover = document.createElement("img");
				cover.className = "favorite-art";
				cover.src = artwork;
				cover.alt = "";
				cover.width = cover.height = 40;
				cover.loading = "lazy";
				cover.decoding = "async";
				link.appendChild(cover);
			}
			copy.className = "favorite-copy";
			name.textContent = item.name;
			artist.textContent = item.artist;
			name.dir = artist.dir = "auto";
			copy.append(name, artist);
			link.appendChild(copy);
			li.appendChild(link);
			list.appendChild(li);
		});
		paintTime(".listening-updated", view.updated, true);
		paintTime(".listening-played", view.played_at, !view.playing);
		card.querySelector(".listening-offline").hidden = true;
	}
	function update(){
		clearTimeout(timer);if(document.hidden)return;
		controller=new AbortController();var timeout=setTimeout(function(){controller.abort();},8000);
		fetch("/api/listening",{signal:controller.signal,headers:{Accept:"application/json"},cache:"no-store"})
			.then(function(response){if(response.status===204){card.hidden=true;return null;}if(!response.ok)throw new Error("unavailable");return response.json();})
			.then(function(view){if(view)paint(view);})
			.catch(function(error){
				if (error.name === "AbortError" && document.hidden) return;
				var label = card.querySelector("[data-listening-status]");
				if (label.textContent === "Playing now") label.textContent = "Last seen playing";
				card.querySelector(".listening-dot").classList.remove("is-playing");
				card.querySelector(".listening-offline").hidden = card.hidden;
			})
			.finally(function(){clearTimeout(timeout);if(!document.hidden)timer=setTimeout(update,60000);});
	}
	document.addEventListener("visibilitychange",function(){clearTimeout(timer);if(document.hidden&&controller)controller.abort();else update();});
	window.addEventListener("pagehide",function(){clearTimeout(timer);if(controller)controller.abort();});
	timer=setTimeout(update,60000);
})();
