// Terminal mockups. Everything is drawn into a grid of character cells, so a real
// terminal (Bubble Tea + Lip Gloss) can draw the same thing: no images, no CSS layout.
window.TUI = (() => {
  const esc = (s) => s.replace(/[&<>]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' }[c]));

  class Buf {
    constructor(w, h) { this.w = w; this.h = h; this.c = Array.from({ length: w * h }, () => ({ ch: ' ', f: 'fg', b: 'bg', bd: 0 })); }
    set(x, y, ch, s = {}) {
      if (x < 0 || y < 0 || x >= this.w || y >= this.h) return;
      const c = this.c[y * this.w + x];
      if (ch !== null) c.ch = ch;
      if (s.f) c.f = s.f; if (s.b) c.b = s.b; if (s.bd !== undefined) c.bd = s.bd;
    }
    put(x, y, str, s) { [...str].forEach((ch, i) => this.set(x + i, y, ch, s)); }
    fill(x, y, w, h, s, ch = ' ') { for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) this.set(x + i, y + j, ch, s); }
    paint(x, y, w, h, s) { for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) this.set(x + i, y + j, null, s); }
    box(x, y, w, h, s, kind = 'round') {
      const k = { round: '╭╮╰╯─│', square: '┌┐└┘─│', double: '╔╗╚╝═║' }[kind];
      for (let i = 1; i < w - 1; i++) { this.set(x + i, y, k[4], s); this.set(x + i, y + h - 1, k[4], s); }
      for (let j = 1; j < h - 1; j++) { this.set(x, y + j, k[5], s); this.set(x + w - 1, y + j, k[5], s); }
      this.set(x, y, k[0], s); this.set(x + w - 1, y, k[1], s); this.set(x, y + h - 1, k[2], s); this.set(x + w - 1, y + h - 1, k[3], s);
    }
    html() {
      const col = (v, p) => (v[0] === '#' ? [null, `${p === 'f' ? 'color' : 'background'}:${v}`] : [`${p}-${v}`, null]);
      let out = '';
      for (let y = 0; y < this.h; y++) {
        let row = ''; let run = ''; let key = null; let open = '';
        for (let x = 0; x < this.w; x++) {
          const c = this.c[y * this.w + x];
          const k = c.f + '|' + c.b + '|' + c.bd;
          if (k !== key) {
            if (key !== null) row += open + esc(run) + '</span>';
            const [fc, fs] = col(c.f, 'f'); const [bc, bs] = col(c.b, 'b');
            const cls = [fc, bc, c.bd ? 'bd' : ''].filter(Boolean).join(' ');
            const st = [fs, bs].filter(Boolean).join(';');
            open = `<span class="${cls}"${st ? ` style="${st}"` : ''}>`; run = ''; key = k;
          }
          run += c.ch;
        }
        row += open + esc(run) + '</span>';
        out += `<div class="trow">${row}</div>`;
      }
      return out;
    }
  }

  // ---------- big type made of block characters ----------
  const G = {
    S: ['####', '#...', '####', '...#', '####'], P: ['####', '#..#', '####', '#...', '#...'],
    E: ['####', '#...', '###.', '#...', '####'], L: ['#...', '#...', '#...', '#...', '####'],
    B: ['###.', '#..#', '###.', '#..#', '###.'], O: ['####', '#..#', '#..#', '#..#', '####'],
    K: ['#..#', '#.#.', '##..', '#.#.', '#..#'],
    M: ['#...#', '##.##', '#.#.#', '#...#', '#...#'], Y: ['#.#', '#.#', '###', '.#.', '.#.'],
    T: ['###', '.#.', '.#.', '.#.', '.#.'], R: ['###.', '#..#', '###.', '#.#.', '#..#'],
    I: ['#', '#', '#', '#', '#'], N: ['#..#', '##.#', '#.##', '#..#', '#..#'],
    0: ['###', '#.#', '#.#', '#.#', '###'], 1: ['.#.', '##.', '.#.', '.#.', '###'], 2: ['###', '..#', '###', '#..', '###'],
    3: ['###', '..#', '###', '..#', '###'], 4: ['#.#', '#.#', '###', '..#', '..#'], 5: ['###', '#..', '###', '..#', '###'],
    6: ['###', '#..', '###', '#.#', '###'], 7: ['###', '..#', '..#', '..#', '..#'], 8: ['###', '#.#', '###', '#.#', '###'],
    9: ['###', '#.#', '###', '..#', '###'],
  };
  // five glyph rows squeezed into three terminal rows with half blocks
  function big(B, x, y, str, s, gap = 1, only = null) {
    let cx = x;
    for (const ch of String(str)) {
      const g = G[ch]; if (!g) { cx += 2; continue; }
      for (let r = 0; r < 3; r++) for (let i = 0; i < g[0].length; i++) {
        const top = g[r * 2][i] === '#'; const bot = r * 2 + 1 < 5 && g[r * 2 + 1][i] === '#';
        if ((top || bot) && (!only || only(cx + i, y + r))) B.set(cx + i, y + r, top && bot ? '█' : top ? '▀' : '▄', s);
      }
      cx += g[0].length + gap;
    }
    return cx - x - gap;
  }
  const bigW = (str, gap = 1) => [...String(str)].reduce((n, ch) => n + (G[ch] ? G[ch][0].length + gap : 2), -gap);

  function wrap(text, w) {
    const out = []; let line = '';
    for (const word of text.split(' ')) {
      if ((line + ' ' + word).trim().length > w) { out.push(line); line = word; } else line = (line + ' ' + word).trim();
    }
    if (line) out.push(line);
    return out;
  }
  const clip = (s, w) => (s.length > w ? s.slice(0, Math.max(0, w - 1)) + '…' : s);
  const spaced = (s) => s.toUpperCase().split('').join(' ');
  const ROMAN = ['', 'I', 'II', 'III', 'IV', 'V', 'VI', 'VII', 'VIII', 'IX', 'X'];

  // markdown blocks as terminal lines: { t, bd, f, mark } where mark is the width of a list marker to embolden
  function mdLines(bs, w, out = [], ind = '', tight = false) {
    bs.forEach((b, bi) => {
      if (bi && !tight) out.push({ t: ind.replace(/\s+$/, '') });
      const room = Math.max(8, w - ind.length);
      const push = (t, st) => out.push({ t: ind + t, ...st });
      if (b.t === 'h') wrap(MD.plain(b.text).toUpperCase(), room).forEach((l) => push(l, { bd: 1 }));
      else if (b.t === 'p') wrap(MD.plain(b.text), room).forEach((l) => push(l));
      else if (b.t === 'code') b.text.split('\n').forEach((l) => push(clip('  ' + l, room), { f: 'dim' }));
      else if (b.t === 'hr') push('─'.repeat(room), { f: 'rule' });
      else if (b.t === 'quote') mdLines(b.kids, w, out, ind + '│ ');
      else if (b.t === 'list') b.items.forEach((it, k) => {
        const mark = b.ordered ? `${k + 1}. ` : '• '; const at = out.length;
        mdLines(it, w, out, ind + ' '.repeat(mark.length), true);
        if (out[at]) { out[at].t = ind + mark + out[at].t.slice(ind.length + mark.length); out[at].mark = [ind.length, mark.length]; }
      });
    });
    return out;
  }

  // ---------- shared panes ----------
  function drawList(B, r, S, api, o) {
    const list = api.list(); const cur = api.cur();
    const per = o.two ? 2 : 1;
    if (!list.length) B.put(r.x + 1, r.y, 'Nothing installed yet.', { f: 'dim', b: o.bg || 'bg' });
    // the window follows the selected row, so a list longer than the pane stays reachable
    const rows = Math.floor(r.h / per); const start = Math.max(0, list.findIndex((p) => p.slug === cur.slug) - rows + 1);
    list.slice(start, start + rows).forEach((p, k) => {
      const i = p.local ? -1 : api.rankOf(p) - 1; const y = r.y + k * per; const sel = p.slug === cur.slug;
      const base = sel ? o.sel : { f: 'fg', b: o.bg || 'bg' };
      B.fill(r.x, y, r.w, per, base);
      const rank = p.local ? '·' : o.rank ? o.rank(i + 1) : String(i + 1);
      B.put(r.x + 1, y, rank.padStart(o.rankW || 2), { ...base, bd: 1, f: sel ? base.f : (o.rankF || base.f) });
      let tx = r.x + 2 + (o.rankW || 2);
      if (o.mark) { const m = o.mark(p, sel); B.put(tx, y, m.ch, { f: m.f, b: base.b }); tx += 2; }
      const v = p.local ? '' : String(api.votes(p)); const voted = S.voted.has(p.slug);
      B.put(tx, y, clip(p.title, r.x + r.w - tx - v.length - 4), { ...base, bd: sel ? 1 : 0 });
      if (!p.local) B.put(r.x + r.w - v.length - 3, y, (voted ? '▲ ' : '△ ') + v, { ...base, f: sel ? base.f : (voted ? o.voteF || 'a' : 'dim') });
      if (o.two) B.put(tx, y + 1, clip(o.sub ? o.sub(p) : p.local ? 'only on this machine' : `${api.catName(p.cat).toLowerCase()}, by ${p.by}${api.scope() === 'all' && api.isIn(p.slug) ? ', installed' : ''}`, r.w - 8), { ...base, f: sel ? base.f : 'dim' });
    });
  }
  function drawReader(B, r, S, api, o) {
    const p = api.cur(); const bg = o.bg || 'bg'; const pad = o.pad ?? 2;
    B.fill(r.x, r.y, r.w, r.h, { f: 'fg', b: bg });
    if (o.frame) B.box(r.x, r.y, r.w, r.h, { f: o.frameF || 'dim', b: bg }, o.frame);
    const x = r.x + pad + (o.frame ? 1 : 0); const w = Math.min(r.w - 2 * pad - (o.frame ? 2 : 0), 66);
    let y = r.y + 1;
    // wrap the plain title first: spaced caps double its width and wrap() would swallow the word gaps
    for (const l of wrap(p.title, o.title === spaced ? Math.floor(w / 2) : w)) B.put(x, y++, clip(o.title ? o.title(l) : l, w), { f: o.titleF || 'fg', b: bg, bd: 1 });
    B.put(x, y++, clip(o.meta ? o.meta(p) : `by ${p.by} / ${api.catName(p.cat).toLowerCase()} / number ${api.rankOf(p)} of ${api.allRanked().length}`, w), { f: 'dim', b: bg });
    y++;
    const room = r.y + r.h - 6;
    let body;
    if (p.file) {
      const bs = p.doc ? p.doc.blocks : [{ t: 'p', text: p.err ? 'Could not read the source.' : 'Reading the source.' }];
      const first = bs[0] && bs[0].t === 'h' && MD.plain(bs[0].text).toLowerCase() === p.title.toLowerCase() ? 1 : 0;
      body = mdLines(bs.slice(first), w);
    } else {
      body = [...wrap(p.intro, w), ''].map((t) => ({ t }));
      p.steps.forEach((s, i) => wrap(s, w - 3).forEach((l, j) => body.push({ t: (j ? '   ' : `${i + 1}. `) + l, mark: j ? null : [0, 2] })));
      body.push({ t: '' }, ...wrap(p.outro, w).map((t) => ({ t })));
    }
    // long text scrolls inside the pane; the install line and the votes stay put below it
    const view = room - y; const max = Math.max(0, body.length - view);
    S.scroll = Math.max(0, Math.min(S.scroll || 0, max));
    body.slice(S.scroll, S.scroll + view).forEach((l, k) => {
      B.put(x, y + k, l.t, { f: l.f || 'fg', b: bg, bd: l.bd ? 1 : 0 });
      if (l.mark) B.put(x + l.mark[0], y + k, l.t.slice(l.mark[0], l.mark[0] + l.mark[1] - 1), { f: o.numF || 'a', b: bg, bd: 1 });
    });
    if (max) {
      const thumb = Math.max(1, Math.round(view * view / body.length)); const at = Math.round((view - thumb) * S.scroll / max);
      for (let k = 0; k < view; k++) B.set(r.x + r.w - 1, y + k, k >= at && k < at + thumb ? '┃' : '│', { f: k >= at && k < at + thumb ? 'fg' : 'rule', b: bg });
    }
    // install line and the vote count at monumental size
    const by = r.y + r.h - 5;
    if (p.local) { B.put(x, by, clip(`$ mysterion submit ${p.slug}`, w), { f: o.cmdF || 'b', b: bg, bd: 1 }); B.put(x, by + 2, 'Not in the public library.', { f: 'dim', b: bg }); return; }
    const inst = S.installed.has(p.slug);
    B.put(x, by, clip(`$ mysterion ${inst ? 'remove' : 'install'} ${p.slug}`, w), { f: o.cmdF || 'b', b: bg, bd: 1 });
    if (inst) B.put(x + Math.min(w - 12, `$ mysterion remove ${p.slug}`.length + 2), by, '✓ installed', { f: 'a', b: bg });
    const v = String(api.votes(p));
    big(B, x, by + 1, v, { f: o.bigF || 'a', b: bg });
    B.put(x + bigW(v) + 2, by + 3, o.stamp === false && S.voted.has(p.slug) ? 'votes, yours included' : 'votes', { f: 'dim', b: bg });
    if (S.voted.has(p.slug) && o.stamp !== false) {
      const t = ` ${o.stamp || 'VOTED'} `; const sx = x + bigW(v) + 10;
      if (sx + t.length + 2 < r.x + r.w - 1) { B.box(sx, by + 1, t.length + 2, 3, { f: o.stampF || 'a', b: bg, bd: 1 }, 'double'); B.put(sx + 1, by + 2, t, { f: o.stampF || 'a', b: bg, bd: 1 }); }
    }
  }
  function keys(B, y, o = {}) {
    const items = [['j/k', 'move'], ...(o.scope ? [['tab', 'library']] : []), ['v', 'vote'], ['n', B.w < 80 ? 'next' : o.next || 'give me one'], ['i', 'install'], ...(o.scroll ? [['d/u', 'scroll']] : []), ['/', 'search'], ['q', 'quit']];
    let x = 2;
    for (const [k, l] of items) { if (x + k.length + 1 + l.length > B.w - (B.w < 80 ? 0 : 1)) break; B.put(x, y, k, { f: o.keyF || 'a', bd: 1 }); B.put(x + k.length + 1, y, l, { f: 'dim' }); x += k.length + l.length + (B.w < 80 ? 3 : 4); }
  }
  const SAMPLE = 'sample library, all made up';

  // ---------- the four terminal screens ----------
  const DRAW = {
    // Canopy: three translucent silks cross the top of the screen; overlaps mix like real cloth.
    canopy(B, S, api, narrow) {
      const dark = S.theme === 'dark'; const W = B.w; const top = 7;
      const ground = dark ? [18, 20, 58] : [242, 240, 236];
      const silks = [
        { c: dark ? [106, 112, 230] : [43, 47, 127], pts: [[0.12, 0], [1, 0], [1, 0.42], [0.38, 0.16]] },
        { c: dark ? [224, 102, 143] : [178, 58, 101], pts: [[0.25, 0], [0.76, 0], [1, 0.6], [1, 0.78], [0.52, 0.3]] },
        { c: dark ? [246, 196, 69] : [242, 179, 26], pts: [[0.43, 0.42], [1, 0.26], [1, 0.72], [0.61, 0.66]] },
        { c: dark ? [106, 112, 230] : [43, 47, 127], pts: [[0.56, 0], [1, 0], [1, 0.3]] },
        { c: dark ? [224, 102, 143] : [178, 58, 101], pts: [[0.3, 0.55], [0.7, 0.4], [1, 1], [0.5, 1]] },
      ];
      const inside = (px, py, pts) => { let c = false; for (let i = 0, j = pts.length - 1; i < pts.length; j = i++) { const [xi, yi] = pts[i]; const [xj, yj] = pts[j]; if ((yi > py) !== (yj > py) && px < (xj - xi) * (py - yi) / (yj - yi) + xi) c = !c; } return c; };
      const leftW = narrow ? 0 : 30;
      for (let y = 0; y < top; y++) for (let x = leftW; x < W; x++) {
        let c = ground.slice(); let hit = 0;
        for (const s of silks) if (inside((x + 0.5) / W, (y + 0.5) / top, s.pts)) {
          hit++;
          c = c.map((v, i) => { const m = dark ? 255 - (255 - v) * (255 - s.c[i]) / 255 : v * s.c[i] / 255; return v + (m - v) * 0.82; });
        }
        if (hit) B.set(x, y, (x + y) % 3 ? ' ' : '░', { b: `#${c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('')}`, f: dark ? '#ffffff22' : '#ffffff55' });
      }
      if (narrow) { B.fill(0, 0, 22, 3, { b: 'bg' }); }
      B.put(2, 1, spaced('mysterion'), { f: 'a', bd: 1 });
      if (!narrow) { B.put(2, 3, spaced('cast in'), { f: 'a' }); B.put(2, 4, spaced('color'), { f: 'a' }); B.put(2, 6, SAMPLE, { f: 'dim' }); }
      B.put(0, top, '─'.repeat(W), { f: 'rule' });
      const H = B.h; const lw = narrow ? W - 2 : 40;
      B.put(2, top + 1, spaced('the chart'), { f: 'a', bd: 1 });
      const list = { x: 1, y: top + 3, w: lw, h: narrow ? 10 : 20 };
      const silk = ['a', 'b', 'c'];
      drawList(B, list, S, api, { two: !narrow, sel: { f: 'selfg', b: 'sel' }, mark: (p, sel) => ({ ch: '█', f: sel ? 'selfg' : silk[api.catIndex(p.cat) % 3] }) });
      const rd = narrow ? { x: 0, y: list.y + list.h + 1, w: W, h: H - list.y - list.h - 3 } : { x: lw + 3, y: top + 1, w: W - lw - 4, h: H - top - 3 };
      if (!narrow) for (let y = top + 1; y < H - 2; y++) B.set(lw + 2, y, '│', { f: 'rule' });
      else B.put(0, rd.y - 1, '─'.repeat(W), { f: 'rule' });
      drawReader(B, rd, S, api, { title: spaced, titleF: 'a', numF: 'b', cmdF: 'a', bigF: 'b', stamp: 'A NEW SAIL IS UP', stampF: 'b' });
      B.put(0, H - 2, '─'.repeat(W), { f: 'rule' });
      keys(B, H - 1, { keyF: 'a' });
    },

    // Mezzotint: a plate that comes out of the dark, drawn in shade characters.
    mezzo(B, S, api, narrow) {
      const W = B.w; const H = B.h; const p = api.cur();
      B.put(2, 1, spaced('mysterion'), { f: 'fg', bd: 1 });
      B.put(0, 2, '─'.repeat(W), { f: 'rule' });
      // which library the list shows: tab switches; the mark under the current one sits on the rule
      { const [nm, na] = api.counts(); const long = W > 70; const tabs = [[long ? 'my library' : 'mine', nm, 'mine'], [long ? 'public library' : 'public', na, 'all']];
        let tx = W - 2 - tabs.reduce((n, [l, c]) => n + l.length + String(c).length + 1, 0) - 3;
        for (const [l, c, id] of tabs) { const on = api.scope() === id; B.put(tx, 1, l, { f: on ? 'fg' : 'dim', bd: on ? 1 : 0 }); B.put(tx + l.length + 1, 1, String(c), { f: 'dim' }); if (on) B.put(tx, 2, '━'.repeat(l.length), { f: 'fg' }); tx += l.length + String(c).length + 4; } }
      const lw = narrow ? W - 2 : 40;
      const list = { x: 1, y: 3, w: lw, h: narrow ? 10 : 20 };
      drawList(B, list, S, api, { two: !narrow, sel: { f: 'selfg', b: 'sel' }, voteF: 'fg' });
      const rd = narrow ? { x: 0, y: list.y + list.h + 1, w: W, h: H - list.y - list.h - 3 } : { x: lw + 3, y: 3, w: W - lw - 4, h: H - 5 };
      if (!narrow) {
        for (let y = 3; y < H - 2; y++) B.set(lw + 2, y, '│', { f: 'rule' });
        // the plate of the open prompt, engraved in braille dots: 2 by 4 dots a cell
        const h = api.hash(p.slug); const n = 3 + (h % 5); const rot = (h >> 5) % 360; const step = n < 5 ? 1 : 2;
        const pts = Array.from({ length: n }, (_, i) => { const a = (rot + 360 / n * i) * Math.PI / 180; return [0.7 * Math.cos(a), 0.7 * Math.sin(a)]; });
        const seg = (x, y, a, b) => { const dx = b[0] - a[0]; const dy = b[1] - a[1]; const t = Math.max(0, Math.min(1, ((x - a[0]) * dx + (y - a[1]) * dy) / (dx * dx + dy * dy))); return Math.hypot(x - a[0] - t * dx, y - a[1] - t * dy); };
        const pc = 18; const pr = 8; const px = 1 + Math.floor((lw - pc) / 2); const py = H - 2 - pr;
        const BIT = [[0x1, 0x8], [0x2, 0x10], [0x4, 0x20], [0x40, 0x80]];
        for (let cy = 0; cy < pr; cy++) for (let cx = 0; cx < pc; cx++) {
          let bits = 0;
          for (let dy = 0; dy < 4; dy++) for (let dx = 0; dx < 2; dx++) {
            const x = (cx * 2 + dx + 0.5) / (pc * 2) * 2 - 1; const y = (cy * 4 + dy + 0.5) / (pr * 4) * 2 - 1; const r = Math.hypot(x, y);
            let d = Math.min(Math.abs(r - 0.9), Math.abs(r - 0.2));
            for (let k = 0; k < n; k++) d = Math.min(d, seg(x, y, pts[k], pts[(k + step) % n]));
            for (const q of pts) d = Math.min(d, Math.hypot(x - q[0], y - q[1]) - 0.05);
            if (d < 0.028) bits |= BIT[dy][dx];
          }
          if (bits) B.set(px + cx, py + cy, String.fromCharCode(0x2800 + bits), { f: 'fg' });
        }
      } else B.put(0, rd.y - 1, '─'.repeat(W), { f: 'rule' });
      drawReader(B, rd, S, api, { title: spaced, meta: (q) => (q.local ? 'only on this machine' : `by ${q.by}${q.srcLabel ? ', from ' + q.srcLabel : ''}`), titleF: 'fg', numF: 'fg', cmdF: 'fg', bigF: 'fg', stamp: false });
      B.put(0, H - 2, '─'.repeat(W), { f: 'rule' });
      keys(B, H - 1, { keyF: 'fg', next: 'next untried', scroll: true, scope: true });
    },

    // Zine: two inks that never quite line up, halftone made of shade characters.
    zine(B, S, api, narrow) {
      const W = B.w; const H = B.h;
      // the pink pass sits one cell out of register, but only where it would not close a letter's counter
      const ink = new Set(); big({ set: (x, y) => ink.add(x + ',' + y) }, 2, 1, 'MYSTERION', {}, 2);
      big(B, 3, 1, 'MYSTERION', { f: 'a' }, 2, (x, y) => !ink.has(x + ',' + y) && !ink.has((x + 1) + ',' + y));
      big(B, 2, 1, 'MYSTERION', { f: 'b' }, 2);   // the second ink on top
      const bx = 2 + bigW('MYSTERION', 2) + 4;
      if (W - bx > 34) { B.put(bx, 1, 'prompts worth your spare quota.', { f: 'fg', bd: 1 }); B.put(bx, 2, 'ranked by strangers. photocopy freely.', { f: 'fg' }); B.put(bx, 3, SAMPLE, { f: 'dim' }); }
      for (let x = 0; x < W; x++) { const t = x / W; B.set(x, 4, t < 0.22 ? '█' : t < 0.45 ? '▓' : t < 0.68 ? '▒' : t < 0.88 ? '░' : ' ', { f: 'a' }); }
      const lw = narrow ? W - 2 : 40;
      B.put(2, 6, ' THE CHART ', { f: 'selfg', b: 'sel', bd: 1 });
      const list = { x: 1, y: 8, w: lw, h: narrow ? 10 : 20 };
      drawList(B, list, S, api, { two: !narrow, bg: 'bg', rankF: 'a', sel: { f: 'selfg', b: 'sel' }, voteF: 'a' });
      const rd = narrow ? { x: 1, y: list.y + list.h + 1, w: W - 2, h: H - list.y - list.h - 3 } : { x: lw + 3, y: 6, w: W - lw - 5, h: H - 8 };
      drawReader(B, rd, S, api, { bg: 'paper', title: (t) => t.toUpperCase(), titleF: 'b', numF: 'a', cmdF: 'b', bigF: 'a', stamp: 'VOTED', stampF: 'a' });
      // a strip of tape: the sheet is stuck on, slightly off
      B.put(rd.x + rd.w - 9, rd.y, '▒▒▒▒▒▒', { f: 'a', b: 'paper' });
      keys(B, H - 1, { keyF: 'b' });
    },

    // Capsule machine: the crank is the next command.
    capsule(B, S, api, narrow, frame = -1) {
      const W = B.w; const H = B.h; const list = api.allRanked(); const cur = api.cur();
      const mx = 2; const mw = 30;
      B.put(mx + 1, 0, 'mysterion', { f: 'b', bd: 1 }); B.put(mx + 12, 0, SAMPLE, { f: 'dim' });
      // dome
      B.fill(mx, 1, mw, 8, { b: 'paper' }); B.box(mx, 1, mw, 8, { f: 'b', b: 'paper' }, 'round');
      const spots = [[3, 1], [9, 1], [15, 1], [21, 1], [6, 3], [12, 3], [18, 3], [24, 3], [9, 5], [16, 5], [22, 5]];
      list.forEach((p, i) => {
        const [sx, sy] = spots[i]; const out = S.tried.has(p.slug);
        const jx = frame >= 0 && !out ? ((frame + i) % 3) - 1 : 0;
        B.put(mx + 1 + sx + jx, 2 + sy, out ? '○' : '●', { f: out ? 'dim' : `k${api.catIndex(p.cat)}`, b: 'paper' });
      });
      // body
      B.fill(mx, 9, mw, 7, { b: 'a', f: 'selfg' }); B.box(mx, 9, mw, 7, { f: 'selfg', b: 'a' }, 'square');
      B.put(mx + 2, 10, ' SPARE QUOTA ▮ ', { f: 'fg', b: 'c', bd: 1 });
      B.put(mx + 22, 10, `(${frame >= 0 ? '|/─\\'[frame % 4] : '●'})`, { f: 'selfg', b: 'a', bd: 1 });
      B.put(mx + 20, 11, 'crank', { f: 'selfg', b: 'a' });
      B.fill(mx + 3, 12, 12, 3, { b: 'bg' }); B.box(mx + 3, 12, 12, 3, { f: 'selfg', b: 'a' }, 'round');
      B.fill(mx + 4, 13, 10, 1, { b: 'bg' });
      if (frame < 0 || frame > 5) B.put(mx + 8, 13, '●', { f: `k${api.catIndex(cur.cat)}`, b: 'bg', bd: 1 });
      B.put(mx + 17, 13, 'n: turn it', { f: 'selfg', b: 'a', bd: 1 });
      const left = list.length - S.tried.size;
      B.put(mx, 16, left ? `${left} of ${list.length} still inside` : 'empty. you tried them all', { f: 'dim' });
      // shelf
      B.put(mx, 18, ' ON THE SHELF ', { f: 'selfg', b: 'sel', bd: 1 });
      const shelf = { x: mx - 1, y: 20, w: narrow ? W - 2 : 40, h: 10 };
      drawList(B, shelf, S, api, { sel: { f: 'selfg', b: 'sel' }, mark: (p, sel) => ({ ch: S.tried.has(p.slug) ? '○' : '●', f: sel ? 'selfg' : `k${api.catIndex(p.cat)}` }), voteF: 'a' });
      const rd = narrow ? { x: 1, y: 31, w: W - 2, h: H - 33 } : { x: 44, y: 1, w: W - 46, h: H - 3 };
      drawReader(B, rd, S, api, { bg: 'paper', frame: 'round', frameF: `k${api.catIndex(cur.cat)}`, titleF: 'b', numF: 'a', cmdF: 'b', bigF: 'a', stamp: 'YES!', stampF: 'a' });
      B.put(rd.x + 3, rd.y, ` ● ${api.catName(cur.cat).toLowerCase()} capsule `, { f: `k${api.catIndex(cur.cat)}`, b: 'paper', bd: 1 });
      keys(B, H - 1, { keyF: 'b', next: 'turn the crank' });
    },
  };

  let timer = null;
  function draw(el, S, api) {
    clearInterval(timer);
    // size the grid to the space there is; never narrower than 62 columns
    el.style.fontSize = '14px';
    const probe = document.createElement('span'); probe.textContent = 'MMMMMMMMMM'; el.appendChild(probe);
    let cw = probe.getBoundingClientRect().width / 10; probe.remove();
    const avail = Math.min(el.parentElement.parentElement.clientWidth - 16, 1160) - 28;
    let cols = Math.floor(avail / cw);
    if (cols < 62) { const fs = Math.floor(14 * avail / (62 * cw) * 10) / 10; el.style.fontSize = fs + 'px'; cols = 62; }
    cols = Math.min(cols, 112);
    el.style.setProperty('--rh', Math.round(parseFloat(el.style.fontSize) * 1.3) + 'px');   // whole pixels, so cell backgrounds meet
    const narrow = cols < 88;
    const rows = narrow ? (S.dir === 'capsule' ? 56 : 46) : 34;
    const paint = (frame) => { const B = new Buf(cols, rows); DRAW[S.dir](B, S, api, narrow, frame); el.innerHTML = B.html(); };
    if (S.dir === 'capsule' && S.fx === 'next' && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      let f = 0; paint(0);
      timer = setInterval(() => { f++; if (f > 8) { clearInterval(timer); paint(-1); } else paint(f); }, 80);
    } else paint(-1);
  }
  return { draw };
})();
