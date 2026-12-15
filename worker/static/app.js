// Mysterion public page behaviour: ranking by live votes, search and category filter,
// in-place prompt switching (no list/scroll jump), voting, copy, submit.
(() => {
  const cfg = window.MYSTERION;
  const $ = (s) => document.querySelector(s);
  const $$ = (s) => [...document.querySelectorAll(s)];

  const store = {
    get: (k) => { try { return localStorage.getItem(k); } catch { return null; } },
    set: (k, v) => { try { localStorage.setItem(k, v); } catch {} },
  };
  function voterId() {
    let id = store.get("mysterion-voter");
    if (!id) { id = crypto.randomUUID(); store.set("mysterion-voter", id); }
    return id;
  }
  // On a phone the list sits above the text: opening a prompt directly jumps to its title.
  if (cfg.page === "prompt" && !location.hash && matchMedia("(max-width: 1000px)").matches) {
    const t = document.getElementById("t");
    if (t) t.scrollIntoView({ block: "start" });
  }

  // Turnstile: explicit render, the token handed to whatever is waiting for it.
  let token = "", widget = null, loading = false, onTokenCb = null;
  function renderTurnstileWidget() {
    const host = $("#turnstile");
    if (!host || !window.turnstile) return;
    if (widget !== null) {
      try { window.turnstile.remove(widget); } catch {}
      widget = null;
    }
    widget = window.turnstile.render("#turnstile", {
      sitekey: cfg.siteKey,
      appearance: "interaction-only",
      callback: (t) => { token = t; const cb = onTokenCb; onTokenCb = null; cb && cb(); },
      "expired-callback": () => (token = ""),
    });
  }
  function loadTurnstile(onToken) {
    if (onToken) onTokenCb = onToken;
    if (window.turnstile) {
      renderTurnstileWidget();
      return;
    }
    if (loading) return;
    loading = true;
    window.onTurnstileLoad = () => renderTurnstileWidget();
    const s = document.createElement("script");
    s.src = "https://challenges.cloudflare.com/turnstile/v0/api.js?onload=onTurnstileLoad&render=explicit";
    s.async = true;
    document.head.appendChild(s);
  }
  function freshToken() { token = ""; if (window.turnstile && widget !== null) window.turnstile.reset(widget); }

  let liveCounts = cfg.counts ? { ...cfg.counts } : {};

  // ---- the open prompt: vote and copy (re-bound on in-place prompt switches) ----
  function wireReader() {
    if (widget !== null && window.turnstile) {
      try { window.turnstile.remove(widget); } catch {}
      widget = null;
      token = "";
    }
    const count = $("#count");
    if (count) count.textContent = liveCounts[cfg.id] || 0;

    const btn = $("#vote");
    if (btn) {
      const id = cfg.id;
      const status = $("#vote-status");
      const markVoted = () => { btn.classList.add("is-voted"); btn.querySelector(".l").textContent = "Voted"; btn.disabled = true; };
      if (store.get("mysterion-voted:" + id) === "1") markVoted();
      else {
        let wanted = false;
        const send = async () => {
          // The bot check loads on the first Vote click, so readers who never vote do not fetch it.
          if (!token) { wanted = true; status.textContent = "Checking…"; loadTurnstile(() => wanted && send()); return; }
          wanted = false;
          btn.disabled = true;
          status.textContent = "";
          try {
            const r = await fetch("/api/votes", {
              method: "POST",
              headers: { "content-type": "application/json" },
              body: JSON.stringify({ prompt: id, voter: voterId(), token }),
            });
            const out = await r.json();
            freshToken();
            if (r.ok) {
              liveCounts[id] = out.count;
              count.textContent = out.count;
              const n = $(`.n[data-votes="${id}"]`);
              if (n) n.textContent = out.count;
              store.set("mysterion-voted:" + id, "1");
              markVoted();
              status.textContent = out.counted ? "" : "Already counted.";
            } else {
              btn.disabled = false;
              status.textContent = r.status === 429 ? "Too many votes from your address. Try in a minute." : "Not sent. Try again.";
            }
          } catch {
            freshToken();
            btn.disabled = false;
            status.textContent = "Not sent. Try again.";
          }
        };
        btn.disabled = false;
        btn.addEventListener("click", send);
      }
    }
    const copy = $("#copy");
    if (copy) {
      copy.addEventListener("click", async () => {
        await navigator.clipboard.writeText($(".cmd code").textContent);
        copy.textContent = "Copied";
        setTimeout(() => (copy.textContent = "Copy"), 1500);
      });
    }
  }

  // ---- the chart: filter, rank, smooth in-place navigation ----
  const list = $("#rows");
  const rows = list ? $$("#rows .row") : [];
  const q = $("#q");
  let filter = "";
  const pageCache = new Map();
  let navSeq = 0;

  if (list && cfg.id && $(".read")) {
    pageCache.set(cfg.id, { title: document.title, readHtml: $(".read").outerHTML });
  }

  function apply() {
    const words = q.value.toLowerCase().split(/\s+/).filter(Boolean);
    let shown = 0;
    for (const li of rows) {
      const ok = (!filter || li.dataset.category === filter) && words.every((w) => li.dataset.search.includes(w));
      li.hidden = !ok;
      if (ok) shown++;
    }
    if ($("#empty")) $("#empty").hidden = shown > 0;
  }
  // Scroll the selected row into view only if it is outside the list's visible window.
  function ensureSelectedVisible() {
    const sel = $(".row.is-sel"), box = $(".list");
    if (!sel || !box || box.scrollHeight <= box.clientHeight) return;
    const top = sel.offsetTop;
    const bottom = top + sel.offsetHeight;
    if (top < box.scrollTop || bottom > box.scrollTop + box.clientHeight) {
      box.scrollTop = Math.max(0, top - box.clientHeight / 3);
    }
  }
  function setSelectedRow(id) {
    for (const li of rows) {
      const isSel = li.dataset.id === id;
      li.classList.toggle("is-sel", isSel);
      const a = li.querySelector("a");
      if (a) {
        if (isSel) a.setAttribute("aria-current", "page");
        else a.removeAttribute("aria-current");
      }
    }
  }
  async function loadPromptHtml(id, href) {
    const cached = pageCache.get(id);
    if (cached) return cached;
    const r = await fetch(href, { headers: { accept: "text/html" } });
    if (!r.ok) throw new Error("fetch failed");
    const doc = new DOMParser().parseFromString(await r.text(), "text/html");
    const art = doc.querySelector("article.read");
    if (!art) throw new Error("missing reader");
    const entry = { title: doc.title, readHtml: art.outerHTML };
    pageCache.set(id, entry);
    return entry;
  }
  async function openPrompt(id, href, { push = true, revealInList = false } = {}) {
    if (!id || id === cfg.id) return;
    const seq = ++navSeq;
    const prevId = cfg.id;
    setSelectedRow(id);
    if (revealInList) ensureSelectedVisible();
    try {
      const entry = await loadPromptHtml(id, href);
      if (seq !== navSeq) return;
      const cur = $(".read");
      if (!cur) { location.href = href; return; }
      const tpl = document.createElement("template");
      tpl.innerHTML = entry.readHtml;
      const nextRead = tpl.content.firstElementChild;
      // Avoid replay of the large blur/scale entrance animation on rapid clicks.
      const big = nextRead.querySelector(".big");
      if (big) big.style.animation = "none";
      cur.replaceWith(nextRead);
      cfg.id = id;
      cfg.page = "prompt";
      document.body.classList.remove("page-index");
      document.body.classList.add("page-prompt");
      document.title = entry.title;
      if (push) {
        const target = href + (filter ? "#" + filter : "");
        history.pushState({ id }, "", target);
      }
      wireReader();
      if (matchMedia("(max-width: 1000px)").matches) {
        const t = document.getElementById("t");
        if (t) t.scrollIntoView({ block: "start" });
      } else {
        const gridTop = $(".grid")?.offsetTop || 0;
        if (window.scrollY > gridTop) window.scrollTo({ top: gridTop, behavior: "instant" });
      }
    } catch {
      if (seq !== navSeq) return;
      setSelectedRow(prevId);
      location.href = href;
    }
  }

  if (list) {
    ensureSelectedVisible();
    q.addEventListener("input", apply);
    q.addEventListener("keydown", (ev) => {
      if (ev.key !== "Enter") return;
      const hit = rows.find((li) => !li.hidden);
      if (hit) openPrompt(hit.dataset.id, "/p/" + hit.dataset.id + "/");
    });
    list.addEventListener("click", (ev) => {
      if (ev.defaultPrevented || ev.button !== 0 || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
      const a = ev.target.closest("a[href^='/p/']");
      const li = a && a.closest(".row");
      if (!a || !li) return;
      ev.preventDefault();
      openPrompt(li.dataset.id, a.getAttribute("href"), { push: true, revealInList: false });
    });
    window.addEventListener("popstate", () => {
      const m = /^\/p\/([a-z0-9-]+)\/?$/.exec(location.pathname);
      const id = m ? m[1] : rows[0]?.dataset.id;
      if (id && id !== cfg.id) openPrompt(id, "/p/" + id + "/", { push: false, revealInList: true });
    });
    for (const b of $$(".cats button")) {
      b.addEventListener("click", () => {
        filter = b.dataset.filter;
        $$(".cats button").forEach((x) => x.setAttribute("aria-pressed", String(x === b)));
        history.replaceState(null, "", filter ? "#" + filter : location.pathname + location.search);
        apply();
      });
    }
    // A category in the address (#debugging) opens the list already filtered, so it can be shared.
    const fromAddress = $$(".cats button").find((b) => b.dataset.filter && b.dataset.filter === location.hash.slice(1));
    if (fromAddress) fromAddress.click();
    // The Worker puts the counts into the page (at most 30 s old); fetch them only if it did not.
    (cfg.counts ? Promise.resolve({ counts: cfg.counts }) : fetch("/api/votes").then((r) => r.json()))
      .then(({ counts }) => {
        liveCounts = { ...counts };
        if ($("#count")) $("#count").textContent = liveCounts[cfg.id] || 0;
        rows.forEach((li, i) => {
          li.dataset.order = i;
          li.dataset.votes = liveCounts[li.dataset.id] || 0;
          li.querySelector(".n").textContent = li.dataset.votes;
        });
        const sorted = rows
          .slice()
          .sort((a, b) => b.dataset.votes - a.dataset.votes || a.dataset.order - b.dataset.order);
        const orderChanged = sorted.some((li, i) => li !== rows[i]);
        if (orderChanged) {
          sorted.forEach((li, i) => { li.querySelector(".rank").textContent = i + 1; list.appendChild(li); });
          rows.length = 0;
          rows.push(...sorted);
          ensureSelectedVisible();
        }
      })
      .catch(() => {});
  } else if (q) {
    q.addEventListener("keydown", (ev) => { if (ev.key === "Enter") location.href = "/?q=" + encodeURIComponent(q.value); });
  }
  const pre = new URLSearchParams(location.search).get("q");
  if (pre && list) { q.value = pre; apply(); }

  wireReader();

  const copyCli = $("#copy-cli");
  if (copyCli) {
    copyCli.addEventListener("click", async () => {
      const code = $("#cli-install-code");
      if (!code) return;
      await navigator.clipboard.writeText(code.textContent);
      copyCli.textContent = "Copied";
      setTimeout(() => (copyCli.textContent = "Copy"), 1500);
    });
  }

  // ---- add yours ----
  const form = $("#submit-form");
  if (form) {
    const status = $("#form-status");
    loadTurnstile();
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      if (!token) { status.textContent = "Finish the check first."; return; }
      const data = Object.fromEntries(new FormData(form));
      data.token = token;
      status.textContent = "Sending…";
      try {
        const r = await fetch("/api/submissions", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(data) });
        const out = await r.json();
        freshToken();
        if (r.ok) { form.reset(); status.textContent = "Sent. It stays private until approved."; }
        else status.textContent = out.message || (r.status === 429 ? "Too many from your address. Try later." : "Not sent.");
      } catch {
        freshToken();
        status.textContent = "Not sent. Try again.";
      }
    });
  }
})();
