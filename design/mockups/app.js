(() => {
  const $ = (s, r = document) => r.querySelector(s);
  const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
  const root = document.documentElement;

  const S = {
    dir: 'mezzo', surface: 'web', theme: 'light',
    sel: null, cat: 'all', q: '',
    where: 'site', scope: null,
    voted: new Set(), tried: new Set(), installed: new Set(['be-delusional', 'three-am', 'five-whys-flaky']),
    fx: null, focusSearch: false,
  };
  const DIRS = ['canopy', 'mezzo', 'zine', 'capsule'];

  // ---------- library helpers ----------
  const votes = (p) => (p.votes || 0) + (S.voted.has(p.slug) ? 1 : 0);
  // the terminal and the page started with `mysterion web` run on your machine and know what is installed; the public page does not
  const local = () => S.surface === 'tui' || S.where === 'local';
  const scope = () => (local() ? S.scope || (S.surface === 'tui' ? 'all' : 'mine') : 'all');
  const isIn = (slug) => local() && S.installed.has(slug);
  const mine = () => [...allRanked().filter((p) => S.installed.has(p.slug)), ...LOCAL];
  const pool = () => (scope() === 'mine' ? mine() : allRanked());
  const fit = () => { const l = pool(); if (l.length && !l.some((p) => p.slug === S.sel)) S.sel = l[0].slug; };
  const allRanked = () => [...PROMPTS].sort((a, b) => votes(b) - votes(a));
  const rankOf = (p) => allRanked().findIndex((x) => x.slug === p.slug) + 1;
  const catName = (id) => (CATS.find((c) => c.id === id) || { name: 'All' }).name;
  const catIndex = (id) => CATS.findIndex((c) => c.id === id);
  const shown = () => {
    const q = S.q.trim().toLowerCase();
    return pool().filter((p) => (S.cat === 'all' || p.cat === S.cat)
      && (!q || (p.title + ' ' + p.blurb + ' ' + (p.by || '')).toLowerCase().includes(q)));
  };
  const cur = () => [...PROMPTS, ...LOCAL].find((p) => p.slug === S.sel) || pool()[0] || allRanked()[0];
  const nextUntried = () => allRanked().find((p) => !S.tried.has(p.slug));

  // ---------- icons, one stroke weight ----------
  const ICONS = {
    up: '<path d="M12 19V5M5 12l7-7 7 7"/>',
    search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    arrow: '<path d="M5 12h14M13 6l6 6-6 6"/>',
    down: '<path d="M12 4v12M6 11l6 6 6-6M5 20h14"/>',
    check: '<path d="m5 12 5 5 9-10"/>',
    copy: '<rect x="9" y="9" width="11" height="11" rx="1"/><path d="M5 15V5h10"/>',
  };
  const ic = (n) => `<svg class="ic" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[n]}</svg>`;

  // ---------- shared pieces ----------
  const searchBox = (ph = 'Search prompts') => `<label class="search">${ic('search')}<input type="search" value="${esc(S.q)}" placeholder="${ph}" aria-label="Search prompts"></label>`;
  const catButtons = (cls) => `<div class="${cls}" role="group" aria-label="Filter by category">${[{ id: 'all', name: 'All' }, ...CATS]
    .map((c) => `<button data-act="cat" data-id="${c.id}" aria-pressed="${S.cat === c.id}"><span class="dot" aria-hidden="true"></span>${c.name}</button>`).join('')}</div>`;
  const voteBtn = (p, label) => {
    const on = S.voted.has(p.slug);
    return `<button class="vote${label ? ' vote-big' : ''}" data-act="vote" data-id="${p.slug}" aria-pressed="${on}" aria-label="${on ? 'Take back your vote for' : 'Vote for'} ${esc(p.title)}">${ic('up')}<span class="n">${votes(p)}</span>${label ? `<span class="l">${on ? 'Voted' : label}</span>` : ''}</button>`;
  };
  const docBody = (p) => (p.doc.blocks[0] && p.doc.blocks[0].t === 'h' && MD.plain(p.doc.blocks[0].text).toLowerCase() === p.title.toLowerCase() ? p.doc.blocks.slice(1) : p.doc.blocks);
  const prose = (p) => !p.file ? proseLocal(p)
    : p.err ? `<p>Could not read the source.</p>`
    : !p.doc ? `<p>Reading the source.</p>`
    : `<div class="md">${MD.html(docBody(p))}</div>`;
  const proseLocal = (p) => `<p>${esc(p.intro)}</p><ol>${p.steps.map((s) => `<li>${esc(s)}</li>`).join('')}</ol><p>${esc(p.outro)}</p>`;
  const cmd = (p) => {
    if (p.local) return `<div class="cmd"><code>mysterion submit ${p.slug}</code><button data-act="add">${ic('plus')}Submit</button></div>`;
    // a public web page cannot write to your machine: it hands you the command. The local page does the work.
    if (!local()) return `<div class="cmd"><code>mysterion install ${p.slug}</code><button data-act="copy" data-id="${p.slug}">${ic('copy')}Copy</button></div>`;
    const on = S.installed.has(p.slug);
    return `<div class="cmd"><code>mysterion ${on ? 'remove' : 'install'} ${p.slug}</code><button data-act="install" data-id="${p.slug}" aria-pressed="${on}">${on ? ic('check') + 'Remove' : ic('down') + 'Install'}</button></div>`;
  };
  const rows = (extra, sub = (p) => (p.local ? 'Only on this machine' : `${catName(p.cat)}, by ${esc(p.by)}${scope() === 'all' && isIn(p.slug) ? ', installed' : ''}`)) => {
    const list = shown();
    if (!list.length) return `<p class="empty">${scope() === 'mine' && !S.q.trim() && S.cat === 'all' ? 'Nothing installed yet.' : 'No matches.'}</p>`;
    return `<ol class="rows">${list.map((p) => `<li class="row${p.slug === cur().slug ? ' is-sel' : ''}${S.tried.has(p.slug) ? ' is-tried' : ''}" style="--k:var(--k${catIndex(p.cat)})">
      <button class="row-main" data-act="select" data-id="${p.slug}" aria-current="${p.slug === cur().slug}">
        <span class="row-rank">${p.local ? '' : rankOf(p)}</span>${extra ? `<span class="row-x" aria-hidden="true">${extra(p)}</span>` : ''}
        <span class="row-text"><span class="row-title">${esc(p.title)}</span><span class="row-cat">${sub(p)}</span></span>
      </button>${p.local ? '' : voteBtn(p)}</li>`).join('')}</ol>`;
  };
  const reader = (p, voteLabel, stamp) => `
    <header class="r-head"><h2 class="r-title">${esc(p.title)}</h2>
      <p class="r-meta">by ${esc(p.by)} <span aria-hidden="true">/</span> ${catName(p.cat)} <span aria-hidden="true">/</span> number ${rankOf(p)} of ${PROMPTS.length}</p></header>
    <div class="r-body">${prose(p)}</div>
    ${cmd(p)}
    <div class="r-vote">${voteBtn(p, voteLabel)}${S.voted.has(p.slug) ? `<span class="stamp" data-deco aria-hidden="true">${stamp}</span>` : ''}</div>`;
  const scopeNav = () => (local() ? `<div class="mz-scope" role="group" aria-label="Library">${[['mine', 'My library', mine().length], ['all', 'Public library', PROMPTS.length]]
    .map(([id, name, n]) => `<button data-act="scope" data-id="${id}" aria-pressed="${scope() === id}">${name}<span class="n">${n}</span></button>`).join('')}</div>` : '');
  const SAMPLE = 'Mockup data. Be delusional is a real skill, read from its source. The other prompts and all votes are invented.';

  // ---------- drawn assets ----------
  const hash = (s) => { let h = 2166136261; for (const c of s) { h ^= c.charCodeAt(0); h = Math.imul(h, 16777619); } return h >>> 0; };
  function sigil(slug, cls = '') {
    const h = hash(slug); const n = 3 + (h % 5); const rot = (h >> 5) % 360;
    const step = n < 5 ? 1 : 2 + ((h >> 9) % (n === 7 ? 2 : 1));
    const pt = (i, r) => { const a = (rot + (360 / n) * i) * Math.PI / 180; return [50 + r * Math.cos(a), 50 + r * Math.sin(a)]; };
    let d = '';
    for (let i = 0; i < n; i++) { const [x1, y1] = pt(i, 34); const [x2, y2] = pt(i + step, 34); d += `M${x1.toFixed(1)} ${y1.toFixed(1)}L${x2.toFixed(1)} ${y2.toFixed(1)}`; }
    if (n === 4) d += `M${pt(0, 34).map((v) => v.toFixed(1)).join(' ')}L${pt(2, 34).map((v) => v.toFixed(1)).join(' ')}`;
    const dots = Array.from({ length: n }, (_, i) => { const [x, y] = pt(i, 34); return `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="2.6" fill="currentColor" stroke="none"/>`; }).join('');
    const ticks = Array.from({ length: 24 }, (_, i) => { const a = i * 15 * Math.PI / 180; const r1 = i % 2 ? 43 : 41; return `M${(50 + r1 * Math.cos(a)).toFixed(1)} ${(50 + r1 * Math.sin(a)).toFixed(1)}L${(50 + 46 * Math.cos(a)).toFixed(1)} ${(50 + 46 * Math.sin(a)).toFixed(1)}`; }).join('');
    const inner = 8 + ((h >> 12) % 9);
    return `<svg class="sigil ${cls}" viewBox="0 0 100 100" aria-hidden="true"><g fill="none" stroke="currentColor" stroke-width="1.1" stroke-linecap="round"><circle cx="50" cy="50" r="38"/><circle cx="50" cy="50" r="${inner}"/><path d="${d}"/><path d="${ticks}" stroke-width=".8"/>${dots}</g></svg>`;
  }
  const capsule = (p, size = 36) => `<svg class="cap-mini" viewBox="-26 -26 52 52" width="${size}" height="${size}" aria-hidden="true"><g transform="rotate(${(hash(p.slug) % 50) - 25})"><path d="M-24 0a24 24 0 0 1 48 0z" fill="var(--k${catIndex(p.cat)})"/><path d="M-24 0a24 24 0 0 0 48 0z" fill="var(--cap-base)"/><rect x="-24" y="-2" width="48" height="4" fill="var(--cap-seam)"/><ellipse cx="-9" cy="-12" rx="6" ry="3.5" fill="#fff" opacity=".55"/></g></svg>`;
  const SPOTS = [[76, 96, -20], [132, 82, 15], [190, 94, -35], [244, 86, 25], [62, 150, 40], [114, 144, -10], [168, 152, 30], [224, 146, -25], [250, 198, 10], [96, 200, 20]];
  function machine() {
    const caps = allRanked().map((p, i) => { const [x, y, r] = SPOTS[i % SPOTS.length]; return `<g class="m-cap${S.tried.has(p.slug) ? ' is-out' : ''}" style="--i:${i}" transform="translate(${x} ${y}) rotate(${r})"><g class="m-jig"><path d="M-22 0a22 22 0 0 1 44 0z" fill="var(--k${catIndex(p.cat)})"/><path d="M-22 0a22 22 0 0 0 44 0z" fill="var(--cap-base)"/><rect x="-22" y="-2" width="44" height="4" fill="var(--cap-seam)"/><ellipse cx="-8" cy="-11" rx="5.5" ry="3" fill="#fff" opacity=".55"/></g></g>`; }).join('');
    const c = cur();
    return `<svg class="m-svg" viewBox="0 0 320 470" role="img" aria-label="A capsule machine holding the prompts you have not tried yet">
      <rect x="44" y="6" width="232" height="30" rx="15" fill="var(--m-dark)"/>
      <rect x="30" y="28" width="260" height="214" rx="40" fill="var(--dome)" stroke="var(--dome-edge)" stroke-width="5"/>
      ${caps}
      <path d="M58 60q8-18 34-20" fill="none" stroke="#fff" stroke-width="7" stroke-linecap="round" opacity=".7"/>
      <rect x="18" y="232" width="284" height="204" rx="30" fill="var(--m-body)"/>
      <rect x="18" y="232" width="284" height="26" rx="13" fill="var(--m-dark)"/>
      <rect x="44" y="276" width="124" height="46" rx="12" fill="var(--m-plate)"/>
      <text x="106" y="296" text-anchor="middle" class="m-t1">SPARE QUOTA</text>
      <text x="106" y="312" text-anchor="middle" class="m-t2">goes in here</text>
      <rect x="182" y="284" width="9" height="30" rx="4.5" fill="var(--m-dark)"/>
      <g class="m-crank" data-act="next" transform="translate(246 322)"><g class="m-crank-spin"><circle r="40" fill="var(--m-knob)"/><circle r="40" fill="none" stroke="var(--m-dark)" stroke-width="4"/><rect x="-9" y="-34" width="18" height="68" rx="9" fill="var(--m-dark)"/><circle r="7" fill="var(--m-knob)"/></g></g>
      <rect x="44" y="340" width="132" height="78" rx="18" fill="var(--m-dark)"/>
      <g class="m-drop" transform="translate(110 380)"><g class="m-drop-in"><path d="M-22 0a22 22 0 0 1 44 0z" fill="var(--k${catIndex(c.cat)})"/><path d="M-22 0a22 22 0 0 0 44 0z" fill="var(--cap-base)"/><rect x="-22" y="-2" width="44" height="4" fill="var(--cap-seam)"/></g></g>
      <rect x="46" y="432" width="50" height="26" rx="10" fill="var(--m-dark)"/><rect x="224" y="432" width="50" height="26" rx="10" fill="var(--m-dark)"/>
    </svg>`;
  }
  const sails = () => `<svg class="cn-sails" viewBox="0 0 1000 420" preserveAspectRatio="none" aria-hidden="true" data-deco>
      <defs><pattern id="weave" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(18)"><path d="M0 0H6" stroke="#fff" stroke-opacity=".22" stroke-width="1"/></pattern></defs>
      <g class="sail sa"><polygon points="120,0 1000,0 1000,170 380,58"/></g>
      <g class="sail sb"><polygon points="250,0 760,0 1000,235 1000,300 520,120"/></g>
      <g class="sail sc"><polygon points="430,160 1000,96 1000,268 610,246"/></g>
      <g class="sail sa2"><polygon points="560,0 1000,0 1000,118"/></g>
      <g class="sail sb2"><polygon points="0,0 330,0 700,150 640,190"/></g>
      <rect class="sail-weave" width="1000" height="420" fill="url(#weave)"/>
    </svg>`;

  // ---------- the four web screens ----------
  const WEB = {
    canopy(p) {
      return `<div class="cn">
        <section class="cn-hero">${sails()}
          <div class="cn-left">
            <a class="cn-logo" href="#" data-act="home">Mysterion</a>
            ${catButtons('cn-nav')}
            <h1 class="cn-h1">Cast<br>in<br>color</h1>
            <p class="cn-count">${PROMPTS.length - S.tried.size} of ${PROMPTS.length} left to try</p>
          </div>
          <div class="cn-tools">${searchBox()}<button class="btn" data-act="add">${ic('plus')}Add yours</button></div>
          <div class="cn-pitch"><p>Prompts worth your spare quota, ranked by the votes of strangers.</p>
            <button class="btn btn-solid" data-act="next">Give me one${ic('arrow')}</button></div>
        </section>
        <main class="cn-grid">
          <section class="cn-list" aria-label="Ranked prompts"><h2>The chart</h2>${rows((x) => '<span class="swatch"></span>')}</section>
          <article class="cn-read" style="--k:var(--k${catIndex(p.cat)})"><span class="cn-band" data-deco aria-hidden="true"></span>${reader(p, 'Vote this up', 'A new sail is up')}</article>
        </main>
        <footer class="foot">${SAMPLE}</footer>
      </div>`;
    },
    mezzo(p) {
      return `<div class="mz"><span class="grain" data-deco aria-hidden="true"></span>
        <header class="mz-top"><a class="mz-logo" href="#" data-act="home">${sigil('mysterion', 'mz-mark')}<span>Mysterion</span></a>${scopeNav()}
          <div class="mz-tools">${searchBox('Search')}<button class="btn btn-solid" data-act="next">Next untried</button><button class="btn" data-act="add">${ic('plus')}Add</button></div></header>
        <main class="mz-lower">
          <section class="mz-list" aria-label="Ranked prompts">${catButtons('mz-nav')}${rows((x) => sigil(x.slug, 'mz-thumb'))}</section>
          <article class="mz-read">
            <header class="mz-rhead"><div><h1 class="r-title">${esc(p.title)}</h1><p class="r-meta">${p.local ? 'Only on this machine' : `by ${esc(p.by)}${p.src ? `, from <a href="${esc(p.src)}" target="_blank" rel="noopener noreferrer">${esc(p.srcLabel)}</a>, read ${esc(p.read)}` : ''}`}</p></div>
              <figure class="mz-plate" data-deco aria-hidden="true">${sigil(p.slug, 'mz-big')}</figure></header>
            <div class="mz-act">${p.local ? '' : voteBtn(p, 'Vote')}${cmd(p)}</div>
            <div class="r-body">${prose(p)}</div>
          </article>
        </main>
        <footer class="foot">${SAMPLE}</footer>
      </div>`;
    },
    zine(p) {
      return `<div class="zn"><span class="reg r1" data-deco aria-hidden="true"></span><span class="reg r2" data-deco aria-hidden="true"></span>
        <header class="zn-mast"><span class="zn-dots" data-deco aria-hidden="true"></span>
          <div class="zn-name"><h1 class="zn-logo">Mysterion</h1><p class="zn-tag"><span>Prompts worth your spare quota. Ranked by strangers. Photocopy freely.</span></p></div>
          <div class="zn-tools">${searchBox()}<button class="btn" data-act="add">${ic('plus')}Add yours</button><button class="btn btn-solid" data-act="next">Give me one${ic('arrow')}</button></div></header>
        <main class="zn-main">
          <section class="zn-chart" aria-label="Ranked prompts"><h2>The chart</h2>${catButtons('zn-cats')}${rows()}</section>
          <article class="zn-sheet"><span class="tape t1" data-deco aria-hidden="true"></span><span class="tape t2" data-deco aria-hidden="true"></span>${reader(p, 'Vote this up', 'Voted')}</article>
        </main>
        <footer class="foot">${SAMPLE}</footer>
      </div>`;
    },
    capsule(p) {
      const left = PROMPTS.length - S.tried.size;
      return `<div class="cp">
        <header class="cp-top"><a class="cp-logo" href="#" data-act="home">mysterion</a>
          <div class="cp-tools">${searchBox()}<button class="btn" data-act="add">${ic('plus')}Add yours</button></div></header>
        <main class="cp-main">
          <section class="cp-machine" aria-label="Get a prompt">${machine()}
            <button class="btn btn-solid cp-crank" data-act="next">Turn the crank</button>
            <p class="cp-note">${left ? `${left} of ${PROMPTS.length} still inside. The crank drops the top one you have not tried.` : 'The machine is empty. You tried every one.'}</p></section>
          <article class="cp-read" style="--k:var(--k${catIndex(p.cat)})"><span class="cp-shell" data-deco aria-hidden="true">${capsule(p, 64)}</span>${reader(p, 'Vote this up', 'Yes!')}${S.voted.has(p.slug) ? '<span class="confetti" data-deco aria-hidden="true"><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i></span>' : ''}</article>
          <section class="cp-shelf" aria-label="Ranked prompts"><h2>On the shelf</h2>${catButtons('cp-cats')}${rows((x) => capsule(x))}</section>
        </main>
        <footer class="foot">${SAMPLE}</footer>
      </div>`;
    },
  };
  function roman(n) { const m = [[10, 'X'], [9, 'IX'], [5, 'V'], [4, 'IV'], [1, 'I']]; let s = ''; for (const [v, r] of m) while (n >= v) { s += r; n -= v; } return s; }

  // ---------- render ----------
  const app = $('#app');
  function render() {
    root.dataset.dir = S.dir; root.dataset.surface = S.surface; root.dataset.theme = S.theme;
    document.querySelectorAll('.pill').forEach((g) => g.querySelectorAll('button').forEach((b) => b.setAttribute('aria-pressed', String((g.dataset.group === 'surface' ? (S.surface === 'tui' ? 'tui' : S.where === 'local' ? 'local' : 'web') : S[g.dataset.group]) === b.dataset.v))));
    history.replaceState(null, '', `#${S.dir}/${S.surface}/${S.theme}${S.where === 'local' ? '/local' : ''}`);
    const p = cur();
    if (S.surface === 'web') {
      app.innerHTML = WEB[S.dir](p);
    } else {
      app.innerHTML = `<div class="desk"><div class="term" role="img" aria-label="Terminal mockup of mysterion. Keys: j and k to move, tab to switch between my library and the public library, v to vote, n for the next untried prompt, i to install."><div class="term-bar"><span></span><span></span><span></span><b>mysterion</b></div><div class="screen" id="screen"></div></div><p class="desk-note">Keys work: <kbd>j</kbd> <kbd>k</kbd> <kbd>tab</kbd> <kbd>d</kbd> <kbd>u</kbd> <kbd>v</kbd> <kbd>n</kbd> <kbd>i</kbd></p></div>`;
      TUI.draw($('#screen'), S, api);
    }
    if (S.fx) { root.dataset.fx = S.fx; clearTimeout(render.t); render.t = setTimeout(() => { delete root.dataset.fx; }, 1300); S.fx = null; }
    // a newly opened prompt starts at its title: needed below a long text, and on a phone where the list sits above
    if (S.toReader) { const t = document.querySelector('.r-title'); const bar = parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--bar-h')) || 0;
      if (t && S.surface === 'web') { let top = 0; for (let e = t; e; e = e.offsetParent) top += e.offsetTop; const y = top - scrollY; if (y < bar + 8 || y > innerHeight * 0.5) window.scrollTo(0, Math.max(0, top - bar - 32)); } S.toReader = false; }
    if (S.focusSearch) { const i = $('input[type=search]'); if (i) { i.focus(); i.setSelectionRange(i.value.length, i.value.length); } S.focusSearch = false; }
  }
  function toast(msg) { const t = $('#toast'); t.textContent = msg; t.classList.add('on'); clearTimeout(toast.t); toast.t = setTimeout(() => t.classList.remove('on'), 2600); }

  // ---------- actions ----------
  const ACT = {
    select(id) { S.sel = id; S.tried.add(id); S.fx = 'open'; S.scroll = 0; S.toReader = true; },
    scope(id) { S.scope = id; S.scroll = 0; fit(); },
    copy(id) { if (navigator.clipboard) navigator.clipboard.writeText(`mysterion install ${id}`).catch(() => {}); toast('Copied.'); },
    vote(id) { if (cur().local && id === cur().slug) return; if (S.voted.has(id)) S.voted.delete(id); else { S.voted.add(id); S.fx = 'vote'; } },
    cat(id) { S.cat = id; },
    next() { const n = nextUntried(); if (!n) { toast('Nothing left untried.'); return; } if (local()) S.scope = 'all'; S.sel = n.slug; S.tried.add(n.slug); S.fx = 'next'; S.scroll = 0; S.toReader = true; },
    install(id) { if (!local() || LOCAL.some((p) => p.slug === id)) return; if (S.installed.has(id)) { S.installed.delete(id); toast('Removed.'); } else { S.installed.add(id); toast('Installed.'); } },
    add() { toast('Mockup: the add form opens here.'); },
    home() { S.cat = 'all'; S.q = ''; },
  };
  const api = { votes, allRanked, rankOf, catName, catIndex, cur, shown, hash, list: pool, scope, isIn, counts: () => [mine().length, PROMPTS.length] };
  function act(name, id) {
    if (!ACT[name]) return;
    ACT[name](id); render();
  }
  document.addEventListener('click', (e) => {
    const pb = e.target.closest('.pill button');
    if (pb) { const g = pb.parentElement.dataset.group; const v = pb.dataset.v;
      if (g === 'surface') { S.surface = v === 'tui' ? 'tui' : 'web'; if (v !== 'tui') S.where = v === 'local' ? 'local' : 'site'; fit(); window.scrollTo(0, 0); } else S[g] = v;
      render(); return; }
    const el = e.target.closest('[data-act]');
    if (!el) return;
    if (el.tagName === 'A') e.preventDefault();
    act(el.dataset.act, el.dataset.id);
  });
  document.addEventListener('input', (e) => { if (e.target.matches('input[type=search]')) { S.q = e.target.value; S.focusSearch = true; render(); } });
  document.addEventListener('keydown', (e) => {
    if (S.surface !== 'tui' || e.metaKey || e.ctrlKey || e.altKey) return;
    const list = pool(); const i = list.findIndex((p) => p.slug === cur().slug);
    const k = e.key;
    if (k === 'Tab') act('scope', scope() === 'mine' ? 'all' : 'mine');
    else if (!list.length && (k === 'j' || k === 'k' || k === 'ArrowDown' || k === 'ArrowUp')) return;
    else if (k === 'j' || k === 'ArrowDown') act('select', list[Math.min(list.length - 1, i + 1)].slug);
    else if (k === 'k' || k === 'ArrowUp') act('select', list[Math.max(0, i - 1)].slug);
    else if (k === 'v') act('vote', cur().slug);
    else if (k === 'n' || k === ' ') act('next');
    else if (k === 'i') act('install', cur().slug);
    else if (k === 'd') { S.scroll = (S.scroll || 0) + 8; render(); }
    else if (k === 'u') { S.scroll = Math.max(0, (S.scroll || 0) - 8); render(); }
    else return;
    e.preventDefault();
  });
  document.addEventListener('pointermove', (e) => {
    const pl = e.target.closest && e.target.closest('.mz-plate'); if (!pl) return;
    const r = pl.getBoundingClientRect();
    pl.style.setProperty('--mx', ((e.clientX - r.left) / r.width * 100).toFixed(1) + '%');
    pl.style.setProperty('--my', ((e.clientY - r.top) / r.height * 100).toFixed(1) + '%');
  });

  // ---------- boot ----------
  const [d, s, t, wh] = location.hash.slice(1).split('/');
  if (wh === 'local') S.where = 'local';
  if (DIRS.includes(d)) S.dir = d;
  if (s === 'web' || s === 'tui') S.surface = s;
  if (t === 'light' || t === 'dark') S.theme = t;
  else if (matchMedia('(prefers-color-scheme: dark)').matches) S.theme = 'dark';
  S.sel = allRanked()[0].slug; S.tried.add(S.sel);
  const bar = $('.bar');
  const setBar = () => root.style.setProperty('--bar-h', bar.offsetHeight + 'px');
  new ResizeObserver(() => { setBar(); if (S.surface === 'tui') render(); }).observe(document.body);
  setBar();
  // entries that point at a file: read it and render the text. ?repeat=N repeats it, to test very long skills.
  const repeat = Math.max(1, +new URLSearchParams(location.search).get('repeat') || 1);
  PROMPTS.filter((p) => p.file).forEach((p) => fetch(p.file).then((r) => (r.ok ? r.text() : Promise.reject(r.status)))
    .then((text) => { p.doc = MD.parse(repeat > 1 ? text + ('\n\n' + text.replace(/^---[\s\S]*?\n---\n/, '')).repeat(repeat - 1) : text); render(); })
    .catch(() => { p.err = true; render(); }));
  (document.fonts ? document.fonts.ready : Promise.resolve()).then(render);
  render();
})();
