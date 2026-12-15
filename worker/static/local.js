// The local page `mysterion web` serves: the public site's markup (render.js) drawn from this
// machine's library, with the switch between My library and the Public library. Install,
// Remove, Vote, Submit and Add ask the local server, which acts as this person.
import { renderMarkdown } from "./markdown.js";
import { addForm, chart, reader, top } from "./render.js";

const $ = (s) => document.querySelector(s);
const $$ = (s) => [...document.querySelectorAll(s)];
const token = document.querySelector('meta[name="mysterion-token"]').content;
const app = $("#app");

const get = (path) => fetch(path).then(async (r) => ({ ok: r.ok, data: await r.json() }));
const post = (path, body = {}) =>
  fetch(path, { method: "POST", headers: { "content-type": "application/json", "x-mysterion": token }, body: JSON.stringify(body) }).then(async (r) => ({
    ok: r.ok,
    data: await r.json().catch(() => ({})),
  }));
const failText = (d) => d?.error?.message || "Not done. Try again.";

// Which library the list shows. The page opens on My library when anything is installed; a
// switch holds for this tab.
const viewKey = "mysterion-view";
let lib, view;

// The open item, from the address: /p/<id>/, /local/<name>/, /add/, or / (top of the list).
function route() {
  const p = location.pathname;
  let m;
  if ((m = /^\/p\/([a-z0-9-]+)\/$/.exec(p))) return { kind: "entry", id: m[1] };
  if ((m = /^\/local\/([^/]+)\/$/.exec(p))) return { kind: "local", id: decodeURIComponent(m[1]) };
  if (p === "/add/") return { kind: "add" };
  return { kind: "top" };
}

async function load() {
  lib = (await get("/api/library")).data;
  view = sessionStorage.getItem(viewKey) || (lib.mine.length ? "mine" : "public");
}

async function draw() {
  const rows = view === "mine" ? lib.mine : lib.public;
  let r = route();
  if (r.kind === "top") {
    const first = rows[0] || lib.public[0];
    r = first ? { kind: first.e.local ? "local" : "entry", id: first.e.id } : { kind: "add" };
  }
  let main = "", entry = null;
  if (r.kind === "add") main = `<div class="read">${addForm(lib.categories, { local: true })}</div>`;
  else {
    const res = await get(r.kind === "local" ? `/api/local/${encodeURIComponent(r.id)}` : `/api/entry/${r.id}`);
    if (!res.ok) main = `<article class="read"><h1 class="r-title">Not found</h1><p class="r-note">${failText(res.data)}</p></article>`;
    else {
      entry = res.data;
      main = reader(entry.e, { mode: "local", render: renderMarkdown, installed: entry.installed, stale: entry.stale, categories: lib.categories });
    }
  }
  const catName = Object.fromEntries(lib.categories.map((c) => [c.id, c.name]));
  app.innerHTML =
    top({ addHref: "/add/", scope: { view, mine: lib.mine.length, public: lib.public.length } }) +
    `<main class="grid">${chart(rows, {
      current: r.id,
      catName,
      categories: lib.categories,
      view,
      note: view === "public" ? lib.note : "",
      empty: view === "mine" ? "Nothing installed yet." : "No matches",
    })}${main}</main>`;
  document.title = entry ? `${entry.e.title} · Mysterion` : "Mysterion";
  wire(entry);
}

function wire(entry) {
  for (const b of $$(".scope button")) {
    b.addEventListener("click", () => {
      view = b.dataset.view;
      sessionStorage.setItem(viewKey, view);
      draw();
    });
  }
  // Search and category: the same filter as the public page.
  const q = $("#q");
  let filter = "";
  const apply = () => {
    const words = q.value.toLowerCase().split(/\s+/).filter(Boolean);
    let shown = 0;
    for (const li of $$("#rows .row")) {
      const ok = (!filter || li.dataset.category === filter) && words.every((w) => li.dataset.search.includes(w));
      li.hidden = !ok;
      if (ok) shown++;
    }
    $("#empty").hidden = shown > 0 || !$$("#rows .row").length;
    if (!$$("#rows .row").length) $("#empty").hidden = false;
  };
  q.addEventListener("input", apply);
  q.addEventListener("keydown", (ev) => {
    const hit = $$("#rows .row").find((li) => !li.hidden);
    if (ev.key === "Enter" && hit) location.href = hit.querySelector("a").getAttribute("href");
  });
  for (const b of $$(".cats button")) {
    b.addEventListener("click", () => {
      filter = b.dataset.filter;
      $$(".cats button").forEach((x) => x.setAttribute("aria-pressed", String(x === b)));
      apply();
    });
  }
  const sel = $(".row.is-sel"), box = $(".list");
  if (sel && box.scrollHeight > box.clientHeight) box.scrollTop = sel.offsetTop - box.clientHeight / 3;

  const vote = $("#vote");
  if (vote && entry) {
    $("#count").textContent = entry.votes;
    const voted = () => {
      vote.classList.add("is-voted");
      vote.querySelector(".l").textContent = "Voted";
      vote.disabled = true;
    };
    if (entry.voted) voted();
    else {
      vote.disabled = false;
      vote.addEventListener("click", async () => {
        vote.disabled = true;
        const res = await post(`/api/vote/${entry.e.id}`);
        if (res.ok) {
          $("#count").textContent = res.data.count;
          const n = $(`.n[data-votes="${entry.e.id}"]`);
          if (n) n.textContent = res.data.count;
          voted();
          status(res.data.counted ? "" : "Already counted.");
        } else {
          vote.disabled = false;
          status(res.data?.error?.code === "network" ? "Offline: votes need the network." : failText(res.data));
        }
      });
    }
  }
  // Install and Remove act on this machine; removing leaves the prompt open with Install offered.
  for (const b of $$("[data-act]")) {
    b.addEventListener("click", async () => {
      b.disabled = true;
      const res = await post(`/api/${b.dataset.act}/${entry.e.id}`);
      if (!res.ok) {
        b.disabled = false;
        return status(failText(res.data));
      }
      // Stay on this prompt even when it leaves My library, so Install is one click away.
      history.replaceState(null, "", `/p/${entry.e.id}/`);
      await load();
      draw();
    });
  }
  const submit = $("#submit");
  if (submit) {
    submit.addEventListener("click", async () => {
      submit.disabled = true;
      const res = await post(`/api/submit/${encodeURIComponent(entry.e.id)}`, { category: $("#submit-cat").value });
      submit.disabled = false;
      status(res.ok ? "Sent for review. Your copy is unchanged." : failText(res.data));
    });
  }
  const form = $("#submit-form");
  if (form) {
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      const d = Object.fromEntries(new FormData(form));
      const res = await post("/api/add", { Title: d.title, Author: d.author, Summary: d.summary, Kind: d.kind, Category: d.category, Source: d.source, Body: d.body });
      if (res.ok) location.href = `/p/${res.data.id}/`;
      else $("#form-status").textContent = failText(res.data);
    });
  }
}

function status(text) {
  const s = $("#vote-status") || $("#form-status");
  if (s) s.textContent = text;
}

await load();
await draw();
