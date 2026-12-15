// A small markdown reader for the mockup: enough for skill files (front matter, headings, lists,
// quotes, code, links). The text is untrusted, so every character is escaped before it is marked up.
(() => {
  const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const MARK = /^(\s*)([-*+]|\d+[.)])\s+/;
  const startsBlock = (l) => /^(#{1,6}\s|```|>|\s*([-*+]|\d+[.)])\s+|(-{3,}|\*{3,})\s*$)/.test(l);

  function frontMatter(text) {
    const m = /^---\r?\n([\s\S]*?)\r?\n---\r?\n?/.exec(text);
    if (!m) return { meta: {}, rest: text };
    const meta = {}; let key = null;
    for (const line of m[1].split(/\r?\n/)) {
      const kv = /^([A-Za-z_-]+):\s*(.*)$/.exec(line);
      if (kv) { key = kv[1]; meta[key] = /^[>|][+-]?$/.test(kv[2]) ? '' : kv[2].replace(/^["']|["']$/g, ''); }
      else if (key && /^\s+\S/.test(line)) meta[key] = (meta[key] + ' ' + line.trim()).trim();
    }
    return { meta, rest: text.slice(m[0].length) };
  }

  function blocks(lines) {
    const out = []; let i = 0;
    while (i < lines.length) {
      const l = lines[i];
      if (!l.trim()) { i++; continue; }
      if (/^```/.test(l)) {
        const code = []; i++;
        while (i < lines.length && !/^```/.test(lines[i])) code.push(lines[i++]);
        i++; out.push({ t: 'code', text: code.join('\n') }); continue;
      }
      const h = /^(#{1,6})\s+(.*?)\s*#*$/.exec(l);
      if (h) { out.push({ t: 'h', n: h[1].length, text: h[2] }); i++; continue; }
      if (/^(-{3,}|\*{3,})\s*$/.test(l)) { out.push({ t: 'hr' }); i++; continue; }
      if (/^>/.test(l)) {
        const q = [];
        while (i < lines.length && /^>/.test(lines[i])) q.push(lines[i++].replace(/^> ?/, ''));
        out.push({ t: 'quote', kids: blocks(q) }); continue;
      }
      const m = MARK.exec(l);
      if (m && !m[1]) {
        const ordered = /\d/.test(m[2]); const items = [];
        while (i < lines.length) {
          const mm = MARK.exec(lines[i]);
          if (!mm || mm[1] || /\d/.test(mm[2]) !== ordered) break;
          const off = mm[0].length; const body = [lines[i].slice(off)]; i++;
          while (i < lines.length) {
            const n = lines[i];
            if (!n.trim()) {                                   // a blank line stays in the item only if indented text follows
              let j = i; while (j < lines.length && !lines[j].trim()) j++;
              if (j < lines.length && /^\s+/.test(lines[j])) { body.push(''); i++; continue; }
              break;
            }
            if (/^\s/.test(n)) { body.push(n.replace(new RegExp(`^\\s{1,${off}}`), '')); i++; continue; }
            if (startsBlock(n)) break;
            body.push(n); i++;                                 // a lazy continuation line
          }
          items.push(blocks(body));
        }
        out.push({ t: 'list', ordered, items }); continue;
      }
      const para = [l]; i++;
      while (i < lines.length && lines[i].trim() && !startsBlock(lines[i])) para.push(lines[i++]);
      out.push({ t: 'p', text: para.map((s) => s.trim()).join(' ') });
    }
    return out;
  }

  function inline(text) {
    return String(text).split(/(`[^`]+`)/).map((seg) => {
      if (/^`[^`]+`$/.test(seg)) return `<code>${esc(seg.slice(1, -1))}</code>`;
      return esc(seg)
        .replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (all, label, url) => (/^https?:\/\//.test(url) ? `<a href="${url}" target="_blank" rel="noopener noreferrer">${label}</a>` : label))
        .replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
        .replace(/(^|[\s(])\*([^*\s][^*]*)\*/g, '$1<em>$2</em>');
    }).join('');
  }
  const plain = (text) => String(text).replace(/`([^`]+)`/g, '$1').replace(/\[([^\]]+)\]\([^)\s]+\)/g, '$1').replace(/\*\*([^*]+)\*\*/g, '$1');

  function html(bs) {
    return bs.map((b) => {
      if (b.t === 'h') { const n = Math.min(b.n + 1, 4); return `<h${n}>${inline(b.text)}</h${n}>`; }
      if (b.t === 'p') return `<p>${inline(b.text)}</p>`;
      if (b.t === 'code') return `<pre><code>${esc(b.text)}</code></pre>`;
      if (b.t === 'hr') return '<hr>';
      if (b.t === 'quote') return `<blockquote>${html(b.kids)}</blockquote>`;
      const tag = b.ordered ? 'ol' : 'ul';
      return `<${tag}>${b.items.map((it) => `<li>${it.length === 1 && it[0].t === 'p' ? inline(it[0].text) : html(it)}</li>`).join('')}</${tag}>`;
    }).join('');
  }

  function parse(text) {
    const { meta, rest } = frontMatter(String(text).replace(/\r\n/g, '\n'));
    const bs = blocks(rest.split('\n'));
    const words = (rest.match(/\S+/g) || []).length;
    return { meta, blocks: bs, words };
  }
  window.MD = { parse, html, plain, esc };
})();
