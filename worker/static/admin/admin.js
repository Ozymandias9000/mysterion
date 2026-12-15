// The admin page: Review (strangers' submissions), Library (delete, restore, move) and Import
// (GitHub links). Every action reloads the state from /admin/api/state; every bulk action's
// answer carries the calls that undo it, offered as Undo until the next action.
(() => {
  const $ = (s) => document.querySelector(s);
  const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const plural = (n, one, many = one + "s") => `${n} ${n === 1 ? one : many}`;
  const fmt = new Intl.NumberFormat("en-US");

  let st = { entries: [], submissions: [], categories: [] };
  const catName = (id) => st.categories.find((c) => c.id === id)?.name ?? id;
  const sel = { review: new Set(), library: new Set(), import: new Set() };
  let show = "listed";
  let found = []; // [{ url, repo, stars, truncated, items: [{path, id, kind, license, have}] , error }]

  async function api(path, body) {
    const r = await fetch(path, body === undefined ? {} : { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) });
    let out = {};
    try { out = await r.json(); } catch {}
    if (!r.ok) throw new Error(out.message || out.error || `HTTP ${r.status}`);
    return out;
  }

  // ---- the toast and undo ----
  let undoCalls = [];
  function tell(text, undo = []) {
    undoCalls = undo;
    $("#toast-text").textContent = text;
    $("#undo").hidden = undo.length === 0;
    $("#toast").hidden = false;
  }
  $("#toast-x").addEventListener("click", () => { $("#toast").hidden = true; undoCalls = []; });
  $("#undo").addEventListener("click", async () => {
    const calls = undoCalls;
    undoCalls = [];
    $("#undo").hidden = true;
    try {
      for (const c of calls) await api(c.path, c.body);
      tell("Undone.");
      for (const f of found) delete f.results;
      drawFound();
    } catch (e) { tell("Undo failed: " + e.message); }
    await load();
  });
  // Calls of the same kind merge, so a chunked action undoes in one go.
  function mergeUndo(list) {
    const out = [];
    for (const c of list) {
      const same = out.find((o) => o.path === c.path);
      if (!same) { out.push(structuredClone(c)); continue; }
      if (c.body.ids) same.body.ids = [...same.body.ids, ...c.body.ids];
      if (c.body.submissions) same.body.submissions = [...same.body.submissions, ...c.body.submissions];
      if (c.body.moves) Object.assign(same.body.moves, c.body.moves);
    }
    return out;
  }
  const busy = (on) => document.body.classList.toggle("is-busy", on);

  // ---- tabs ----
  const tabs = ["review", "library", "import"];
  function openTab(name) {
    for (const t of tabs) {
      $(`#tab-${t}`).setAttribute("aria-selected", String(t === name));
      $(`#${t}`).hidden = t !== name;
    }
    history.replaceState(null, "", "#" + name);
  }
  for (const t of tabs) $(`#tab-${t}`).addEventListener("click", () => openTab(t));
  openTab(tabs.includes(location.hash.slice(1)) ? location.hash.slice(1) : "review");

  // ---- load ----
  async function load() {
    try {
      st = await api("/admin/api/state");
    } catch (e) {
      tell("Could not load: " + e.message);
      return;
    }
    $("#who").textContent = st.email;
    const opts = st.categories.map((c) => `<option value="${c.id}">${esc(c.name)}</option>`).join("");
    for (const [id, first] of [["#lib-cat", "Every category"], ["#move", "Move to…"], ["#import-cat", "Category…"]]) {
      const keep = $(id).value;
      $(id).innerHTML = `<option value="">${first}</option>` + opts;
      $(id).value = keep;
    }
    const froms = [...new Set(st.entries.filter((e) => !e.deleted_at).map((e) => e.from))].sort((a, b) => a.localeCompare(b));
    const keepFrom = $("#lib-from").value;
    $("#lib-from").innerHTML = `<option value="">Every source</option>` + froms.map((f) => `<option>${esc(f)}</option>`).join("");
    $("#lib-from").value = froms.includes(keepFrom) ? keepFrom : "";
    for (const k of ["review", "library"]) {
      const live = new Set(k === "review" ? st.submissions.map((s) => s.id) : st.entries.map((e) => e.id));
      for (const id of [...sel[k]]) if (!live.has(id)) sel[k].delete(id);
    }
    drawReview();
    drawLibrary();
  }

  // ---- review ----
  function drawReview() {
    const subs = st.submissions;
    $("#n-review").textContent = subs.length || "";
    $("#review-empty").hidden = subs.length > 0;
    $("#review-list").innerHTML = subs
      .map((s) => {
        const opts = st.categories.map((c) => `<option value="${c.id}"${c.id === s.category ? " selected" : ""}>${esc(c.name)}</option>`).join("");
        const text = s.body ? `<details><summary>Text</summary><pre>${esc(s.body)}</pre></details>` : "";
        const link = s.source ? `<a href="${esc(s.source)}" rel="noopener noreferrer" target="_blank">${esc(s.source)}</a>` : "";
        return `<li class="a-item" data-id="${esc(s.id)}">
<input type="checkbox" class="a-tick" aria-label="Select ${esc(s.title)}"${sel.review.has(s.id) ? " checked" : ""}>
<div class="a-body"><p class="a-title">${esc(s.title)}</p>
<p class="a-meta">${esc(s.kind)} by ${esc(s.author)}, sent ${esc(new Date(s.created_at).toISOString().slice(0, 10))}</p>
<p class="a-sum">${esc(s.summary)}</p>${link ? `<p class="a-link">${link}</p>` : ""}${text}</div>
<select class="a-cat" aria-label="Category for ${esc(s.title)}">${opts}</select></li>`;
      })
      .join("");
    syncReviewBar();
  }
  function syncReviewBar() {
    const n = sel.review.size;
    $("#review-sel").textContent = n ? `${n} selected` : "";
    $("#approve").disabled = $("#reject").disabled = n === 0;
    $("#review-all").checked = n > 0 && n === st.submissions.length;
  }
  $("#review-list").addEventListener("change", (ev) => {
    const li = ev.target.closest(".a-item");
    if (ev.target.classList.contains("a-tick")) {
      ev.target.checked ? sel.review.add(li.dataset.id) : sel.review.delete(li.dataset.id);
      syncReviewBar();
    }
  });
  $("#review-all").addEventListener("change", (ev) => {
    sel.review = new Set(ev.target.checked ? st.submissions.map((s) => s.id) : []);
    drawReview();
  });
  $("#approve").addEventListener("click", async () => {
    const ids = [...sel.review];
    const categories = {};
    for (const li of document.querySelectorAll("#review-list .a-item")) if (sel.review.has(li.dataset.id)) categories[li.dataset.id] = li.querySelector(".a-cat").value;
    busy(true);
    const undo = [], failed = [];
    let ok = 0;
    try {
      for (let i = 0; i < ids.length; i += 10) {
        const part = ids.slice(i, i + 10);
        tell(`Approving ${i + 1}–${i + part.length} of ${ids.length}…`);
        const r = await api("/admin/api/submissions/approve", { ids: part, categories });
        undo.push(...r.undo);
        for (const d of r.done) d.id ? ok++ : failed.push(d.error);
      }
      tell(`Approved ${plural(ok, "submission")}.${failed.length ? " Not approved: " + failed.join("; ") : ""}`, mergeUndo(undo));
    } catch (e) { tell("Approve stopped: " + e.message, mergeUndo(undo)); }
    sel.review.clear();
    busy(false);
    await load();
  });
  $("#reject").addEventListener("click", async () => {
    busy(true);
    try {
      const r = await api("/admin/api/submissions/reject", { ids: [...sel.review] });
      tell(`Rejected ${plural(r.rejected.length, "submission")}.`, r.undo);
    } catch (e) { tell("Reject failed: " + e.message); }
    sel.review.clear();
    busy(false);
    await load();
  });

  // ---- library ----
  function shown() {
    const words = $("#lib-q").value.toLowerCase().split(/\s+/).filter(Boolean);
    const cat = $("#lib-cat").value, from = $("#lib-from").value;
    return st.entries
      .filter((e) => (show === "bin") === Boolean(e.deleted_at))
      .filter((e) => (!cat || e.category === cat) && (!from || e.from === from))
      .filter((e) => words.every((w) => (e.title + " " + e.id + " " + e.author).toLowerCase().includes(w)))
      .sort((a, b) => (show === "bin" ? b.deleted_at.localeCompare(a.deleted_at) : b.votes - a.votes || a.title.localeCompare(b.title)));
  }
  function licence(e) {
    if (e.license === "link-only") return "No licence: link only";
    return e.license || "Contributed";
  }
  function drawLibrary() {
    const listed = st.entries.filter((e) => !e.deleted_at).length;
    const binned = st.entries.length - listed;
    $("#n-library").textContent = listed;
    $("#n-bin").textContent = binned || "";
    const rows = shown();
    $("#lib-empty").hidden = rows.length > 0;
    $("#bin-note").hidden = show !== "bin";
    $("#lib-list").innerHTML = rows
      .map((e) => {
        const notes = [e.needs_files ? "Needs other files: installs from source" : "", e.read_failed ? `Link failing: ${e.read_failed}` : ""].filter(Boolean);
        const title = e.deleted_at ? esc(e.title) : `<a href="/p/${e.id}/" target="_blank" rel="noopener">${esc(e.title)}</a>`;
        const when = e.deleted_at ? `<span class="a-c a-votes">Deleted ${esc(e.deleted_at.slice(0, 10))}</span>` : `<span class="a-c a-votes">${plural(e.votes, "vote")}</span>`;
        return `<li class="a-row" data-id="${e.id}">
<input type="checkbox" class="a-tick" aria-label="Select ${esc(e.title)}"${sel.library.has(e.id) ? " checked" : ""}>
<span class="a-c a-name">${title}${notes.length ? `<span class="a-flag">${esc(notes.join(". "))}</span>` : ""}</span>
<span class="a-c">${esc(catName(e.category))}</span>
<span class="a-c a-from">${esc(e.from)}</span>
<span class="a-c">${esc(licence(e))}</span>
${when}</li>`;
      })
      .join("");
    syncLibBar();
  }
  function syncLibBar() {
    const ids = new Set(shown().map((e) => e.id));
    const n = [...sel.library].filter((id) => ids.has(id)).length;
    $("#lib-sel").textContent = n ? `${n} selected` : "";
    $("#delete").hidden = show === "bin";
    $("#restore").hidden = show !== "bin";
    $("#delete").disabled = $("#restore").disabled = $("#move").disabled = n === 0;
    $("#lib-all").checked = n > 0 && n === ids.size;
  }
  const picked = () => { const ids = new Set(shown().map((e) => e.id)); return [...sel.library].filter((id) => ids.has(id)); };
  for (const id of ["#lib-q", "#lib-cat", "#lib-from"]) $(id).addEventListener("input", drawLibrary);
  for (const b of document.querySelectorAll(".a-seg button")) {
    b.addEventListener("click", () => {
      show = b.dataset.show;
      document.querySelectorAll(".a-seg button").forEach((x) => x.setAttribute("aria-pressed", String(x === b)));
      sel.library.clear();
      drawLibrary();
    });
  }
  $("#lib-list").addEventListener("change", (ev) => {
    if (!ev.target.classList.contains("a-tick")) return;
    const id = ev.target.closest(".a-row").dataset.id;
    ev.target.checked ? sel.library.add(id) : sel.library.delete(id);
    syncLibBar();
  });
  $("#lib-all").addEventListener("change", (ev) => {
    for (const e of shown()) ev.target.checked ? sel.library.add(e.id) : sel.library.delete(e.id);
    drawLibrary();
  });
  async function libAction(path, body, say) {
    busy(true);
    try {
      const r = await api(path, body);
      tell(say(r), r.undo);
    } catch (e) { tell("Not done: " + e.message); }
    sel.library.clear();
    busy(false);
    await load();
  }
  $("#delete").addEventListener("click", () => libAction("/admin/api/entries/delete", { ids: picked() }, (r) => `Deleted ${plural(r.deleted.length, "entry", "entries")}. They are in the bin for 30 days.`));
  $("#restore").addEventListener("click", () => libAction("/admin/api/entries/restore", { ids: picked() }, (r) => `Restored ${plural(r.restored.length, "entry", "entries")}.`));
  $("#move").addEventListener("change", (ev) => {
    const cat = ev.target.value;
    if (!cat) return;
    ev.target.value = "";
    const moves = Object.fromEntries(picked().map((id) => [id, cat]));
    libAction("/admin/api/entries/move", { moves }, (r) => `Moved ${plural(r.moved.length, "entry", "entries")} to ${catName(cat)}.`);
  });

  // ---- import ----
  $("#find-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const links = $("#links").value.split(/\s+/).map((s) => s.trim()).filter(Boolean);
    if (!links.length) return;
    busy(true);
    found = [];
    sel.import.clear();
    for (const url of links) {
      tell(`Reading ${url}…`);
      try {
        const r = await api("/admin/api/find", { url });
        found.push({ ...r, url });
        // A source with no licence is link-only and never ticked for you; nor is what you already have.
        for (const it of r.items) if (it.license && !it.have) sel.import.add(key(url, it.path));
      } catch (e) {
        found.push({ url, error: e.message, items: [] });
      }
    }
    $("#toast").hidden = true;
    busy(false);
    drawFound();
  });
  const key = (url, path) => url + "\n" + path;
  function drawFound() {
    $("#found").innerHTML = found
      .map((f, gi) => {
        if (f.error) return `<section class="a-group"><p class="a-title">${esc(f.url)}</p><p class="a-err">${esc(f.error)}</p></section>`;
        const head = `<p class="a-title">${esc(f.repo)}</p><p class="a-meta">${fmt.format(f.stars)} stars. ${plural(f.items.length, "file")} found${f.truncated ? "; GitHub cut the list short, link a folder for the rest" : ""}.</p>`;
        const rows = f.items
          .map((it) => {
            const k = key(f.url, it.path);
            const done = f.results?.[it.path];
            const state = done ? (done.error ? `<span class="a-err">${esc(done.error)}</span>` : `Imported as ${esc(done.id)}${done.needs_files ? ". Needs other files: installs from source" : ""}`) : it.have ? (it.have.deleted ? `In the bin as ${esc(it.have.id)}` : `In the library as ${esc(it.have.id)}`) : "";
            return `<li class="a-row a-imp" data-key="${esc(k)}">
<input type="checkbox" class="a-tick" aria-label="Select ${esc(it.path)}"${sel.import.has(k) ? " checked" : ""}${it.have || done ? " disabled" : ""}>
<span class="a-c a-name">${esc(it.path)}</span>
<span class="a-c">${it.license ? esc(it.license) : "No licence: link only"}</span>
<span class="a-c a-state">${state}</span></li>`;
          })
          .join("");
        return `<section class="a-group" data-group="${gi}">${head}<ol class="a-list a-table">${rows}</ol></section>`;
      })
      .join("");
    $("#import-bar").hidden = !found.some((f) => f.items.length);
    syncImportBar();
  }
  function syncImportBar() {
    const n = sel.import.size;
    $("#import-sel").textContent = n ? `${plural(n, "file")} ticked` : "";
    $("#import-go").disabled = n === 0 || !$("#import-cat").value;
  }
  $("#import-cat").addEventListener("change", syncImportBar);
  $("#found").addEventListener("change", (ev) => {
    if (!ev.target.classList.contains("a-tick")) return;
    const k = ev.target.closest(".a-row").dataset.key;
    ev.target.checked ? sel.import.add(k) : sel.import.delete(k);
    syncImportBar();
  });
  $("#import-go").addEventListener("click", async () => {
    const category = $("#import-cat").value;
    const todo = [...sel.import].map((k) => k.split("\n"));
    busy(true);
    const undo = [];
    let ok = 0, failed = 0, done = 0;
    try {
      for (const f of found) {
        const paths = todo.filter(([u]) => u === f.url).map(([, p]) => p);
        for (let i = 0; i < paths.length; i += 5) {
          tell(`Importing ${done + 1}–${done + Math.min(5, paths.length - i)} of ${todo.length}…`);
          const r = await api("/admin/api/import", { url: f.url, paths: paths.slice(i, i + 5), category });
          undo.push(...r.undo);
          f.results = f.results || {};
          for (const x of r.results) {
            f.results[x.path] = x;
            x.error ? failed++ : ok++;
            sel.import.delete(key(f.url, x.path));
          }
          done += Math.min(5, paths.length - i);
        }
      }
      tell(`Imported ${plural(ok, "file")}.${failed ? ` ${failed} not imported: see the list.` : ""}`, mergeUndo(undo));
    } catch (e) { tell("Import stopped: " + e.message, mergeUndo(undo)); }
    busy(false);
    drawFound();
    await load();
  });

  load();
})();
