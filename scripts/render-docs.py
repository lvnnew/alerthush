#!/usr/bin/env python3
"""Render docs/*.md into self-contained site/docs/*.html (stdlib only)."""
from __future__ import annotations

import html
import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs"
OUT = ROOT / "site" / "docs"

SKIP = {"demo.tape"}

SHELL_CSS = """
:root{--bg:#0b1117;--card:#151f2b;--border:#243044;--text:#e8eef4;--muted:#8b9cb3;--accent:#f59e0b}
@media (prefers-color-scheme: light){:root{--bg:#f4f6f9;--card:#fff;--border:#d8e0ea;--text:#0f172a;--muted:#64748b;--accent:#b45309}}
*{box-sizing:border-box}body{margin:0;font-family:ui-sans-serif,system-ui,-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;background:var(--bg);color:var(--text);line-height:1.6}
.wrap{width:min(820px,calc(100% - 2rem));margin:2rem auto 4rem}
a{color:var(--accent)}nav a{color:var(--muted);text-decoration:none;margin-right:1rem;font-size:.9rem}
h1,h2,h3{letter-spacing:-.02em}code,pre{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:.9em}
code{background:var(--card);border:1px solid var(--border);border-radius:6px;padding:.1em .35em}
pre{background:#0a0f14;color:#e2e8f0;border:1px solid #1e293b;border-radius:12px;padding:1rem;overflow:auto}
pre code{background:none;border:0;padding:0;color:inherit}
table{width:100%;border-collapse:collapse;background:var(--card);border:1px solid var(--border);border-radius:12px;overflow:hidden}
th,td{padding:.7rem .85rem;border-bottom:1px solid var(--border);text-align:left;font-size:.92rem}
th{color:var(--muted);font-size:.75rem;text-transform:uppercase;letter-spacing:.06em}
blockquote{border-left:3px solid var(--accent);margin:1rem 0;padding:.2rem 0 .2rem 1rem;color:var(--muted)}
ul,ol{padding-left:1.25rem}
"""


TITLES = {
    "auth": "Authentication",
    "ci-gating": "CI gating",
    "configuration": "Configuration",
    "faq": "FAQ",
    "findings": "Findings",
    "report": "HTML report",
    "roadmap": "Roadmap",
}


def rewrite_href(href: str) -> str:
    if href.startswith(("http://", "https://", "#", "mailto:")):
        return href
    path, frag = (href.split("#", 1) + [""])[:2]
    suffix = f"#{frag}" if frag else ""
    if path.endswith(".md"):
        path = path[:-3] + ".html"
    return path + suffix


def inline(s: str) -> str:
    s = html.escape(s)
    s = re.sub(r"`([^`]+)`", r"<code>\1</code>", s)
    s = re.sub(r"\*\*([^*]+)\*\*", r"<strong>\1</strong>", s)

    def link(m: re.Match[str]) -> str:
        return f'<a href="{rewrite_href(m.group(2))}">{m.group(1)}</a>'

    s = re.sub(r"\[([^\]]+)\]\(([^)]+)\)", link, s)
    return s


def md_to_html(src: str) -> str:
    lines = src.splitlines()
    out: list[str] = []
    i = 0
    in_code = False
    code_buf: list[str] = []
    in_ul = False
    in_table = False

    def close_lists():
        nonlocal in_ul, in_table
        if in_ul:
            out.append("</ul>")
            in_ul = False
        if in_table:
            out.append("</tbody></table>")
            in_table = False

    while i < len(lines):
        line = lines[i]
        if line.startswith("```"):
            close_lists()
            if not in_code:
                in_code = True
                code_buf = []
            else:
                out.append("<pre><code>" + html.escape("\n".join(code_buf)) + "</code></pre>")
                in_code = False
            i += 1
            continue
        if in_code:
            code_buf.append(line)
            i += 1
            continue
        if not line.strip():
            close_lists()
            i += 1
            continue
        if "|" in line and line.strip().startswith("|"):
            cells = [c.strip() for c in line.strip().strip("|").split("|")]
            if all(set(c) <= set("-: ") and c for c in cells):
                i += 1
                continue
            if not in_table:
                close_lists()
                out.append("<table><thead><tr>" + "".join(f"<th>{inline(c)}</th>" for c in cells) + "</tr></thead><tbody>")
                in_table = True
                i += 1
                # peek separator
                if i < len(lines) and set(lines[i].replace("|", "").replace("-", "").replace(":", "").replace(" ", "")) == set():
                    i += 1
                continue
            out.append("<tr>" + "".join(f"<td>{inline(c)}</td>" for c in cells) + "</tr>")
            i += 1
            continue
        if line.startswith("# "):
            close_lists()
            out.append(f"<h1>{inline(line[2:])}</h1>")
        elif line.startswith("## "):
            close_lists()
            out.append(f"<h2>{inline(line[3:])}</h2>")
        elif line.startswith("### "):
            close_lists()
            out.append(f"<h3>{inline(line[4:])}</h3>")
        elif line.startswith("> "):
            close_lists()
            out.append(f"<blockquote><p>{inline(line[2:])}</p></blockquote>")
        elif line.startswith("- ") or line.startswith("* "):
            if not in_ul:
                close_lists()
                out.append("<ul>")
                in_ul = True
            out.append(f"<li>{inline(line[2:])}</li>")
        else:
            close_lists()
            out.append(f"<p>{inline(line)}</p>")
        i += 1
    close_lists()
    return "\n".join(out)


def page(title: str, body: str, nav: str) -> str:
    return f"""<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{html.escape(title)} · alerthush</title>
<meta name="description" content="{html.escape(title)} — alerthush docs">
<link rel="icon" href="../brand/favicon.svg" type="image/svg+xml">
<style>{SHELL_CSS}</style>
</head>
<body>
<div class="wrap">
<nav>{nav}<a href="../">← Site</a></nav>
{body}
</div>
</body>
</html>
"""


def main() -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    files = sorted(p for p in DOCS.glob("*.md") if p.name not in SKIP)
    links = []
    for p in files:
        title = TITLES.get(p.stem, p.stem.replace("-", " ").title())
        links.append(f'<li><a href="{p.stem}.html">{html.escape(title)}</a></li>')
    index_nav = ""
    index_body = "<h1>Docs</h1><ul>" + "".join(links) + "</ul>"
    (OUT / "index.html").write_text(page("Docs", index_body, index_nav), encoding="utf-8")
    for p in files:
        title = TITLES.get(p.stem, p.stem.replace("-", " ").title())
        body = md_to_html(p.read_text(encoding="utf-8"))
        nav = '<a href="./">Docs</a>'
        (OUT / f"{p.stem}.html").write_text(page(title, body, nav), encoding="utf-8")
        print("wrote", p.stem + ".html")


if __name__ == "__main__":
    main()
