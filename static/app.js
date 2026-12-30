"use strict";

const $ = (id) => document.getElementById(id);
const list = $("links");
const commands = document.body.dataset.commands.split(" ");
const searchURL = document.body.dataset.search;

const links = new Map(); // name -> URL
for (const li of list.children) links.set(li.dataset.name, li.dataset.link);

let editing = ""; // the link being edited, or "" when adding one
let undoChange = null;

// Mirrors expand() in expand.go, so that the hint shows the real destination.
function expand(link, query) {
  const parts = link.replaceAll("%%", "%").split("%s");
  let out = parts[0];
  for (const part of parts.slice(1)) {
    const inQuery = out.includes("?") && !out.includes("#");
    out += inQuery ? encodeURIComponent(query).replaceAll("%20", "+") : query.split("/").map(encodeURIComponent).join("/");
    out += part;
  }
  return out;
}

const words = (text) => text.trim().split(/\s+/).filter(Boolean);

// Says what pressing Enter will do.
function describe(text) {
  const [first, ...rest] = words(text);
  if (!first) return "Works from your address bar too.";
  const name = first.toLowerCase();
  if (name === "add") return rest.length === 2 ? `Enter saves ${rest[0].toLowerCase()} as ${rest[1]}` : "Finish the command: add [name] [url]";
  if (name === "remove") {
    if (rest.length !== 1) return "Finish the command: remove [name]";
    const target = rest[0].toLowerCase();
    return links.has(target) ? `Enter removes ${target}` : `There is no link called ${target}`;
  }
  if (commands.includes(name)) return `Enter runs ${name}`;
  if (links.has(name)) return `Enter opens ${expand(links.get(name), rest.join(" "))}`;
  if (!searchURL) return `There is no link called ${name}`;
  let host = "the web";
  try { host = new URL(expand(searchURL, "")).host.replace(/^www\./, ""); } catch { /* a relative searchURL */ }
  return `Enter searches ${host} for “${words(text).join(" ")}”`;
}

function render() {
  const [first = ""] = words($("q").value);
  const filter = commands.includes(first.toLowerCase()) ? "" : first.toLowerCase();
  const names = [...links.keys()].sort();
  const shown = names.filter((n) => n.includes(filter) || links.get(n).toLowerCase().includes(filter));

  list.replaceChildren(...shown.map((name) => {
    const url = links.get(name);
    const li = $("row").content.firstElementChild.cloneNode(true);
    const [, host, rest] = url.match(/^[a-z][a-z0-9+.-]*:\/\/([^/?#]*)(.*)$/is) ?? ["", url, ""];
    li.dataset.name = name;
    li.dataset.link = url;
    li.querySelector("kbd").textContent = name;
    li.querySelector("a").href = "/?q=" + encodeURIComponent(name);
    li.querySelector(".host").textContent = host;
    li.querySelector(".rest").textContent = rest;
    li.querySelector(".edit").setAttribute("aria-label", "Edit " + name);
    li.querySelector(".delete").setAttribute("aria-label", "Delete " + name);
    return li;
  }));

  const total = names.length === 1 ? "1 link" : `${names.length} links`;
  $("count").textContent = shown.length === names.length ? total : `${shown.length} of ${total}`;
  $("none").hidden = shown.length > 0;
  $("none").textContent = names.length ? "No links match what you typed." : "No links yet. Add your first one.";
  $("hint").textContent = describe($("q").value);
}

function toast(message, undo = null) {
  undoChange = undo;
  $("message").textContent = message;
  $("undo").hidden = !undo;
  $("toast").hidden = false;
}

// Sends a change to the server and returns an error message, or "".
async function apply(change) {
  let response;
  try {
    response = await fetch("/api/links", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(change),
    });
    if (!response.ok) return (await response.text()).trim() || `The server replied ${response.status}.`;
    const saved = await response.json();
    links.clear();
    for (const [name, url] of Object.entries(saved)) links.set(name, url);
  } catch {
    return "Couldn't reach the server. Your change may not be saved.";
  }
  render();
  return "";
}

// Works out the change that would put the named links back as they are now.
function inverse(names) {
  const undo = { set: {}, remove: [], restore: true };
  for (const name of new Set(names)) {
    if (links.has(name)) undo.set[name] = links.get(name);
    else undo.remove.push(name);
  }
  return undo;
}

async function save(name, url, old) {
  name = name.trim().toLowerCase();
  const undo = inverse(old ? [name, old] : [name]);
  const error = await apply({ set: { [name]: url.trim() }, remove: old && old !== name ? [old] : [] });
  if (!error) toast(`Saved ${name}`, undo);
  return error;
}

async function remove(name) {
  const undo = inverse([name]);
  const error = await apply({ remove: [name] });
  toast(error || `Removed ${name}`, error ? null : undo);
  return error;
}

function openEditor(name) {
  editing = name;
  $("edit-title").textContent = name ? `Edit ${name}` : "Add a link";
  $("name").value = name;
  $("url").value = links.get(name) ?? "";
  $("error").hidden = true;
  $("edit").hidden = false;
  editHint();
  $("edit").scrollIntoView({ block: "nearest" });
  $(name ? "url" : "name").focus();
}

function editHint() {
  $("error").hidden = true;
  const name = $("name").value.trim().toLowerCase();
  let hint = "Put %s in the URL to pass on what you type after the name.";
  if (name !== editing && links.has(name)) hint = `Saving replaces the existing ${name} link.`;
  else if ($("url").value.includes("%s")) hint = `Typing “${name || "name"} something” puts “something” in place of %s.`;
  $("edit-hint").textContent = hint;
}

$("q").addEventListener("input", render);

$("go").addEventListener("submit", async (event) => {
  const [first = "", ...rest] = words($("q").value);
  const name = first.toLowerCase();
  if (!name) return event.preventDefault();
  if (name !== "add" && name !== "remove") return; // the server redirects

  event.preventDefault();
  if (name === "add" ? rest.length !== 2 : rest.length !== 1) return;
  if (name === "remove" && !links.has(rest[0].toLowerCase())) return;
  const error = name === "add" ? await save(rest[0], rest[1], "") : await remove(rest[0].toLowerCase());
  if (error) return toast(error);
  $("q").value = "";
  render();
});

$("add").addEventListener("click", () => openEditor(""));
$("cancel").addEventListener("click", () => { $("edit").hidden = true; $("add").focus(); });
$("name").addEventListener("input", editHint);
$("url").addEventListener("input", editHint);

$("edit").addEventListener("submit", async (event) => {
  event.preventDefault();
  const error = await save($("name").value, $("url").value, editing);
  $("error").textContent = error;
  $("error").hidden = !error;
  if (error) return;
  $("edit").hidden = true;
  $("q").value = "";
  render();
  $("add").focus();
});

list.addEventListener("click", (event) => {
  const button = event.target.closest("button");
  if (!button) return;
  const { name } = button.closest("li").dataset;
  if (button.classList.contains("edit")) return openEditor(name);
  if (!$("edit").hidden && editing === name) $("edit").hidden = true;
  remove(name).then(() => $("add").focus());
});

$("dismiss").addEventListener("click", () => { $("toast").hidden = true; });
$("undo").addEventListener("click", async () => {
  const error = await apply(undoChange);
  if (error) return toast(error, undoChange);
  $("toast").hidden = true;
  $("add").focus();
});

// Browsers can put back what was typed when returning to the page.
window.addEventListener("pageshow", render);
$("add").hidden = false;
render();
