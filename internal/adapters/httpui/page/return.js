const d = JSON.parse(document.getElementById("data").textContent);
localStorage.setItem("chef_key", d.key);
location.replace(d.next);
