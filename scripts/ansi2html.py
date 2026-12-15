#!/usr/bin/env python3
"""Turn a `tmux capture-pane -e -p` dump (ANSI SGR colours) into a standalone HTML page,
so a terminal capture can be screenshotted. Usage: ansi2html.py BG FG < dump > page.html"""
import html, re, sys

bg, fg = sys.argv[1], sys.argv[2]
SGR = re.compile(r"\x1b\[([0-9;:]*)m")
BASIC = ["#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5"]


def c256(n):
    if n < 8:
        return BASIC[n]
    if n < 16:
        return BASIC[n - 8]
    if n < 232:
        n -= 16
        return "#%02x%02x%02x" % tuple(0 if v == 0 else 55 + v * 40 for v in (n // 36, n // 6 % 6, n % 6))
    v = 8 + (n - 232) * 10
    return "#%02x%02x%02x" % (v, v, v)


def page(lines):
    out = []
    for line in lines:
        st = {"fg": None, "bg": None, "b": False, "i": False, "u": False, "rev": False, "faint": False}
        pos, row = 0, []
        for m in list(SGR.finditer(line)) + [None]:
            end = m.start() if m else len(line)
            text = line[pos:end]
            if text:
                f, b = st["fg"], st["bg"]
                if st["rev"]:
                    f, b = (b or bg), (f or fg)
                css = []
                if f:
                    css.append("color:" + f)
                if b:
                    css.append("background:" + b)
                if st["b"]:
                    css.append("font-weight:700")
                if st["i"]:
                    css.append("font-style:italic")
                if st["u"]:
                    css.append("text-decoration:underline")
                if st["faint"]:
                    css.append("opacity:.6")
                row.append(f'<span style="{";".join(css)}">{html.escape(text)}</span>' if css else html.escape(text))
            if not m:
                break
            pos = m.end()
            ps = [int(x) if x else 0 for x in re.split("[;:]", m.group(1) or "0")]
            i = 0
            while i < len(ps):
                p = ps[i]
                if p == 0:
                    st.update(fg=None, bg=None, b=False, i=False, u=False, rev=False, faint=False)
                elif p == 1:
                    st["b"] = True
                elif p == 2:
                    st["faint"] = True
                elif p == 3:
                    st["i"] = True
                elif p == 4:
                    st["u"] = True
                elif p == 7:
                    st["rev"] = True
                elif p == 22:
                    st["b"] = st["faint"] = False
                elif p == 23:
                    st["i"] = False
                elif p == 24:
                    st["u"] = False
                elif p == 27:
                    st["rev"] = False
                elif 30 <= p <= 37:
                    st["fg"] = BASIC[p - 30]
                elif 40 <= p <= 47:
                    st["bg"] = BASIC[p - 40]
                elif p in (38, 48) and i + 1 < len(ps):
                    key = "fg" if p == 38 else "bg"
                    if ps[i + 1] == 2 and i + 4 < len(ps):
                        st[key] = "#%02x%02x%02x" % tuple(ps[i + 2 : i + 5])
                        i += 4
                    elif ps[i + 1] == 5 and i + 2 < len(ps):
                        st[key] = c256(ps[i + 2])
                        i += 2
                elif p == 39:
                    st["fg"] = None
                elif p == 49:
                    st["bg"] = None
                i += 1
        out.append("".join(row))
    return out


lines = sys.stdin.read().split("\n")
body = "\n".join(page(lines))
print(f"""<!doctype html><meta charset="utf-8"><style>
@font-face{{font-family:JBM;src:url(jbm.woff2)}}
body{{margin:0;background:{bg};color:{fg}}}
pre{{margin:0;padding:14px 16px;font:15px/1.3 JBM,"JetBrains Mono",monospace;white-space:pre}}
</style><pre>{body}</pre>""")
