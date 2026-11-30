// Refresh cached listening metadata only while the Now page is visible.
(function(){
	"use strict";
	var card=document.getElementById("listening-card");if(!card)return;
	var timer=null,controller=null;
	function safeURL(value,prefix){return typeof value==="string"&&value.indexOf(prefix)===0?value:"";}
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
		favorites.forEach(function(item){var li=document.createElement("li"),a=document.createElement("a"),name=document.createElement("strong"),artist=document.createElement("span");a.href=safeURL(item.url,"https://open.spotify.com/")||"https://open.spotify.com/";a.rel="noopener noreferrer";name.textContent=item.name;artist.textContent=item.artist;name.dir=artist.dir="auto";a.append(name,artist);li.appendChild(a);list.appendChild(li);});
		if(view.updated){var time=card.querySelector("time");time.dateTime=view.updated;time.textContent=new Date(view.updated).toLocaleTimeString("en-GB",{hour:"2-digit",minute:"2-digit",timeZone:card.dataset.timezone||"UTC"});}
	}
	function update(){
		clearTimeout(timer);if(document.hidden)return;
		controller=new AbortController();var timeout=setTimeout(function(){controller.abort();},8000);
		fetch("/api/listening",{signal:controller.signal,headers:{Accept:"application/json"},cache:"no-store"})
			.then(function(response){if(response.status===204){card.hidden=true;return null;}if(!response.ok)throw new Error("unavailable");return response.json();})
			.then(function(view){if(view)paint(view);})
			.catch(function(){card.querySelector("[data-listening-status]").textContent="Last checked";card.querySelector(".listening-dot").classList.remove("is-playing");})
			.finally(function(){clearTimeout(timeout);if(!document.hidden)timer=setTimeout(update,60000);});
	}
	document.addEventListener("visibilitychange",function(){clearTimeout(timer);if(document.hidden&&controller)controller.abort();else update();});
	window.addEventListener("pagehide",function(){clearTimeout(timer);if(controller)controller.abort();});
	timer=setTimeout(update,60000);
})();
