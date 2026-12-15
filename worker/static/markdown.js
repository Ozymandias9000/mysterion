// Markdown to HTML for text read from sources we do not control. One module for every place a
// page is drawn: the static build (scripts/build.mjs), the Worker (src/follow.ts) and the local
// page the CLI serves (local.js, where "marked" comes from an import map).
// Untrusted input rules: raw HTML is shown as text, never inserted; links are kept only when
// they are absolute http(s) and open with rel="nofollow noopener ugc"; images become links, so
// a page never loads a third party's image.
import { Marked } from "marked";

/** @param {string} s */
export const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);

/** @param {string} u */
const httpURL = (u) => {
  try {
    const p = new URL(u);
    return p.protocol === "https:" || p.protocol === "http:";
  } catch {
    return false;
  }
};

const md = new Marked({ gfm: true, async: false });
md.use({
  renderer: {
    html: ({ text }) => esc(text),
    link({ href, title, tokens }) {
      const inner = this.parser.parseInline(tokens);
      if (!httpURL(href)) return inner;
      return `<a href="${esc(href)}"${title ? ` title="${esc(title)}"` : ""} rel="nofollow noopener ugc">${inner}</a>`;
    },
    image: ({ href, text }) => (httpURL(href) ? `<a href="${esc(href)}" rel="nofollow noopener ugc">${esc(text || href)}</a>` : esc(text || "")),
  },
});

/** @param {string} s */
const words = (s) => s.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");

/**
 * readingBody drops the file's own first heading when it only repeats the title, the same rule
 * as library.Entry.ReadingBody in Go.
 * @param {string} title @param {string} body
 */
export function readingBody(title, body) {
  const b = body.replace(/^\n+/, "");
  const nl = b.indexOf("\n");
  const first = nl < 0 ? b : b.slice(0, nl);
  if (first.startsWith("# ") && words(first.slice(2)) !== "" && words(first.slice(2)) === words(title)) {
    return nl < 0 ? "" : b.slice(nl + 1).replace(/^\n+/, "");
  }
  return b;
}

/** @param {string} title @param {string} body @returns {string} */
export function renderMarkdown(title, body) {
  return /** @type {string} */ (md.parse(readingBody(title, body)));
}
