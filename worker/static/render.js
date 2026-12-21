// The page's markup, in one module for both places it is drawn: the public site (the Worker,
// src/site.ts, per request from the database) and the local page that `mysterion web` serves
// (local.js, in the browser). Pure functions from data to HTML strings; no DOM, no I/O.
//
// An entry here is the shape both sides produce:
//   { id, title, author, summary, kind, category, source, license, linkOnly, needsFiles,
//     followed, readAt, changedAt, failedAt, seed, engagement: {count, metric, url, date} | null,
//     body, local }
// local: true is a skill found in the skills folder that Mysterion did not install; it has only
// id (its folder name), title, summary and body.
import { esc } from "./markdown.js";

export { esc };
export const fmt = new Intl.NumberFormat("en-US");

// A sigil per prompt: a star polygon in a ringed circle, drawn from a hash of its id.
function hash(s) {
  let h = 2166136261;
  for (const c of s) {
    h ^= c.charCodeAt(0);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}
export function sigilPaths(id) {
  const h = hash(id), n = 3 + (h % 5), rot = (h >> 5) % 360;
  const step = n < 5 ? 1 : 2 + ((h >> 9) % (n === 7 ? 2 : 1));
  const pt = (i, r) => {
    const a = ((rot + (360 / n) * i) * Math.PI) / 180;
    return [50 + r * Math.cos(a), 50 + r * Math.sin(a)];
  };
  const f = (v) => v.toFixed(1);
  let d = "";
  for (let i = 0; i < n; i++) {
    const [x1, y1] = pt(i, 34), [x2, y2] = pt(i + step, 34);
    d += `M${f(x1)} ${f(y1)}L${f(x2)} ${f(y2)}`;
  }
  if (n === 4) d += `M${pt(0, 34).map(f).join(" ")}L${pt(2, 34).map(f).join(" ")}`;
  const dots = Array.from({ length: n }, (_, i) => {
    const [x, y] = pt(i, 34);
    return `<circle cx="${f(x)}" cy="${f(y)}" r="2.6" fill="currentColor" stroke="none"/>`;
  }).join("");
  const ticks = Array.from({ length: 24 }, (_, i) => {
    const a = (i * 15 * Math.PI) / 180, r1 = i % 2 ? 43 : 41;
    return `M${f(50 + r1 * Math.cos(a))} ${f(50 + r1 * Math.sin(a))}L${f(50 + 46 * Math.cos(a))} ${f(50 + 46 * Math.sin(a))}`;
  }).join("");
  return `<g fill="none" stroke="currentColor" stroke-width="1.1" stroke-linecap="round"><circle cx="50" cy="50" r="38"/><circle cx="50" cy="50" r="${8 + ((h >> 12) % 9)}"/><path d="${d}"/><path d="${ticks}" stroke-width=".8"/>${dots}</g>`;
}
// sprite: the URL of a sheet of every sigil as <symbol id="<entry id>"> (the Worker serves one per
// list version), so a long list does not repeat each drawing inline.
export const sigilUse = (sprite) => (id, cls) => `<svg class="sigil ${cls}" viewBox="0 0 100 100" aria-hidden="true"><use href="${sprite}#${id}"/></svg>`;
export const sigilSheet = (ids) => `<svg xmlns="http://www.w3.org/2000/svg">${ids.map((id) => `<symbol id="${id}" viewBox="0 0 100 100">${sigilPaths(id)}</symbol>`).join("")}</svg>`;
export const sigilInline = (id, cls) => `<svg class="sigil ${cls}" viewBox="0 0 100 100" aria-hidden="true">${sigilPaths(id)}</svg>`;
export const REPO_URL = "https://github.com/Ozymandias9000/mysterion";

export const icon = {
  up: '<svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 19V5M5 12l7-7 7 7"/></svg>',
  search: '<svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>',
  plus: '<svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>',
  out: '<svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M14 5h5v5M19 5l-8 8M18 14v5H5V6h5"/></svg>',
  terminal: '<svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="m4 17 6-6-6-6M12 19h8"/></svg>',
  github: '<svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M15 22v-4a4.8 4.8 0 0 0-1-3.5c3 0 6-2 6-5.5.08-1.25-.27-2.48-1-3.5.28-1.15.28-2.35 0-3.5 0 0-1 0-3 1.5-2.64-.5-5.36-.5-8 0C6 2 5 2 5 2c-.3 1.15-.3 2.35 0 3.5A5.4 5.4 0 0 0 4 9c0 3.5 3 5.5 6 5.5-.39.49-.68 1.05-.85 1.65S8.93 17.38 9 18v4"/><path d="M9 18c-4.51 2-5-2-7-2"/></svg>',
};

// The top bar. scope is null on the public site (it cannot know a visitor's machine); on the
// local page it is { view: "mine" | "public", mine: n, public: n } and draws the switch.
export function top({ addHref, scope = null, repoUrl = REPO_URL }) {
  const sw = scope
    ? `<div class="scope" role="group" aria-label="Library">${[["mine", "My library", scope.mine], ["public", "Public library", scope.public]]
        .map(([v, name, n]) => `<button type="button" data-view="${v}" aria-pressed="${scope.view === v}">${name}<span class="n">${n}</span></button>`)
        .join("")}</div>`
    : "";
  const cli = scope ? "" : `<a class="btn" href="/cli/">${icon.terminal}CLI</a>`;
  const gh = repoUrl ? `<a class="btn" href="${esc(repoUrl)}" target="_blank" rel="noopener">${icon.github}GitHub</a>` : "";
  return `<header class="top">
<a class="logo" href="/">${sigilInline("mysterion", "mark")}<span>Mysterion</span></a>${sw}
<div class="tools">
<label class="search">${icon.search}<input type="search" id="q" placeholder="Search" aria-label="Search prompts" autocomplete="off"></label>
${cli}${gh}<a class="btn btn-solid" href="${addHref}">${icon.plus}Add</a>
</div>
</header>`;
}

// The category filter and the list. Each row: { e, rank, votes, installed }.
// opts: { current, catName, categories, view ("public" | "mine" | null), sprite (URL of the
// sigil sheet; without it sigils are drawn inline), empty (text when the list has no rows) }
export function chart(rows, opts) {
  const cats = [`<button data-filter="" aria-pressed="true"><span class="dot"></span>All</button>`]
    .concat(opts.categories.map((c) => `<button data-filter="${c.id}" aria-pressed="false"><span class="dot"></span>${esc(c.name)}</button>`))
    .join("");
  const sigil = opts.sprite ? sigilUse(opts.sprite) : sigilInline;
  const items = rows
    .map(({ e, rank, votes, installed }) => {
      const sel = e.id === opts.current;
      const href = e.local ? `/local/${e.id}/` : `/p/${e.id}/`;
      const sub = e.local
        ? "Only on this machine"
        : `${esc(opts.catName[e.category])}, by ${esc(e.author)}${opts.view === "public" && installed ? ", installed" : ""}`;
      const count = e.local ? "" : `<span class="count">${icon.up}<span class="n" data-votes="${e.id}">${votes ?? 0}</span></span>`;
      const search = esc((e.title + " " + (e.author || "") + " " + (e.summary || "") + " " + (e.category || "") + " " + e.id).toLowerCase());
      return `<li class="row${sel ? " is-sel" : ""}" data-id="${e.id}" data-category="${e.category || ""}" data-search="${search}">
<a href="${href}"${sel ? ' aria-current="page"' : ""}><span class="rank">${rank ?? ""}</span>${sigil(e.id, "thumb")}<span class="row-text"><span class="row-title">${esc(e.title)}</span><span class="row-cat">${sub}</span></span>${count}</a></li>`;
    })
    .join("\n");
  return `<nav class="cats" aria-label="Category">${cats}</nav>
<section class="list" aria-label="Ranked prompts">${opts.note ? `<p class="net">${esc(opts.note)}</p>` : ""}<ol class="rows" id="rows">
${items}
</ol><p class="empty" id="empty"${rows.length ? " hidden" : ""}>${rows.length ? "No matches" : esc(opts.empty || "No matches")}</p></section>`;
}

const day = (iso) => String(iso).slice(0, 10);

// textNote is the same sentence as app.TextNote in Go and textNote in src/follow.ts.
export function textNote(e) {
  if (!e.followed) return "";
  if (e.failedAt) return `Could not read the link on ${day(e.failedAt)}; showing the copy read ${day(e.readAt)}.`;
  return e.changedAt ? `Changed at the link on ${day(e.changedAt)}.` : `Unchanged at the link since ${day(e.readAt)}.`;
}

// The reader: title, the facts, then vote and install (above the text, so they stay near the
// title however long the text is), how fresh the text is, the plate; then the text itself.
// opts: { render (markdown to HTML), mode: "public" | "local", installed (local: this machine
// has it), stale (local: the installed copy is older than this text), categories }
export function reader(e, opts) {
  const head = (meta, act, note) => `<article class="read" data-id="${e.id}">
<header class="r-head"><div><h1 class="r-title" id="t">${esc(e.title)}</h1>
<p class="r-meta">${meta}</p></div>
<figure class="plate" aria-hidden="true">${sigilInline(e.id, "big")}</figure></header>
<div class="r-act">${act}</div>
<div id="turnstile"></div><p class="vote-status" id="vote-status" role="status"></p>
${note}
`;
  if (e.local) {
    const cats = opts.categories.map((c) => `<option value="${c.id}">${esc(c.name)}</option>`).join("");
    const act = `<div class="cmd"><code>mysterion submit ${esc(e.id)}</code><select id="submit-cat" aria-label="Category"><option value="">Category</option>${cats}</select><button class="btn" id="submit" type="button">Submit</button></div>`;
    return head(`<span class="f">Only on this machine</span>`, act, "") + `<div class="body">${opts.render(e.title, e.body)}</div>\n</article>`;
  }
  const facts = [`by ${esc(e.author)}`, e.kind];
  if (e.seed) {
    const what = e.engagement.metric.startsWith("GitHub stars") ? "repo stars" : esc(e.engagement.metric);
    facts.push(`<a href="${esc(e.engagement.url)}" rel="noopener" title="${esc(e.engagement.metric)}, checked ${esc(e.engagement.date)}">${fmt.format(e.engagement.count)} ${what}</a>`);
  }
  facts.push(e.linkOnly ? "link only" : esc(e.license || "contributed"));
  if (e.source) facts.push(`<a href="${esc(e.source)}" rel="noopener">source</a>`);
  let install;
  if (e.linkOnly) install = `<a class="btn" href="${esc(e.source)}" rel="noopener">${icon.out}Read at source</a>`;
  else if (e.needsFiles) install = `<p class="r-why">Uses other files from its folder: <a href="${esc(e.source)}" rel="noopener">install from source</a></p>`;
  else if (opts.mode === "public") install = `<div class="cmd"><a class="cli-tag" href="/cli/" title="Get the Mysterion CLI">${icon.terminal}CLI</a><code>mysterion install ${e.id}</code><button class="btn" id="copy" type="button">Copy</button></div>`;
  else if (opts.installed && opts.stale)
    install = `<div class="cmd"><code>mysterion install ${e.id}</code><button class="btn" data-act="install" type="button">Update</button><button class="btn" data-act="remove" type="button">Remove</button></div>`;
  else if (opts.installed) install = `<div class="cmd"><code>mysterion remove ${e.id}</code><button class="btn" data-act="remove" type="button">Remove</button></div>`;
  else install = `<div class="cmd"><code>mysterion install ${e.id}</code><button class="btn" data-act="install" type="button">Install</button></div>`;
  const vote = `<button class="vote-big" id="vote" type="button" disabled>${icon.up}<span class="n" id="count">${opts.votes ?? 0}</span><span class="l">Vote</span></button>`;
  const notes = [textNote(e), opts.installed && opts.stale ? "The source changed since you installed it." : ""].filter(Boolean);
  const note = notes.length ? `<p class="r-note">${notes.map(esc).join(" ")}</p>` : "";
  const content = e.linkOnly ? `<p class="r-sum">${esc(e.summary)}</p>` : `<div class="body">${opts.render(e.title, e.body)}</div>`;
  return head(facts.map((f) => `<span class="f">${f}</span>`).join('<span class="sep" aria-hidden="true">/</span>'), vote + install, note) + `${content}\n</article>`;
}

// The add form, the same fields on the public site (a submission for review) and the local
// page (straight into your library).
export function addForm(categories, { local }) {
  const opts = categories.map((c) => `<option value="${c.id}">${esc(c.name)}</option>`).join("");
  return `<form id="submit-form" class="form">
<h1 class="r-title">Add</h1>
<label>Link<input name="source" type="url" maxlength="500" placeholder="https://"></label>
<label>Or paste it<textarea name="body" maxlength="20000" rows="12"></textarea></label>
<label>Title<input name="title" maxlength="120"${local ? "" : " required"}></label>
<label>Summary<input name="summary" maxlength="280"${local ? "" : " required"}></label>
<label>Author<input name="author" maxlength="80" autocomplete="nickname"${local ? "" : " required"}></label>
<div class="pair"><label>Category<select name="category"${local ? "" : " required"}>${local ? '<option value="">Auto</option>' : '<option value=""></option>'}${opts}</select></label>
<label>Kind<select name="kind">${local ? '<option value="">Auto</option>' : ""}<option value="prompt">Prompt</option><option value="skill">Skill</option></select></label></div>
${local ? "" : '<div id="turnstile"></div>'}
<button class="btn btn-solid" type="submit">${local ? "Add" : "Send for review"}</button>
<p class="form-status" id="form-status" role="status"></p>
</form>`;
}

export function cliPage(repoUrl = REPO_URL) {
  const installCmd = `git clone ${repoUrl}.git\ncd mysterion && ./scripts/build.sh ~/.local/bin/mysterion\nln -sf ~/.local/bin/mysterion ~/.local/bin/mys`;
  const cmds = [
    ["mys", "Open the interactive terminal UI (My library & Public library)"],
    ["mys s <query>", "Fuzzy search your saved skills (--public for the full catalog)"],
    ["mys save <id>", "Save a public skill into your library (mys unsave <id> to remove)"],
    ["mys use <id>", "Load a skill on demand and record usage"],
    ["mys stats", "See which skills get used and which can be pruned"],
    ["mys web", "Browse your local and public libraries in the browser"],
  ];
  const rows = cmds.map(([c, d]) => `<tr><td><code>${esc(c)}</code></td><td>${esc(d)}</td></tr>`).join("\n");
  return `<article class="cli-doc">
<h1 class="r-title">The Mysterion CLI</h1>
<p class="r-sum">Search, save, and load prompts and agent skills on demand from your terminal or coding agent, without bloating every system prompt.</p>
<div class="r-act">
<a class="btn btn-solid" href="${esc(repoUrl)}" target="_blank" rel="noopener">${icon.github}View on GitHub</a>
<a class="btn" href="/">Browse library</a>
</div>
<div class="body">
<h2>Install from source</h2>
<p>Requires Go 1.26+. Build the binary and link the short <code>mys</code> alias onto your PATH:</p>
<div class="cli-install"><pre><code id="cli-install-code">${esc(installCmd)}</code></pre><button class="btn" id="copy-cli" type="button">Copy</button></div>
<h2>Commands</h2>
<table><tbody>
${rows}
</tbody></table>
</div>
</article>`;
}

// A whole public page. site: { siteKey, counts }; page: "index" | "prompt" | "submit" | "cli" | "404".
export function layout(site, { title, description, body, page, id = "" }) {
  const cfg = JSON.stringify({ siteKey: site.siteKey, page, id, ...(site.counts ? { counts: site.counts } : {}) }).replace(/</g, "\\u003c");
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)}</title>
<meta name="description" content="${esc(description)}">
<meta name="color-scheme" content="dark light">
<link rel="preload" href="/assets/fonts/cinzel-latin.woff2" as="font" type="font/woff2" crossorigin>
<link rel="preload" href="/assets/fonts/eb-garamond-latin.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="/assets/base.css">
<link rel="stylesheet" href="/assets/theme.css">
<script>window.MYSTERION=${cfg}</script>
<script src="/assets/app.js" defer></script>
</head>
<body class="page-${page}">
<span class="grain" aria-hidden="true"></span>
${top({ addHref: "/submit/" })}
${body}
</body>
</html>
`;
}
