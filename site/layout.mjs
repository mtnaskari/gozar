const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

const ICON = {
  github:
    '<svg viewBox="0 0 16 16" aria-hidden="true"><path fill="currentColor" d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0 0 16 8c0-4.42-3.58-8-8-8z"/></svg>',
  sun: '<svg viewBox="0 0 24 24" aria-hidden="true" class="i-sun"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>',
  moon: '<svg viewBox="0 0 24 24" aria-hidden="true" class="i-moon"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/></svg>',
  menu: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M4 12h16M4 17h16"/></svg>',
  arrowL: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M15 18l-6-6 6-6"/></svg>',
  arrowR: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9 6l6 6-6 6"/></svg>',
  edit: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/></svg>',
  gate: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 21V11a7 7 0 0 1 14 0v10"/><path d="M3 21h18"/></svg>',
};

// Applied before paint so the page never flashes the wrong theme.
const THEME_BOOT = `<script>try{var t=localStorage.getItem("gozar-theme");if(t)document.documentElement.dataset.theme=t}catch(e){}</script>`;

const href = (base, slug) => (slug === "index" ? `${base}./` : `${base}${slug}.html`);

function head({ site, title, description, path, base }) {
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)}</title>
<meta name="description" content="${esc(description)}">
<link rel="canonical" href="${site.url}${path}">
<meta property="og:type" content="website">
<meta property="og:site_name" content="${site.name}">
<meta property="og:title" content="${esc(title)}">
<meta property="og:description" content="${esc(description)}">
<meta property="og:url" content="${site.url}${path}">
<meta property="og:image" content="${site.url}assets/banner-light.png">
<meta name="twitter:card" content="summary_large_image">
<meta name="theme-color" content="#f6f4f0" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#131211" media="(prefers-color-scheme: dark)">
<link rel="icon" href="${base}favicon.svg" type="image/svg+xml">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700;800&family=JetBrains+Mono:wght@400;500&family=Vazirmatn:wght@400;600&display=swap">
<link rel="stylesheet" href="${base}assets/style.css">
${THEME_BOOT}
</head>`;
}

function topbar({ site, base, withMenu }) {
  return `<header class="topbar">
  <div class="topbar-inner">
    ${withMenu ? `<button class="icon-btn menu-btn" type="button" aria-label="Open navigation" aria-expanded="false" aria-controls="sidebar">${ICON.menu}</button>` : ""}
    <a class="brand" href="${base}./">
      <img class="logo-light" src="${base}assets/logo.svg" alt="" width="28" height="28">
      <img class="logo-dark" src="${base}assets/logo-white.svg" alt="" width="28" height="28">
      <span>gozar</span>
    </a>
    <span class="version">v${site.version}</span>
    <nav class="top-links" aria-label="Main">
      <a href="${base}getting-started.html">Get started</a>
      <a href="${base}usage.html">Use it</a>
      <a href="${base}cli-reference.html">Commands</a>
    </nav>
    <div class="top-actions">
      <a class="icon-btn" href="${site.repo}" aria-label="gozar on GitHub">${ICON.github}</a>
      <button class="icon-btn theme-btn" type="button" aria-label="Switch colour theme">${ICON.sun}${ICON.moon}</button>
    </div>
  </div>
</header>`;
}

function sidebar({ nav, slug, base }) {
  return `<aside class="sidebar" id="sidebar">
  <nav aria-label="Documentation">
${nav
  .map(
    (g) => `    <div class="nav-group">
      <p class="nav-title">${esc(g.group)}</p>
      <ul>
${g.items.map(([s, label]) => `        <li><a href="${href(base, s)}"${s === slug ? ' aria-current="page"' : ""}>${esc(label)}</a></li>`).join("\n")}
      </ul>
    </div>`,
  )
  .join("\n")}
  </nav>
</aside>`;
}

function footer({ site }) {
  return `<footer class="site-footer">
  <p>gozar is open source under the <a href="${site.repo}/blob/main/LICENSE">Apache-2.0 license</a>. Copyright 2026 Matin Askari.</p>
  <p><a href="${site.repo}">GitHub</a> · <a href="${site.repo}/releases">Releases</a> · <a href="${site.repo}/issues">Issues</a> · <a href="${site.repo}/blob/main/SECURITY.md">Security</a></p>
  <p class="made-by">Made with <svg class="heart" viewBox="0 0 16 16" role="img" aria-label="love"><path d="M8 14.2 1.9 8.4A3.7 3.7 0 0 1 7.2 3.2L8 4l.8-.8a3.7 3.7 0 0 1 5.3 5.2Z"/></svg> by <a href="https://www.askari.pro" rel="author">Matin Askari</a></p>
</footer>`;
}

export function layout({ site, nav, slug, page, prev, next, absolute = false }) {
  const depth = slug.split("/").length - 1;
  const base = absolute ? "/gozar/" : "../".repeat(depth);
  const path = slug === "404" ? "404.html" : `${slug}.html`;
  const title = page.metaTitle ?? `${page.title} · ${site.name}`;
  const toc = page.headings.filter((h) => h.depth === 2 || h.depth === 3);
  return `${head({ site, title, description: page.description, path, base })}
<body>
<a class="skip" href="#content">Skip to content</a>
${topbar({ site, base, withMenu: true })}
<div class="shell">
${sidebar({ nav, slug, base })}
<div class="scrim" hidden></div>
<main id="content" class="main">
  <article class="prose">
${page.html}
  </article>
  ${
    prev || next
      ? `<nav class="pager" aria-label="Previous and next pages">
    ${prev ? `<a class="pager-prev" href="${prev.href}"><span>${ICON.arrowL}Previous</span><strong>${esc(prev.label)}</strong></a>` : "<span></span>"}
    ${next ? `<a class="pager-next" href="${next.href}"><span>Next${ICON.arrowR}</span><strong>${esc(next.label)}</strong></a>` : "<span></span>"}
  </nav>`
      : ""
  }
  ${slug === "404" ? "" : `<p class="edit"><a href="${site.repo}/edit/main/docs/${slug}.md">${ICON.edit}Edit this page on GitHub</a></p>`}
  ${footer({ site })}
</main>
${
  toc.length > 1
    ? `<aside class="toc" aria-label="On this page">
  <p class="toc-title">On this page</p>
  <ul>
${toc.map((h) => `    <li class="toc-${h.depth}"><a href="#${h.id}">${esc(h.text)}</a></li>`).join("\n")}
  </ul>
</aside>`
    : ""
}
</div>
<script src="${base}assets/app.js" defer></script>
</body>
</html>
`;
}

const FEATURES = [
  ["One URL change", "Each proxy has a base URL, on your domain or the panel's. Any SDK that lets you set a base URL works, with no extra library.", '<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>'],
  ["Private by default", "Every request needs an access key. Without one, gozar answers 404 as if nothing were there.", '<rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>'],
  ["Encrypted at rest", "Everything gozar stores is sealed with a master key that stays root's. Keys and passwords are kept only as hashes. Paths and bodies are never logged.", '<path d="M12 3 4 6v6c0 4.5 3.4 8.3 8 9 4.6-.7 8-4.5 8-9V6z"/><path d="m9 12 2 2 4-4"/>'],
  ["Streams and sockets", "AI chat streams, server-sent events, WebSockets, large uploads and redirects all pass through.", '<path d="M3 12h4l3-8 4 16 3-8h4"/>'],
  ["Domains from the panel", "Give the panel and each proxy a domain in three checked steps, with Let’s Encrypt certificates renewed on their own.", '<path d="M12 2 3 7v10l9 5 9-5V7z"/><path d="m3 7 9 5 9-5M12 12v10"/>'],
  ["Keys and people", "Many keys per proxy, each with its own counter and revoke button. Invite people with access to only the proxies they need.", '<circle cx="8" cy="15" r="4"/><path d="m11 12 9-9M17 6l3 3M15 8l2 2"/>'],
];

export function home({ site, nav, descriptions }) {
  return `${head({ site, title: "gozar: your own gateway to the APIs your code can't reach", description: site.tagline, path: "", base: "" })}
<body class="home">
<a class="skip" href="#content">Skip to content</a>
${topbar({ site, base: "", withMenu: false })}
<main id="content">
  <section class="hero">
    <div class="hero-text">
      <p class="eyebrow"><span class="spark" aria-hidden="true">✦</span> <span lang="fa">گذر</span> (gozar): a way through</p>
      <h1>The APIs you need, through <em>your own server.</em></h1>
      <p class="lead">gozar is a small reverse proxy you run on a server abroad. Your code keeps calling Telegram, GitHub or any HTTP API as before. Only the base URL changes. No VPN, and no stranger in the middle.</p>
      <div class="cta">
        <a class="btn btn-primary" href="getting-started.html">Get started</a>
        <a class="btn btn-ghost" href="${site.repo}">${ICON.github}View on GitHub</a>
      </div>
    </div>
    <div class="hero-demo" aria-hidden="true">
      <div class="window">
        <div class="window-bar"><i></i><i></i><i></i><span>Terminal</span></div>
        <pre><code><span class="t-dim">$</span> curl -fsSL <span class="t-str">…/gozar/main/install.sh</span> | sudo bash
<span class="t-dim">==></span> Checksum verified
<span class="t-dim">==></span> gozar is running

Open the panel:  <span class="t-str">https://203.0.113.5/</span>
Setup code:      <span class="t-tag">7K3M-QX9P-2WRT-HV4C</span></code></pre>
      </div>
      <div class="chat route-card">
        <div class="chat-head">${ICON.gate} bot.py</div>
        <div class="route">
          <span class="from">https://api.telegram.org/bot…</span>
          <span class="to">https://tg.example.com/gz_…/bot…</span>
        </div>
        <div class="chat-buttons"><span>no VPN</span><span>no library</span></div>
      </div>
    </div>
  </section>

  <aside class="notice" role="note">
    <strong>Your server, your keys.</strong> gozar runs on a server you control, so your bot tokens and API keys never pass through a third party. Read the <a href="security.html">security model</a> for what it protects and what it doesn't.
  </aside>

  <section class="flow" aria-label="How it works">
    <div class="flow-step"><span class="num">1</span><h3>Install</h3><p>One command on a server outside the filtered network. It prints the panel’s address and a setup code. Docker works too.</p></div>
    <div class="flow-arrow" aria-hidden="true"></div>
    <div class="flow-step"><span class="num">2</span><h3>Set it up in the panel</h3><p>In English or Persian: add a proxy, make a key, and give it a domain with free HTTPS.</p></div>
    <div class="flow-arrow" aria-hidden="true"></div>
    <div class="flow-step"><span class="num">3</span><h3>Change one URL</h3><p>Swap the base URL in your code for the one the panel shows. Done.</p></div>
  </section>

  <section class="features" aria-label="What it does">
${FEATURES.map(([t, d, icon]) => `    <div class="feature"><svg viewBox="0 0 24 24" aria-hidden="true">${icon}</svg><h3>${esc(t)}</h3><p>${esc(d)}</p></div>`).join("\n")}
  </section>

  <section class="doc-map" aria-labelledby="docs-title">
    <h2 id="docs-title">Documentation</h2>
    <div class="doc-grid">
${nav
  .map(
    (g) => `      <div class="doc-card">
        <h3>${esc(g.group)}</h3>
        <p class="doc-card-intro">${esc(g.intro ?? "")}</p>
        <ul>
${g.items
  .filter(([s]) => s !== "index")
  .map(([s, label]) => `          <li><a href="${s}.html"><strong>${esc(label)}</strong><span>${esc(descriptions[s] ?? "")}</span></a></li>`)
  .join("\n")}
        </ul>
      </div>`,
  )
  .join("\n")}
    </div>
  </section>
  ${footer({ site })}
</main>
<script src="assets/app.js" defer></script>
</body>
</html>
`;
}
