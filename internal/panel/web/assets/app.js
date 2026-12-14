// gozar panel. Plain modules, no build step and no third-party code. Every
// piece of data goes into the page with textContent, never as HTML.
import { text, serverFa } from "./i18n.js";

// ---------- language ----------

let lang = localStorage.getItem("gozar-lang") || ((navigator.language || "").startsWith("fa") ? "fa" : "en");
if (!text[lang]) lang = "en";

function t(key, vars = {}) {
  let s = text[lang][key] ?? text.en[key] ?? key;
  for (const [k, v] of Object.entries(vars)) s = s.replaceAll("{" + k + "}", String(v));
  return s;
}

function applyLang() {
  document.documentElement.lang = lang;
  document.documentElement.dir = t("dir");
  document.title = t("appName");
}

function setLang(l) {
  lang = l;
  localStorage.setItem("gozar-lang", l);
  applyLang();
  render();
}

const num = (n) => new Intl.NumberFormat(lang === "fa" ? "fa-IR" : "en-US").format(n || 0);
const pct = (n) => new Intl.NumberFormat(lang === "fa" ? "fa-IR" : "en-US", { style: "percent", maximumFractionDigits: 1 }).format(n);

function date(s, withTime = true) {
  if (!s || s.startsWith("0001")) return t("never");
  const opts = withTime ? { dateStyle: "medium", timeStyle: "short" } : { dateStyle: "medium" };
  return new Intl.DateTimeFormat(lang === "fa" ? "fa-IR" : "en-US", opts).format(new Date(s));
}

function ago(s) {
  if (!s || s.startsWith("0001")) return t("never");
  const sec = Math.round((new Date(s).getTime() - Date.now()) / 1000);
  const rtf = new Intl.RelativeTimeFormat(lang === "fa" ? "fa-IR" : "en-US", { numeric: "auto" });
  const abs = Math.abs(sec);
  if (abs < 60) return t("now");
  if (abs < 3600) return rtf.format(Math.round(sec / 60), "minute");
  if (abs < 86400) return rtf.format(Math.round(sec / 3600), "hour");
  if (abs < 86400 * 30) return rtf.format(Math.round(sec / 86400), "day");
  return date(s, false);
}

function serverText(s) {
  if (lang !== "fa" || !s) return s || "";
  if (serverFa[s]) return serverFa[s];
  for (const [en, fa] of Object.entries(serverFa)) if (s.startsWith(en)) return fa + s.slice(en.length);
  return s;
}

// ---------- DOM ----------

// h builds an element. Children may be strings, nodes, arrays or null.
function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "class") el.className = v;
    else if (k === "value") el.value = v;
    else if (k === "checked") el.checked = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  add(el, children);
  return el;
}

function add(el, children) {
  for (const c of children.flat(Infinity)) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
}

const SVG = "http://www.w3.org/2000/svg";
function s(tag, attrs, ...children) {
  const el = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
  for (const c of children) el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  return el;
}

const icons = {
  more: "M6 10a2 2 0 1 0 0 4 2 2 0 0 0 0-4zm6 0a2 2 0 1 0 0 4 2 2 0 0 0 0-4zm6 0a2 2 0 1 0 0 4 2 2 0 0 0 0-4z",
  dashboard: "M3 13h8V3H3zm0 8h8v-6H3zm10 0h8V11h-8zm0-18v6h8V3z",
  proxies: "M12 2a10 10 0 100 20 10 10 0 000-20zm6.9 6h-3a15.7 15.7 0 00-1.4-3.6A8 8 0 0118.9 8zM12 4c.8 1.2 1.5 2.5 1.9 4h-3.8c.4-1.5 1.1-2.8 1.9-4zM4.3 14a8.2 8.2 0 010-4h3.4a16.5 16.5 0 000 4zm.8 2h3a15.7 15.7 0 001.4 3.6A8 8 0 015.1 16zm3-8h-3a8 8 0 014.3-3.6A15.7 15.7 0 008.1 8zM12 20c-.8-1.2-1.5-2.5-1.9-4h3.8c-.4 1.5-1.1 2.8-1.9 4zm2.3-6H9.7a14.7 14.7 0 010-4h4.6a14.7 14.7 0 010 4zm.3 5.6c.6-1.1 1.1-2.3 1.4-3.6h3a8 8 0 01-4.4 3.6zm1.7-5.6a16.5 16.5 0 000-4h3.4a8.2 8.2 0 010 4z",
  users: "M16 11a3 3 0 100-6 3 3 0 000 6zm-8 0a3 3 0 100-6 3 3 0 000 6zm0 2c-2.3 0-7 1.2-7 3.5V19h14v-2.5C15 14.2 10.3 13 8 13zm8 0h-1c1.2.8 2 2 2 3.5V19h6v-2.5c0-2.3-4.7-3.5-7-3.5z",
  settings: "M12 2C8 2 5 5 5 9c0 5 7 13 7 13s7-8 7-13c0-4-3-7-7-7zm0 9.5a2.5 2.5 0 110-5 2.5 2.5 0 010 5z",
  activity: "M13 3a9 9 0 00-9 9H1l4 4 4-4H6a7 7 0 112 4.9l-1.4 1.4A9 9 0 1013 3zm-1 5v5l4.3 2.5.7-1.2-3.5-2.1V8z",
  account: "M12 12a4 4 0 100-8 4 4 0 000 8zm0 2c-2.7 0-8 1.3-8 4v2h16v-2c0-2.7-5.3-4-8-4z",
  key: "M7 14a2 2 0 110-4 2 2 0 010 4zm5.6-4A6 6 0 101 12a6 6 0 0011.6 2H17v4h4v-4h2v-4z",
  plus: "M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6z",
  check: "M9 16.2L4.8 12l-1.4 1.4L9 19 21 7l-1.4-1.4z",
  cross: "M19 6.4L17.6 5 12 10.6 6.4 5 5 6.4 10.6 12 5 17.6 6.4 19 12 13.4 17.6 19 19 17.6 13.4 12z",
  wait: "M12 4V1L8 5l4 4V6a6 6 0 11-6 6H4a8 8 0 108-8z",
  copy: "M16 1H4a2 2 0 00-2 2v14h2V3h12zm3 4H8a2 2 0 00-2 2v14a2 2 0 002 2h11a2 2 0 002-2V7a2 2 0 00-2-2zm0 16H8V7h11z",
  globe: "M12 2a10 10 0 100 20 10 10 0 000-20zm-1 17.9A8 8 0 014 12c0-.6.1-1.2.2-1.8L9 15v1a2 2 0 002 2zm6.9-2.5A2 2 0 0016 16h-1v-3a1 1 0 00-1-1H8v-2h2a1 1 0 001-1V7h2a2 2 0 002-2v-.4a8 8 0 012.9 12.8z",
  lang: "M12.9 15.1l-2.5-2.5v-.1A17.4 17.4 0 0014.1 6H17V4h-7V2H8v2H1v2h11.2A15.7 15.7 0 019 11.4 15.7 15.7 0 016.7 8h-2a17.5 17.5 0 003 4.5L2.6 17.6 4 19l5-5 3.1 3.1zM18.5 10h-2L12 22h2l1.1-3h4.8l1.1 3h2zm-2.6 7l1.6-4.3 1.6 4.3z",
  logout: "M10.1 15.6L11.5 17l5-5-5-5-1.4 1.4 2.6 2.6H3v2h9.7zM19 3H5a2 2 0 00-2 2v4h2V5h14v14H5v-4H3v4a2 2 0 002 2h14a2 2 0 002-2V5a2 2 0 00-2-2z",
  warn: "M1 21h22L12 2zm12-3h-2v-2h2zm0-4h-2v-4h2z",
  tunnel: "M12 3a9 9 0 00-9 9v9h4v-9a5 5 0 0110 0v9h4v-9a9 9 0 00-9-9zm-1 11h2v7h-2z",
  up: "M12 7.6l-7 7 1.6 1.6 5.4-5.4 5.4 5.4 1.6-1.6z",
  down: "M12 16.4l7-7-1.6-1.6-5.4 5.4-5.4-5.4L5 9.4z",
};

function icon(name, cls = "icon") {
  return s("svg", { class: cls, viewBox: "0 0 24 24", "aria-hidden": "true" }, s("path", { d: icons[name] }));
}

// ---------- API ----------

class APIError extends Error {
  constructor(status, body) {
    const e = (body && body.error) || {};
    super(e.message || "error");
    this.status = status;
    this.code = e.code || (status === 0 ? "network" : "unknown");
    this.retry = e.retry;
    this.serverMessage = e.message;
  }
  get text() {
    const key = "err." + this.code;
    if (this.code === "rate_limited") return t(key, { n: num(this.retry || 1) });
    if (text.en[key]) {
      // Validation messages from the server are more precise in English.
      if (lang === "en" && this.serverMessage && ["weak_password"].includes(this.code)) return this.serverMessage;
      return t(key);
    }
    return serverText(this.serverMessage) || t("err.unknown");
  }
}

async function api(method, path, body) {
  let resp;
  try {
    resp = await fetch("/api" + path, {
      method,
      headers: body === undefined ? { "X-Gozar": "1" } : { "X-Gozar": "1", "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: "same-origin",
      cache: "no-store",
    });
  } catch {
    throw new APIError(0, null);
  }
  let data = null;
  try {
    data = await resp.json();
  } catch {
    /* empty body */
  }
  if (!resp.ok) {
    const err = new APIError(resp.status, data);
    if (err.code === "signed_out" && state.me) {
      state.me = null;
      go("#/");
    }
    throw err;
  }
  return data;
}

// ---------- state and routing ----------

const state = { status: null, me: null };
const root = document.getElementById("app");

function go(hash) {
  if (location.hash === hash) render();
  else location.hash = hash;
}

window.addEventListener("hashchange", () => render());

let renderSeq = 0;

async function render() {
  const seq = ++renderSeq;
  const hash = location.hash || "#/";
  const parts = hash.slice(2).split("/").map(decodeURIComponent);
  try {
    if (!state.status) state.status = await api("GET", "/status");
    if (parts[0] === "invite" && parts[1]) return show(seq, await inviteView(parts[1]), false);
    if (state.status.setup_needed) return show(seq, setupView(), false);
    if (!state.me) {
      try {
        state.me = (await api("GET", "/me")).user;
      } catch (e) {
        if (e.status === 401) return show(seq, loginView(), false);
        throw e;
      }
    }
    const view = await route(parts);
    show(seq, view, true, parts[0] || "dashboard");
  } catch (e) {
    show(seq, errorView(e), !!state.me);
  }
}

function route(p) {
  const superOnly = (v) => (state.me.role === "super" ? v() : notFound());
  switch (p[0] || "") {
    case "":
      return dashboardView();
    case "proxies":
      if (p[1] === "new") return superOnly(newProxyView);
      if (p[1]) return proxyView(p[1]);
      return proxiesView();
    case "tunnels":
      return superOnly(tunnelsView);
    case "users":
      return superOnly(usersView);
    case "settings":
      return superOnly(settingsView);
    case "activity":
      return activityView(p[1] || "failures");
    case "account":
      return accountView();
  }
  return notFound();
}

function notFound() {
  return h("div", { class: "page" }, h("p", { class: "empty" }, t("err.not_found")));
}

// labelCells copies each column heading onto its cells, so narrow screens can
// show a table row as a card with a label before every value.
function labelCells(scope) {
  scope.querySelectorAll("table").forEach((tbl) => {
    const heads = [...tbl.querySelectorAll("thead th")].map((th) => th.textContent.trim());
    tbl.classList.add("cards-sm");
    tbl.querySelectorAll("tbody tr").forEach((tr) => {
      [...tr.children].forEach((td, i) => {
        if (heads[i]) td.dataset.label = heads[i];
        else td.classList.add("cell-actions");
      });
    });
  });
}

function show(seq, view, shell, current) {
  if (seq !== renderSeq) return;
  labelCells(view);
  root.replaceChildren(shell ? shellView(view, current) : bareView(view));
  const active = root.querySelector(".nav a.active");
  if (active && active.scrollIntoView) active.scrollIntoView({ block: "nearest", inline: "center" });
  const focus = root.querySelector("[autofocus]");
  if (focus) focus.focus();
}

function langButton() {
  return h("button", { class: "ghost lang", type: "button", onclick: () => setLang(lang === "fa" ? "en" : "fa"), title: t("language") }, icon("lang"), t("other"));
}

function bareView(view) {
  return h("div", { class: "bare" }, h("div", { class: "bare-top" }, h("span", { class: "brand" }, logo(), t("appName")), langButton()), view);
}

function logo() {
  return s("svg", { class: "logo", viewBox: "0 0 32 32", "aria-hidden": "true" },
    s("rect", { x: "2", y: "2", width: "28", height: "28", rx: "8" }),
    s("path", { d: "M9 16h14M18 11l5 5-5 5", fill: "none", "stroke-width": "3", "stroke-linecap": "round", "stroke-linejoin": "round" }));
}

function shellView(view, current) {
  const me = state.me;
  const items = [
    ["", "dashboard", "navDashboard"],
    ["proxies", "proxies", "navProxies"],
    ...(me.role === "super" ? [["tunnels", "tunnel", "navTunnels"], ["users", "users", "navUsers"], ["settings", "settings", "navSettings"]] : []),
    ["activity", "activity", "navActivity"],
    ["account", "account", "navAccount"],
  ];
  const cur = current === "dashboard" ? "" : current;
  // A phone's bottom bar holds at most five items: past that, the first four
  // and More, which lists the rest. Wider screens show every item.
  const split = items.length > 5 ? 4 : items.length;
  const extra = items.slice(split);
  const link = ([path, ic, label], cls) =>
    h("a", { href: "#/" + path, class: [cls, cur === path ? "active" : ""].filter(Boolean).join(" ") || null, "aria-current": cur === path ? "page" : null }, icon(ic), h("span", {}, t(label)));
  const moreActive = extra.some(([path]) => path === cur);
  const more = extra.length
    ? h("button", { type: "button", class: "nav-more" + (moreActive ? " active" : ""), "aria-haspopup": "dialog", onclick: () => {
      const dlg = modal(t("more"), h("div", { class: "more-list" },
        extra.map((it) => {
          const a = link(it);
          a.addEventListener("click", () => dlg.closeModal());
          return a;
        })));
    } }, icon("more"), h("span", {}, t("more")))
    : null;
  const nav = h("nav", { class: "nav", "aria-label": t("navMain") },
    items.slice(0, split).map((it) => link(it)),
    extra.map((it) => link(it, "nav-extra")),
    more);
  return h("div", { class: "shell" },
    h("header", { class: "top" },
      h("a", { class: "brand", href: "#/" }, logo(), t("appName")),
      h("div", { class: "top-end" },
        h("span", { class: "who" }, me.username, me.role === "super" ? h("span", { class: "badge" }, t("superAdmin")) : null),
        langButton(),
        h("button", { class: "ghost", type: "button", onclick: signOut, title: t("signOut"), "aria-label": t("signOut") }, icon("logout"), h("span", { class: "hide-sm" }, t("signOut"))))),
    nav,
    h("main", { class: "main" }, view));
}

async function signOut() {
  try {
    await api("POST", "/logout");
  } catch {
    /* signed out anyway */
  }
  state.me = null;
  go("#/");
}

function errorView(e) {
  return h("div", { class: "page" },
    h("div", { class: "alert bad" }, icon("warn"), e instanceof APIError ? e.text : String(e)),
    h("button", { type: "button", onclick: () => render() }, t("retry")));
}

// ---------- form helpers ----------

function field(label, input, help) {
  const id = "f" + Math.random().toString(36).slice(2);
  input.id = input.id || id;
  return h("div", { class: "field" },
    h("label", { for: input.id }, label),
    input,
    help ? h("p", { class: "help" }, help) : null);
}

function passwordInput(attrs = {}) {
  const input = h("input", { type: "password", autocomplete: "new-password", maxlength: "128", required: true, ...attrs });
  const toggle = h("button", { type: "button", class: "ghost small", onclick: () => {
    input.type = input.type === "password" ? "text" : "password";
    toggle.textContent = input.type === "password" ? t("show") : t("hide");
  } }, t("show"));
  const wrap = h("div", { class: "with-button" }, input, toggle);
  wrap.input = input;
  return wrap;
}

function pwField(label, attrs, help) {
  const w = passwordInput(attrs);
  const f = field(label, w.input, help);
  f.replaceChild(w, w.input);
  w.prepend(w.input);
  f.input = w.input;
  return f;
}

// formMessage is the place under a form where errors and notes appear.
function formMessage() {
  const el = h("div", { class: "form-msg", role: "alert", "aria-live": "polite" });
  el.error = (e) => el.replaceChildren(h("div", { class: "alert bad" }, icon("warn"), e instanceof APIError ? e.text : String(e)));
  el.ok = (msg) => el.replaceChildren(h("div", { class: "alert good" }, icon("check"), msg));
  el.clear = () => el.replaceChildren();
  return el;
}

// submit runs fn with the form's button disabled, showing any error in msg.
function onSubmit(form, msg, fn) {
  form.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const buttons = form.querySelectorAll("button[type=submit]");
    buttons.forEach((b) => (b.disabled = true));
    msg.clear();
    try {
      await fn();
    } catch (e) {
      msg.error(e);
    } finally {
      buttons.forEach((b) => (b.disabled = false));
    }
  });
}

function copyButton(value, label = t("copy")) {
  const b = h("button", { type: "button", class: "small", onclick: async () => {
    try {
      await navigator.clipboard.writeText(value());
    } catch {
      return;
    }
    b.replaceChildren(icon("check"), t("copied"));
    setTimeout(() => b.replaceChildren(icon("copy"), label), 1800);
  } }, icon("copy"), label);
  return b;
}

// secretBox shows a value to copy, selected on focus.
function secretBox(value) {
  const input = h("input", { type: "text", readonly: true, value, class: "mono", dir: "ltr", onfocus: (e) => e.target.select() });
  return h("div", { class: "with-button" }, input, copyButton(() => value));
}

function modal(title, body, onClose) {
  const close = () => {
    dlg.close();
    dlg.remove();
    if (onClose) onClose();
  };
  const dlg = h("dialog", { class: "modal", "aria-label": title },
    h("div", { class: "modal-head" }, h("h2", {}, title), h("button", { type: "button", class: "ghost", onclick: close, "aria-label": t("close") }, icon("cross"))),
    body);
  dlg.addEventListener("cancel", (e) => {
    e.preventDefault();
    close();
  });
  document.body.append(dlg);
  dlg.showModal();
  dlg.closeModal = close;
  const f = dlg.querySelector("[autofocus]");
  if (f) f.focus();
  return dlg;
}

function confirmBox(message, action, danger = true) {
  return new Promise((resolve) => {
    let done = false;
    const dlg = modal(message, h("div", { class: "actions" },
      h("button", { type: "button", class: danger ? "danger" : "primary", autofocus: true, onclick: () => {
        done = true;
        dlg.closeModal();
        resolve(true);
      } }, action),
      h("button", { type: "button", onclick: () => dlg.closeModal() }, t("cancel"))), () => {
      if (!done) resolve(false);
    });
  });
}

// ---------- setup, sign-in and invites ----------

function setupView() {
  const msg = formMessage();
  const code = h("input", { type: "text", autocomplete: "one-time-code", required: true, class: "mono", dir: "ltr", autofocus: true, placeholder: "XXXX-XXXX-XXXX-XXXX", spellcheck: "false", maxlength: "40" });
  const user = h("input", { type: "text", autocomplete: "username", required: true, dir: "ltr", minlength: "3", maxlength: "32", value: "admin", spellcheck: "false" });
  const pw = pwField(t("password"), {}, t("passwordHelp"));
  const pw2 = pwField(t("passwordAgain"), {});
  const form = h("form", { class: "card narrow" },
    h("h1", {}, t("setupTitle")),
    h("p", { class: "lead" }, t("setupLead")),
    field(t("setupCode"), code, h("span", {}, t("setupCodeHelp"), h("code", { dir: "ltr", class: "cmd" }, "sudo gozar setup-code"))),
    field(t("username"), user, t("usernameHelp")),
    pw, pw2, msg,
    h("button", { type: "submit", class: "primary big" }, t("createAdmin")));
  onSubmit(form, msg, async () => {
    if (pw.input.value !== pw2.input.value) throw new Error(t("passwordMismatch"));
    const out = await api("POST", "/setup", { code: code.value, username: user.value, password: pw.input.value });
    state.me = out.user;
    state.status = null;
    go("#/");
  });
  return h("div", {}, form, tempCertNote());
}

function tempCertNote() {
  const fp = state.status && state.status.fingerprint;
  if (!fp || !isIP(location.hostname)) return null;
  return h("details", { class: "card narrow note" },
    h("summary", {}, t("tempCertTitle")),
    h("p", {}, t("tempCertBody")),
    h("p", { class: "help" }, t("fingerprint")),
    h("code", { class: "fp", dir: "ltr" }, fp));
}

function isIP(host) {
  return /^[0-9.]+$/.test(host) || host.includes(":") || host.startsWith("[");
}

function loginView() {
  const msg = formMessage();
  const user = h("input", { type: "text", autocomplete: "username", required: true, dir: "ltr", autofocus: true, spellcheck: "false", maxlength: "64" });
  const pw = pwField(t("password"), { autocomplete: "current-password" });
  const totp = h("input", { type: "text", inputmode: "numeric", autocomplete: "one-time-code", dir: "ltr", maxlength: "8", class: "mono" });
  const totpField = field(t("totpCode"), totp);
  totpField.hidden = true;
  const form = h("form", { class: "card narrow" },
    h("h1", {}, t("signInTitle")),
    field(t("username"), user), pw, totpField, msg,
    h("button", { type: "submit", class: "primary big" }, t("signIn")));
  onSubmit(form, msg, async () => {
    try {
      const out = await api("POST", "/login", { username: user.value, password: pw.input.value, totp: totp.value });
      state.me = out.user;
      go(location.hash && !location.hash.startsWith("#/invite") ? location.hash : "#/");
      render();
    } catch (e) {
      if (e.code === "totp_required" || e.code === "totp_invalid") {
        totpField.hidden = false;
        totp.value = "";
        totp.focus();
      }
      throw e;
    }
  });
  return h("div", {}, form, tempCertNote());
}

async function inviteView(token) {
  let info;
  try {
    info = await api("POST", "/invite/info", { token });
  } catch (e) {
    return h("div", { class: "card narrow" }, h("div", { class: "alert bad" }, icon("warn"), e.text), h("a", { href: "#/", class: "button" }, t("signIn")));
  }
  const msg = formMessage();
  const pw = pwField(t("password"), { autofocus: true }, t("passwordHelp"));
  const pw2 = pwField(t("passwordAgain"), {});
  const form = h("form", { class: "card narrow" },
    h("h1", {}, info.reset ? t("resetTitle") : t("inviteTitle")),
    h("p", { class: "lead" }, t(info.reset ? "resetLead" : "inviteLead", { name: info.username })),
    h("input", { type: "text", autocomplete: "username", value: info.username, hidden: true, readonly: true }),
    pw, pw2, msg,
    h("button", { type: "submit", class: "primary big" }, t("choosePassword")));
  onSubmit(form, msg, async () => {
    if (pw.input.value !== pw2.input.value) throw new Error(t("passwordMismatch"));
    const out = await api("POST", "/invite/accept", { token, password: pw.input.value });
    state.me = out.user;
    history.replaceState(null, "", "#/");
    render();
  });
  return form;
}

// ---------- dashboard ----------

function stat(label, value, help, cls = "") {
  return h("div", { class: "stat " + cls }, h("div", { class: "stat-label" }, label), h("div", { class: "stat-value" }, value), help ? h("div", { class: "help" }, help) : null);
}

function successRate(st) {
  const total = st.day_ok + st.day_client_error + st.day_failure;
  return total ? (total - st.day_failure) / total : null;
}

function statsRow(st) {
  const total = st.day_ok + st.day_client_error + st.day_failure;
  const rate = successRate(st);
  return h("div", { class: "stats" },
    stat(t("requests24"), num(total), st.day_avg_ms ? t("avgTime") + ": " + t("ms", { n: num(st.day_avg_ms) }) : null),
    stat(t("success24"), rate === null ? "—" : pct(rate), t("successHelp"), rate !== null && rate < 0.9 ? "bad" : "good"),
    stat(t("failures24"), num(st.day_failure), null, st.day_failure ? "bad" : ""),
    stat(t("rejected24"), num(st.day_client_error), t("rejectedHelp")));
}

// chart draws 24 hourly bars, oldest first.
function chart(hours) {
  const max = Math.max(1, ...hours);
  const w = 24 * 12;
  const svg = s("svg", { class: "chart", viewBox: `0 0 ${w} 64`, preserveAspectRatio: "none", role: "img", "aria-label": t("hourly") });
  hours.forEach((n, i) => {
    const bh = n ? Math.max(2, (n / max) * 60) : 0;
    const x = lang === "fa" ? w - (i + 1) * 12 : i * 12;
    const r = s("rect", { x: x + 1.5, y: 64 - bh, width: 9, height: bh, rx: 2 });
    r.append(s("title", {}, `${t("hoursAgo", { n: num(23 - i) })}: ${num(n)}`));
    svg.append(r);
  });
  return h("figure", { class: "chart-box" }, svg,
    h("figcaption", { class: "chart-axis" }, h("span", {}, t("hoursAgo", { n: num(24) })), h("span", {}, t("hourly")), h("span", {}, t("now"))));
}

async function dashboardView() {
  const [ov, fl] = await Promise.all([api("GET", "/overview"), api("GET", "/failures")]);
  const isSuper = state.me.role === "super";
  const page = h("div", { class: "page" }, h("h1", {}, t("navDashboard")));
  if (!ov.proxies.length) {
    page.append(h("div", { class: "card empty-card" },
      h("p", {}, isSuper ? t("noProxiesYet") : t("noProxiesMember")),
      isSuper ? h("a", { class: "button primary big", href: "#/proxies/new" }, icon("plus"), t("addFirstProxy")) : null));
    return page;
  }
  page.append(statsRow(ov.total), h("section", { class: "card" }, h("h2", {}, t("hourly")), chart(ov.total.hours)));
  page.append(h("section", { class: "card" }, h("h2", {}, t("navProxies")), proxyTable(ov.proxies)));
  page.append(h("section", { class: "card" },
    h("h2", {}, t("recentFailures")),
    failureList(fl.failures.slice(0, 8), true),
    fl.failures.length > 8 ? h("a", { href: "#/activity/failures" }, t("allFailures")) : null));
  return page;
}

function proxyTable(list) {
  return h("div", { class: "table-wrap" }, h("table", {},
    h("thead", {}, h("tr", {}, h("th", {}, t("proxy")), h("th", {}, t("requests24")), h("th", {}, t("success24")), h("th", {}, t("failures24")), h("th", {}, t("keys")), h("th", {}, t("lastRequest")))),
    h("tbody", {}, list.map((p) => {
      const st = p.stats;
      const rate = successRate(st);
      return h("tr", { class: p.disabled ? "muted" : null },
        h("td", {}, h("a", { href: "#/proxies/" + encodeURIComponent(p.id), class: "strong" }, p.name), p.disabled ? h("span", { class: "badge" }, t("disabled")) : null),
        h("td", { class: "num" }, num(st.day_ok + st.day_client_error + st.day_failure)),
        h("td", { class: "num " + (rate !== null && rate < 0.9 ? "bad-text" : "") }, rate === null ? "—" : pct(rate)),
        h("td", { class: "num" }, num(st.day_failure)),
        h("td", { class: "num" }, num(p.active_keys)),
        h("td", {}, ago(st.last)));
    }))));
}

function failureList(list, withProxy) {
  if (!list.length) return h("p", { class: "empty" }, t("noFailures"));
  return h("div", { class: "table-wrap" }, h("table", {},
    h("thead", {}, h("tr", {}, h("th", {}, t("when")), withProxy ? h("th", {}, t("proxy")) : null, h("th", {}, t("key")), h("th", {}, t("status")), h("th", {}, t("reason")))),
    h("tbody", {}, list.map((f) => h("tr", {},
      h("td", { title: date(f.time) }, ago(f.time)),
      withProxy ? h("td", {}, f.proxy || "—") : null,
      h("td", {}, f.key || "—"),
      h("td", { class: "num" }, f.status ? String(f.status) : "—"),
      h("td", {}, serverText(f.reason) || "—"))))));
}

// ---------- proxies ----------

async function proxiesView() {
  const { proxies } = await api("GET", "/proxies");
  const isSuper = state.me.role === "super";
  const page = h("div", { class: "page" },
    h("div", { class: "page-head" }, h("h1", {}, t("navProxies")),
      isSuper ? h("a", { class: "button primary", href: "#/proxies/new" }, icon("plus"), t("addProxy")) : null));
  if (!proxies.length) {
    page.append(h("div", { class: "card empty-card" }, h("p", {}, isSuper ? t("noProxiesYet") : t("noProxiesMember"))));
    return page;
  }
  page.append(h("div", { class: "tiles" }, proxies.map((p) =>
    h("a", { class: "tile" + (p.disabled ? " muted" : ""), href: "#/proxies/" + encodeURIComponent(p.id) },
      h("div", { class: "tile-title" }, icon("proxies"), p.name, p.disabled ? h("span", { class: "badge" }, t("disabled")) : null),
      h("div", { class: "tile-sub", dir: "ltr" }, p.domain || p.upstream),
      h("div", { class: "tile-stats" },
        h("span", {}, icon("key", "icon small"), t("activeKeys", { n: num(p.active_keys) })),
        h("span", {}, t("requests") + ": " + num(p.stats.ok + p.stats.client_error + p.stats.failure)))))));
  return page;
}

async function newProxyView() {
  const { services } = await api("GET", "/catalog");
  const msg = formMessage();
  const create = async (body) => {
    msg.clear();
    try {
      const out = await api("POST", "/proxies", body);
      go("#/proxies/" + encodeURIComponent(out.id));
    } catch (e) {
      msg.error(e);
    }
  };
  const name = h("input", { type: "text", required: true, dir: "ltr", pattern: "[a-z0-9][a-z0-9-]*", maxlength: "40", spellcheck: "false" });
  const upstream = h("input", { type: "url", required: true, dir: "ltr", placeholder: "https://api.example.com", spellcheck: "false" });
  const custom = h("form", { class: "card" },
    h("h2", {}, t("customService")), h("p", { class: "help" }, t("customServiceHelp")),
    field(t("proxyName"), name, t("proxyNameHelp")),
    field(t("upstream"), upstream, t("upstreamHelp")),
    h("button", { type: "submit", class: "primary" }, t("create")));
  custom.addEventListener("submit", (e) => {
    e.preventDefault();
    create({ name: name.value, upstream: upstream.value });
  });
  return h("div", { class: "page" },
    h("a", { href: "#/proxies", class: "back" }, arrow() + t("back")),
    h("h1", {}, t("pickService")), msg,
    h("div", { class: "tiles" }, services.map((svc) =>
      h("button", { type: "button", class: "tile service", onclick: () => create({ service: svc.id }) },
        h("div", { class: "tile-title" }, svc.title),
        h("div", { class: "tile-sub" }, lang === "fa" ? svc.fa : svc.en),
        h("div", { class: "tile-sub mono", dir: "ltr" }, svc.upstream.replace("https://", ""))))),
    custom);
}

async function proxyView(id) {
  const d = await api("GET", "/proxies/" + encodeURIComponent(id));
  const p = d.proxy;
  const isSuper = state.me.role === "super";
  const canKeys = p.perm === "keys";
  const page = h("div", { class: "page" },
    h("a", { href: "#/proxies", class: "back" }, arrow() + t("navProxies")),
    h("div", { class: "page-head" },
      h("h1", {}, p.name, p.disabled ? h("span", { class: "badge" }, t("disabled")) : null),
      h("span", { class: "sub mono", dir: "ltr" }, p.upstream)));
  if (!isSuper) page.append(h("p", { class: "help" }, canKeys ? t("canKeys") : t("viewOnly")));
  page.append(statsRow(p.stats), h("section", { class: "card" }, h("h2", {}, t("hourly")), chart(p.stats.hours)));

  // How to use it.
  page.append(h("section", { class: "card" },
    h("h2", {}, t("howToUse")),
    h("p", { class: "help" }, t("baseUrlsHelp")),
    d.bases.map((b) => h("div", { class: "base" },
      h("code", { dir: "ltr", class: "url" }, b.url),
      copyButton(() => b.url),
      b.temporary ? h("p", { class: "alert warn" }, icon("warn"), t("tempAddress")) : null)),
    d.samples && d.samples.length ? h("details", { class: "samples" },
      h("summary", {}, t("examples")),
      d.samples.map((x) => h("div", { class: "sample" }, h("div", { class: "sample-title" }, x.title), h("pre", { dir: "ltr" }, h("code", {}, x.code))))) : null));

  // Keys.
  const keysCard = h("section", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, t("keys")),
      canKeys ? h("button", { type: "button", class: "primary", onclick: () => newKeyDialog(p, d.bases[0]) }, icon("plus"), t("newKey")) : null));
  if (!d.keys.length) keysCard.append(h("p", { class: "empty" }, t("noKeys")));
  else keysCard.append(h("div", { class: "table-wrap" }, h("table", {},
    h("thead", {}, h("tr", {}, h("th", {}, t("proxyName")), h("th", {}, t("keyCount")), h("th", {}, t("lastUsed")), h("th", {}, t("createdBy")), h("th", {}))),
    h("tbody", {}, d.keys.map((k) => h("tr", { class: k.revoked ? "muted" : null },
      h("td", {}, h("div", { class: "strong" }, k.name), h("div", { class: "help mono", dir: "ltr" }, "gz_…" + k.hint)),
      h("td", { class: "num" }, num(k.count)),
      h("td", {}, ago(k.last)),
      h("td", {}, h("div", {}, k.created_by || "—"), h("div", { class: "help" }, date(k.created, false))),
      h("td", { class: "end" }, k.revoked
        ? h("span", { class: "badge" }, t("revoked"), " · ", date(k.revoked, false))
        : canKeys ? h("button", { type: "button", class: "danger small", onclick: async () => {
          if (!(await confirmBox(t("revokeConfirm", { name: k.name }), t("revoke")))) return;
          try {
            await api("POST", `/proxies/${encodeURIComponent(p.id)}/keys/${encodeURIComponent(k.id)}/revoke`);
            render();
          } catch (e) {
            alertError(e);
          }
        } }, t("revoke")) : null)))))));
  page.append(keysCard);

  page.append(h("section", { class: "card" }, h("h2", {}, t("recentFailures")), failureList(d.failures, false)));
  if (isSuper) page.append(proxySettings(p, await api("GET", "/tunnels")));
  return page;
}

function arrow() {
  return lang === "fa" ? "→ " : "← ";
}

function alertError(e) {
  modal(e instanceof APIError ? e.text : String(e), h("div", { class: "actions" }));
}

function newKeyDialog(p, base) {
  const msg = formMessage();
  const name = h("input", { type: "text", required: true, maxlength: "60", autofocus: true });
  const form = h("form", {}, field(t("keyName"), name, t("keyNameHelp")), msg,
    h("div", { class: "actions" }, h("button", { type: "submit", class: "primary" }, t("create"))));
  const dlg = modal(t("newKey"), form, () => render());
  onSubmit(form, msg, async () => {
    const out = await api("POST", `/proxies/${encodeURIComponent(p.id)}/keys`, { name: name.value });
    const url = base.url.replace("{KEY}", out.value);
    form.replaceWith(h("div", {},
      h("h3", {}, t("keyCreated")),
      secretBox(out.value),
      h("p", { class: "alert warn" }, icon("warn"), t("keyOnce")),
      h("h3", {}, t("keyWithUrl")),
      secretBox(url),
      h("div", { class: "actions" }, h("button", { type: "button", class: "primary", onclick: () => dlg.closeModal() }, t("done")))));
  });
}

function proxySettings(p, tun) {
  const card = h("section", { class: "card" }, h("h2", {}, t("proxySettings")));
  card.append(routeBlock(p, tun));
  card.append(domainBlock({
    current: p.domain,
    save: (domain) => api("PATCH", "/proxies/" + encodeURIComponent(p.id), { domain }),
  }));

  const on = h("input", { type: "checkbox", checked: !p.disabled, onchange: async () => {
    try {
      await api("PATCH", "/proxies/" + encodeURIComponent(p.id), { disabled: !on.checked });
      render();
    } catch (e) {
      on.checked = !on.checked;
      alertError(e);
    }
  } });
  card.append(h("div", { class: "setting" }, h("label", { class: "switch" }, on, h("span", {}, t("proxyOn"))), h("p", { class: "help" }, t("proxyOnHelp"))));

  if (p.redirect_hosts && p.redirect_hosts.length) {
    card.append(h("div", { class: "setting" }, h("h3", {}, t("redirectHosts")), h("p", { class: "help" }, t("redirectHostsHelp")),
      h("ul", { class: "hosts", dir: "ltr" }, p.redirect_hosts.map((x) => h("li", { class: "mono" }, x)))));
  }

  const confirm = h("input", { type: "text", dir: "ltr", autocomplete: "off", spellcheck: "false" });
  const msg = formMessage();
  const del = h("form", { class: "setting danger-zone" }, h("h3", {}, t("deleteProxy")), field(t("deleteProxyHelp") + " " + p.name, confirm), msg,
    h("button", { type: "submit", class: "danger" }, t("delete")));
  onSubmit(del, msg, async () => {
    await api("DELETE", "/proxies/" + encodeURIComponent(p.id) + "?confirm=" + encodeURIComponent(confirm.value));
    go("#/proxies");
  });
  card.append(del);
  return card;
}

// ---------- tunnels ----------

function healthText(hl) {
  if (!hl || hl.state === "unknown") return h("span", { class: "health unknown" }, h("i", { class: "dot" }), t("stUnknown"));
  if (hl.state === "up") return h("span", { class: "health up" }, h("i", { class: "dot" }), t("stUp"), " · ", t("msN", { n: num(hl.latency_ms) }));
  return h("span", { class: "health down", title: serverText(hl.error) }, h("i", { class: "dot" }), t("stDown"));
}

// routeLabel names one route step.
function routeLabel(el, tun) {
  if (el === "direct") return h("span", {}, t("routeDirect"));
  if (el.startsWith("s:")) {
    const sb = tun.subscriptions.find((x) => x.id === el.slice(2));
    return h("span", {}, t("routeSub", { name: sb ? sb.name : "?" }));
  }
  const tn = tun.tunnels.find((x) => x.id === el.slice(2));
  if (!tn) return h("span", {}, "?");
  return h("span", { class: "route-tunnel" }, h("span", { class: "strong" }, tn.name), " ",
    h("span", { class: "badge" }, tn.protocol), " ", healthText(tn.health));
}

// routeSteps is an editable, ordered list of route steps, with a picker to
// add one and a save button. save(steps) stores them.
function routeSteps(initial, tun, save) {
  const box = h("div", {});
  let steps = (initial && initial.length ? initial : ["direct"]).slice();
  const msg = formMessage();
  const draw = () => {
    const list = h("ol", { class: "route" }, steps.map((el, i) => h("li", {},
      h("span", { class: "route-n" }, num(i + 1)),
      routeLabel(el, tun),
      h("span", { class: "row-actions step-actions" },
        h("button", { type: "button", class: "ghost small", title: t("moveUp"), "aria-label": t("moveUp"), disabled: i === 0, onclick: () => {
          [steps[i - 1], steps[i]] = [steps[i], steps[i - 1]];
          draw();
        } }, icon("up")),
        h("button", { type: "button", class: "ghost small", title: t("moveDown"), "aria-label": t("moveDown"), disabled: i === steps.length - 1, onclick: () => {
          [steps[i + 1], steps[i]] = [steps[i], steps[i + 1]];
          draw();
        } }, icon("down")),
        h("button", { type: "button", class: "ghost small", title: t("removeStep"), "aria-label": t("removeStep"), disabled: steps.length === 1, onclick: () => {
          steps.splice(i, 1);
          draw();
        } }, icon("cross"))))));
    const options = [];
    if (!steps.includes("direct")) options.push(h("option", { value: "direct" }, t("routeDirect")));
    const subs = tun.subscriptions.filter((x) => !steps.includes("s:" + x.id));
    if (subs.length) options.push(h("optgroup", { label: t("subscriptions") }, subs.map((x) => h("option", { value: "s:" + x.id }, t("routeSub", { name: x.name })))));
    const tns = tun.tunnels.filter((x) => !x.disabled && !steps.includes("t:" + x.id));
    if (tns.length) options.push(h("optgroup", { label: t("tunnelsTitle") }, tns.map((x) => h("option", { value: "t:" + x.id }, `${x.name} (${x.protocol})`))));
    const pick = h("select", { "aria-label": t("routeAddStep") }, options);
    const adder = options.length ? h("div", { class: "with-button" }, pick,
      h("button", { type: "button", onclick: () => {
        if (pick.value) steps.push(pick.value);
        draw();
      } }, icon("plus"), t("routeAddStep"))) : null;
    const saveBtn = h("button", { type: "button", class: "primary", onclick: async () => {
      msg.clear();
      try {
        await save(steps.slice());
        msg.ok(t("saved"));
      } catch (e) {
        msg.error(e);
      }
    } }, t("save"));
    box.replaceChildren(list, adder, msg, h("div", { class: "actions" }, saveBtn));
  };
  draw();
  return box;
}

// routeSummary shows a route read-only, as a short ordered list.
function routeSummary(route, tun) {
  const steps = route && route.length ? route : ["direct"];
  return h("ol", { class: "route route-read" }, steps.map((el, i) => h("li", {}, h("span", { class: "route-n" }, num(i + 1)), routeLabel(el, tun))));
}

// routeBlock is a proxy's route: the default route that all proxies share,
// or one of its own.
function routeBlock(p, tun) {
  const box = h("div", { class: "setting" });
  const head = [h("h3", {}, icon("tunnel"), t("routeTitle")), h("p", { class: "help" }, t("routeHelp"))];
  if (!tun.tunnels.length && !tun.subscriptions.length) {
    box.append(...head, h("p", { class: "note" }, t("routeNoTunnels"), " ", h("a", { href: "#/tunnels" }, t("goTunnels"))));
    return box;
  }
  let own = !!(p.route && p.route.length);
  const name = "route-mode-" + p.id;
  const msg = formMessage();
  const body = h("div", {});
  const saveRoute = async (route) => {
    await api("PATCH", "/proxies/" + encodeURIComponent(p.id), { route });
    p.route = route;
  };
  const draw = () => {
    if (own) {
      body.replaceChildren(routeSteps(p.route && p.route.length ? p.route : tun.route, tun, saveRoute));
    } else {
      body.replaceChildren(
        routeSummary(tun.route, tun),
        h("p", { class: "help" }, t("routeDefaultHere"), " ", h("a", { href: "#/tunnels" }, t("routeDefaultEdit"))));
    }
  };
  const choice = (value, label, help) => h("label", { class: "choice" },
    h("input", { type: "radio", name, checked: own === value, onchange: async () => {
      own = value;
      msg.clear();
      if (!value && p.route && p.route.length) {
        try {
          await saveRoute([]);
          msg.ok(t("saved"));
        } catch (e) {
          msg.error(e);
        }
      }
      draw();
    } }),
    h("span", {}, h("span", { class: "strong" }, label), h("span", { class: "help" }, help)));
  box.append(...head,
    h("div", { class: "choices", role: "radiogroup", "aria-label": t("routeTitle") },
      choice(false, t("routeUseDefault"), t("routeUseDefaultHelp")),
      choice(true, t("routeOwn"), t("routeOwnHelp"))),
    msg, body);
  draw();
  return box;
}

// defaultRouteCard edits the route of every proxy without one of its own.
function defaultRouteCard(tun) {
  const followers = tun.default_followers || [];
  return h("section", { class: "card" },
    h("h2", {}, icon("tunnel"), t("defaultRoute")),
    h("p", { class: "help" }, t("defaultRouteHelp")),
    routeSteps(tun.route, tun, async (route) => {
      const r = route.length === 1 && route[0] === "direct" ? [] : route;
      await api("PUT", "/route", { route: r });
      tun.route = r;
    }),
    followers.length ? h("p", { class: "help" }, t("defaultRouteUsedBy"), " ", followers.join(t("listSep"))) : null);
}

async function tunnelsView() {
  const d = await api("GET", "/tunnels");
  const page = h("div", { class: "page" },
    h("div", { class: "page-head" }, h("h1", {}, t("tunnelsTitle")),
      h("div", { class: "actions" },
        h("button", { type: "button", class: "primary", onclick: addTunnelDialog }, icon("plus"), t("addTunnel")),
        h("button", { type: "button", onclick: addSubDialog }, icon("plus"), t("addSub")))),
    h("p", { class: "help lead" }, t("tunnelsIntro")));

  if (!d.tunnels.length && !d.subscriptions.length) {
    page.append(h("section", { class: "card empty-card" }, h("p", {}, t("noTunnels"))));
    return page;
  }

  page.append(defaultRouteCard(d));

  if (d.subscriptions.length) {
    page.append(h("section", { class: "card" }, h("h2", {}, t("subscriptions")),
      h("div", { class: "table-wrap" }, h("table", {},
        h("thead", {}, h("tr", {}, h("th", {}, t("proxyName")), h("th", {}, t("tunnelCount")), h("th", {}, t("lastUpdate")), h("th", {}, t("usedBy")), h("th", {}))),
        h("tbody", {}, d.subscriptions.map((sb) => h("tr", {},
          h("td", {}, h("div", { class: "strong" }, sb.name), h("div", { class: "help mono", dir: "ltr" }, sb.host)),
          h("td", { class: "num" }, num(sb.count)),
          h("td", {}, h("div", {}, ago(sb.updated)), h("div", { class: "help" }, t("subEvery"), " ", t("hoursN", { n: num(sb.every_hours) })),
            sb.error ? h("div", { class: "bad-text" }, icon("warn", "icon small"), serverText(sb.error)) : null),
          h("td", {}, sb.used_by.length ? sb.used_by.join(t("listSep")) : h("span", { class: "help" }, t("nobody"))),
          h("td", { class: "end" }, h("span", { class: "row-actions" },
            h("button", { type: "button", class: "small", onclick: async (ev) => {
              ev.target.disabled = true;
              try {
                await api("POST", `/subscriptions/${encodeURIComponent(sb.id)}/refresh`);
              } catch (e) {
                alertError(e);
              }
              render();
            } }, t("refreshNow")),
            h("button", { type: "button", class: "danger small", onclick: async () => {
              if (!(await confirmBox(t("deleteSubConfirm", { name: sb.name, n: num(sb.count) }), t("delete")))) return;
              try {
                await api("DELETE", "/subscriptions/" + encodeURIComponent(sb.id));
                render();
              } catch (e) {
                alertError(e);
              }
            } }, t("delete")))))))))));
  }

  const subName = (id) => (d.subscriptions.find((x) => x.id === id) || {}).name || "?";
  const checkAll = h("button", { type: "button", onclick: async () => {
    checkAll.disabled = true;
    checkAll.replaceChildren(icon("wait", "icon spin"), t("checkAll"));
    try {
      await api("POST", "/tunnels/check", { ids: [] });
    } catch (e) {
      alertError(e);
    }
    render();
  } }, icon("wait"), t("checkAll"));
  page.append(h("section", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, t("tunnelsTitle")), checkAll),
    h("div", { class: "table-wrap" }, h("table", {},
      h("thead", {}, h("tr", {}, h("th", {}, t("proxyName")), h("th", {}, t("status")), h("th", {}, t("source")), h("th", {}, t("usedBy")), h("th", {}))),
      h("tbody", {}, d.tunnels.map((tn) => {
        const on = h("input", { type: "checkbox", checked: !tn.disabled, "aria-label": t("tunnelOn"), onchange: async () => {
          try {
            await api("PATCH", "/tunnels/" + encodeURIComponent(tn.id), { disabled: !on.checked });
            render();
          } catch (e) {
            on.checked = !on.checked;
            alertError(e);
          }
        } });
        return h("tr", { class: tn.disabled ? "muted" : null },
          h("td", {}, h("div", {}, h("span", { class: "strong" }, tn.name), " ", h("span", { class: "badge" }, tn.protocol)),
            h("div", { class: "help mono", dir: "ltr" }, tn.server, tn.network ? " · " + tn.network : "", tn.security ? " · " + tn.security : "")),
          h("td", {}, tn.disabled ? h("span", { class: "help" }, t("tunnelOff")) : healthText(tn.health),
            !tn.disabled && tn.health.state === "down" && tn.health.error ? h("div", { class: "help" }, serverText(tn.health.error)) : null),
          h("td", {}, tn.sub_id ? subName(tn.sub_id) : h("span", { class: "help" }, t("byHand"))),
          h("td", {}, tn.used_by.length ? tn.used_by.join(t("listSep")) : h("span", { class: "help" }, t("nobody"))),
          h("td", { class: "end" }, h("span", { class: "row-actions" },
            tn.disabled ? null : h("button", { type: "button", class: "small", onclick: async (ev) => {
              ev.target.disabled = true;
              try {
                await api("POST", "/tunnels/check", { ids: [tn.id] });
              } catch (e) {
                alertError(e);
              }
              render();
            } }, t("checkOne")),
            h("label", { class: "switch small chip" }, on, h("span", {}, t("tunnelOn"))),
            tn.sub_id ? null : h("button", { type: "button", class: "danger small", onclick: async () => {
              if (!(await confirmBox(t("deleteTunnelConfirm", { name: tn.name }), t("delete")))) return;
              try {
                await api("DELETE", "/tunnels/" + encodeURIComponent(tn.id));
                render();
              } catch (e) {
                alertError(e);
              }
            } }, t("delete")))));
      }))))));
  return page;
}

function addTunnelDialog() {
  const msg = formMessage();
  const links = h("textarea", { rows: "6", dir: "ltr", class: "mono", required: true, autofocus: true, spellcheck: "false", autocomplete: "off",
    placeholder: "vless://…\nss://…\nwireguard://…" });
  const name = h("input", { type: "text", maxlength: "60" });
  const form = h("form", {},
    field(t("tunnelLinks"), links, t("tunnelLinksHelp")),
    field(t("tunnelNameOpt"), name, t("tunnelNameHelp")),
    h("p", { class: "note" }, t("tunnelSecret")),
    msg,
    h("div", { class: "actions" }, h("button", { type: "submit", class: "primary" }, t("addTunnel"))));
  const dlg = modal(t("addTunnel"), form, () => render());
  onSubmit(form, msg, async () => {
    const out = await api("POST", "/tunnels", { links: links.value, name: name.value });
    links.value = "";
    form.replaceWith(h("div", {},
      h("p", { class: out.added.length ? "alert good" : "alert warn" }, icon(out.added.length ? "check" : "warn"),
        out.added.length ? t("tunnelsAdded", { n: num(out.added.length) }) : t("tunnelsNone")),
      out.errors.length ? h("ul", { class: "line-errors" }, out.errors.map((x) => h("li", {}, h("span", { class: "strong" }, t("lineN", { n: num(x.line) })), ": ", h("span", { dir: lang === "fa" ? null : "ltr" }, serverText(x.error))))) : null,
      h("div", { class: "actions" }, h("button", { type: "button", class: "primary", onclick: () => dlg.closeModal() }, t("done")))));
  });
}

function addSubDialog() {
  const msg = formMessage();
  const url = h("input", { type: "url", dir: "ltr", required: true, autofocus: true, spellcheck: "false", autocomplete: "off", placeholder: "https://" });
  const name = h("input", { type: "text", maxlength: "60" });
  const every = h("select", {}, [1, 3, 6, 12, 24].map((n) => h("option", { value: String(n), selected: n === 12 }, t("hoursN", { n: num(n) }))));
  const form = h("form", {},
    field(t("subURL"), url, t("subURLHelp")),
    field(t("tunnelNameOpt"), name),
    field(t("subEvery"), every),
    h("p", { class: "note" }, t("tunnelSecret")),
    msg,
    h("div", { class: "actions" }, h("button", { type: "submit", class: "primary" }, t("addSub"))));
  const dlg = modal(t("addSub"), form, () => render());
  onSubmit(form, msg, async () => {
    const body = { url: url.value, every_hours: Number(every.value) };
    if (name.value.trim()) body.name = name.value;
    const out = await api("POST", "/subscriptions", body);
    form.replaceWith(h("div", {},
      h("p", { class: "alert good" }, icon("check"), t("subAdded", { n: num(out.count) })),
      out.skipped ? h("p", { class: "help" }, t("subSkipped", { n: num(out.skipped) })) : null,
      h("div", { class: "actions" }, h("button", { type: "button", class: "primary", onclick: () => dlg.closeModal() }, t("done")))));
  });
}

// domainBlock is the three-step domain wizard, for a proxy or the panel.
function domainBlock({ current, save, extra, onDone }) {
  const box = h("div", { class: "setting domain" });
  const draw = (editing) => {
    box.replaceChildren(h("h3", {}, icon("globe"), t("domain")));
    if (!editing) {
      box.append(h("p", {}, current ? h("code", { dir: "ltr", class: "url" }, current) : h("span", { class: "help" }, t("noDomain"))),
        h("div", { class: "actions" },
          h("button", { type: "button", class: current ? "" : "primary", onclick: () => draw(true) }, current ? t("changeDomain") : t("setDomain")),
          current ? h("button", { type: "button", onclick: () => checkFlow(current) }, t("checkAgain")) : null,
          current ? h("button", { type: "button", class: "ghost", onclick: async () => {
            if (!(await confirmBox(t("removeDomain") + "?", t("removeDomain")))) return;
            try {
              await save("");
              current = "";
              draw(false);
            } catch (e) {
              alertError(e);
            }
          } }, t("removeDomain")) : null),
        results);
      return;
    }
    const input = h("input", { type: "text", dir: "ltr", value: current || "", placeholder: "api.example.com", autofocus: true, spellcheck: "false", autocomplete: "off" });
    const ip = isIP(location.hostname) ? location.hostname.replace(/^\[|\]$/g, "") : t("serverIP");
    const recName = h("code", { dir: "ltr" }, current || "api.example.com");
    input.addEventListener("input", () => (recName.textContent = input.value.trim() || "api.example.com"));
    const msg = formMessage();
    const form = h("form", { class: "wizard" },
      h("div", { class: "step" }, h("h4", {}, t("domainStep1")), h("p", { class: "help" }, t("domainStep1Help")), input),
      h("div", { class: "step" }, h("h4", {}, t("domainStep2")), h("p", { class: "help" }, t("domainStep2Help")),
        h("table", { class: "record", dir: "ltr" },
          h("tr", {}, h("th", {}, t("recordType")), h("th", {}, t("recordName")), h("th", {}, t("recordValue"))),
          h("tr", {}, h("td", {}, h("code", {}, ip.includes(":") ? "AAAA" : "A")), h("td", {}, recName), h("td", {}, h("code", {}, ip), isIP(ip) ? copyButton(() => ip) : null)))),
      extra ? extra() : null,
      h("div", { class: "step" }, h("h4", {}, t("domainStep3")), h("p", { class: "help" }, t("domainStep3Help"))),
      msg,
      h("div", { class: "actions" },
        h("button", { type: "submit", class: "primary big" }, t("checkNow")),
        h("button", { type: "button", onclick: () => draw(false) }, t("cancel"))));
    onSubmit(form, msg, async () => {
      const d = input.value.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, "");
      await save(d);
      current = d;
      draw(false);
      if (d) checkFlow(d);
    });
    box.append(form);
    input.focus();
  };
  const results = h("div", { class: "results" });
  const checkFlow = async (domain) => {
    results.replaceChildren(h("p", { class: "checking" }, icon("wait", "icon spin"), t("checking")));
    try {
      const r = await api("POST", "/domains/check", { domain });
      const row = (ok, label, detail, skipped) => h("li", { class: ok ? "ok" : skipped ? "skip" : "bad" },
        icon(ok ? "check" : skipped ? "wait" : "cross"), h("span", {}, label), detail ? h("span", { class: "detail" }, detail) : null);
      const certDetail = r.cert.ok ? t("certUntil", { date: date(r.cert.expires, false) }) : r.cert.skipped && !r.cert.error ? t("certSkipped") : r.cert.error;
      results.replaceChildren(h("ul", { class: "checks" },
        row(r.dns.ok, t("checkDNS"), r.dns.ok ? r.dns.ips.join(", ") : t("dnsMissing", { domain })),
        row(r.reach.ok, t("checkReach"), r.reach.ok ? null : r.dns.ok ? t("reachFailed", { domain }) + " (" + r.reach.error + ")" : null, !r.dns.ok),
        row(r.cert.ok, t("checkCert"), certDetail, r.cert.skipped || !r.reach.ok)));
      const all = r.dns.ok && r.reach.ok && (r.cert.ok || (r.cert.skipped && !r.cert.error));
      if (all) {
        results.append(h("p", { class: "alert good" }, icon("check"), t("allGood")));
        if (onDone) onDone(domain);
      }
    } catch (e) {
      results.replaceChildren(h("p", { class: "alert bad" }, icon("warn"), e.text || String(e)));
    }
  };
  draw(false);
  return box;
}

// ---------- panel settings ----------

async function settingsView() {
  const d = await api("GET", "/settings");
  const set = d.settings;
  const page = h("div", { class: "page" }, h("h1", {}, t("panelDomainTitle")), h("p", { class: "lead" }, t("panelDomainLead")));
  page.append(h("section", { class: "card" },
    h("p", {}, t("currentAddress") + ": ", h("code", { dir: "ltr" }, location.origin)),
    domainBlock({
      current: set.panel_domain,
      extra: () => {
        const email = h("input", { type: "email", dir: "ltr", value: set.email || "", placeholder: "you@example.com", id: "email" });
        email.addEventListener("change", () => (set.email = email.value));
        return h("div", { class: "step" }, field(t("email"), email, t("emailHelp")));
      },
      save: (domain) => api("PATCH", "/settings", { panel_domain: domain, email: set.email || "" }),
      onDone: (domain) => {
        if (location.hostname !== domain) {
          page.querySelector(".open-domain")?.remove();
          page.append(h("a", { class: "button primary big open-domain", href: "https://" + domain + "/" }, icon("globe"), t("openAtDomain")));
        }
      },
    })));

  const hide = h("input", { type: "checkbox", checked: !!set.hide_panel_by_ip, disabled: !d.via_panel_host && !set.hide_panel_by_ip, onchange: async () => {
    try {
      await api("PATCH", "/settings", { hide_panel_by_ip: hide.checked });
    } catch (e) {
      hide.checked = !hide.checked;
      alertError(e);
    }
  } });
  page.append(h("section", { class: "card" },
    h("label", { class: "switch" }, hide, h("span", {}, t("hideByIP"))),
    h("p", { class: "help" }, d.via_panel_host ? t("hideByIPHelp") : t("hideByIPNeedDomain"))));
  if (d.fingerprint) page.append(h("section", { class: "card" }, h("h2", {}, t("tempCertTitle")), h("p", { class: "help" }, t("fingerprint")), h("code", { class: "fp", dir: "ltr" }, d.fingerprint)));
  return page;
}

// ---------- people ----------

function grantsEditor(proxies, grants) {
  const current = { ...(grants || {}) };
  const table = h("div", { class: "table-wrap" }, h("table", { class: "grants" },
    h("thead", {}, h("tr", {}, h("th", {}, t("proxy")), h("th", {}, t("accessNone")), h("th", {}, t("accessView")), h("th", {}, t("accessKeys")))),
    h("tbody", {}, proxies.map((p) => {
      const name = "g-" + p.id;
      const radio = (value) => h("td", { class: "center" }, h("input", {
        type: "radio", name, value, "aria-label": p.name + " " + value, checked: (current[p.id] || "") === value,
        onchange: () => (value ? (current[p.id] = value) : delete current[p.id]),
      }));
      return h("tr", {}, h("td", { class: "strong" }, p.name), radio(""), radio("view"), radio("keys"));
    }))));
  table.value = () => current;
  return table;
}

async function usersView() {
  const d = await api("GET", "/users");
  const page = h("div", { class: "page" },
    h("div", { class: "page-head" }, h("h1", {}, t("people")),
      h("button", { type: "button", class: "primary", onclick: () => inviteDialog(d.proxies) }, icon("plus"), t("invite"))),
    h("p", { class: "lead" }, t("peopleLead")));
  const nameOf = Object.fromEntries(d.proxies.map((p) => [p.id, p.name]));
  page.append(h("section", { class: "card" }, h("div", { class: "table-wrap" }, h("table", {},
    h("thead", {}, h("tr", {}, h("th", {}, t("username")), h("th", {}, t("access")), h("th", {}, t("twoStep")), h("th", {}))),
    h("tbody", {}, d.users.map((u) => {
      const isMe = u.id === state.me.id;
      const access = u.role === "super" ? h("span", { class: "badge" }, t("superAdmin"))
        : Object.keys(u.grants || {}).length ? h("ul", { class: "grant-list" }, Object.entries(u.grants).map(([id, perm]) =>
          h("li", {}, nameOf[id] || id, ": ", t(perm === "keys" ? "accessKeys" : "accessView"))))
          : h("span", { class: "help" }, t("accessNone"));
      return h("tr", { class: u.disabled ? "muted" : null },
        h("td", {}, h("div", { class: "strong", dir: "ltr" }, u.username), isMe ? h("span", { class: "help" }, "(" + t("you") + ")") : null,
          u.disabled ? h("span", { class: "badge" }, t("disabled")) : null, u.pending ? h("span", { class: "badge" }, t("pending")) : null),
        h("td", {}, access),
        h("td", {}, u.totp ? icon("check", "icon good-text") : "—"),
        h("td", { class: "end" }, u.role === "super" ? null : h("div", { class: "row-actions" },
          h("button", { type: "button", class: "small", onclick: () => accessDialog(u, d.proxies) }, t("editAccess")),
          h("button", { type: "button", class: "small", onclick: async () => {
            if (!(await confirmBox(t("resetConfirm", { name: u.username }), t("resetPassword"), false))) return;
            try {
              const out = await api("POST", `/users/${encodeURIComponent(u.id)}/reset`);
              linkDialog(t("resetLink"), t("resetHelp"), out.token);
            } catch (e) {
              alertError(e);
            }
          } }, t("resetPassword")),
          h("button", { type: "button", class: "small", onclick: () => api("PATCH", `/users/${encodeURIComponent(u.id)}`, { disabled: !u.disabled }).then(render, alertError) },
            u.disabled ? t("enable") : t("disable")),
          h("button", { type: "button", class: "small danger", onclick: async () => {
            if (!(await confirmBox(t("deleteUserConfirm", { name: u.username }), t("delete")))) return;
            api("DELETE", `/users/${encodeURIComponent(u.id)}`).then(render, alertError);
          } }, t("delete")))));
    }))))));
  if (d.invites && d.invites.length) {
    page.append(h("section", { class: "card" }, h("h2", {}, t("invitesOpen")), h("div", { class: "table-wrap" }, h("table", {},
      h("thead", {}, h("tr", {}, h("th", {}, t("username")), h("th", {}, t("expires")), h("th", {}))),
      h("tbody", {}, d.invites.map((inv) => h("tr", {},
        h("td", { dir: "ltr", class: "strong" }, inv.username, inv.reset ? h("span", { class: "badge" }, t("pending")) : null),
        h("td", {}, date(inv.expires)),
        h("td", { class: "end" }, h("button", { type: "button", class: "small", onclick: () => api("DELETE", `/invites/${encodeURIComponent(inv.id)}`).then(render, alertError) }, t("cancelInvite"))))))))));
  }
  return page;
}

function inviteDialog(proxies) {
  const msg = formMessage();
  const user = h("input", { type: "text", required: true, dir: "ltr", minlength: "3", maxlength: "32", autofocus: true, spellcheck: "false", autocomplete: "off" });
  const grants = grantsEditor(proxies, {});
  const form = h("form", {}, field(t("username"), user, t("usernameHelp")),
    h("h3", {}, t("access")), h("p", { class: "help" }, t("accessHelp")), proxies.length ? grants : h("p", { class: "empty" }, t("noProxiesYet")),
    msg, h("div", { class: "actions" }, h("button", { type: "submit", class: "primary" }, t("invite"))));
  const dlg = modal(t("invite"), form, () => render());
  onSubmit(form, msg, async () => {
    const out = await api("POST", "/invites", { username: user.value, grants: grants.value() });
    dlg.closeModal();
    linkDialog(t("inviteLink"), t("inviteLinkHelp"), out.token);
  });
}

function linkDialog(title, help, token) {
  const link = location.origin + "/#/invite/" + token;
  const dlg = modal(title, h("div", {}, h("p", {}, help), secretBox(link),
    h("div", { class: "actions" }, h("button", { type: "button", class: "primary", onclick: () => dlg.closeModal() }, t("done")))), () => render());
}

function accessDialog(u, proxies) {
  const msg = formMessage();
  const grants = grantsEditor(proxies, u.grants);
  const form = h("form", {}, h("p", { class: "help" }, t("accessHelp")), grants, msg,
    h("div", { class: "actions" }, h("button", { type: "submit", class: "primary" }, t("save"))));
  const dlg = modal(t("editAccess") + ": " + u.username, form);
  onSubmit(form, msg, async () => {
    await api("PATCH", `/users/${encodeURIComponent(u.id)}`, { grants: grants.value() });
    dlg.closeModal();
    render();
  });
}

// ---------- activity ----------

async function activityView(tab) {
  const isSuper = state.me.role === "super";
  if (!isSuper) tab = "failures";
  const page = h("div", { class: "page" }, h("h1", {}, t("activity")));
  if (isSuper) {
    page.append(h("div", { class: "tabs", role: "tablist" },
      h("a", { href: "#/activity/failures", class: tab === "failures" ? "active" : null, role: "tab" }, t("failures")),
      h("a", { href: "#/activity/audit", class: tab === "audit" ? "active" : null, role: "tab" }, t("activity"))));
  }
  if (tab === "audit") {
    const { audit } = await api("GET", "/audit");
    page.append(h("section", { class: "card" }, h("div", { class: "table-wrap" }, h("table", {},
      h("thead", {}, h("tr", {}, h("th", {}, t("when")), h("th", {}, t("who")), h("th", {}, t("what")))),
      h("tbody", {}, audit.map((a) => h("tr", {},
        h("td", { title: date(a.time) }, ago(a.time)),
        h("td", { dir: "ltr" }, a.user),
        h("td", {}, serverText(a.action), a.target ? h("span", { class: "strong" }, " " + a.target) : null))))))));
  } else {
    const { failures } = await api("GET", "/failures");
    page.append(h("section", { class: "card" }, failureList(failures, true)));
  }
  return page;
}

// ---------- account ----------

function accountView() {
  const me = state.me;
  const page = h("div", { class: "page" }, h("h1", {}, t("navAccount")), h("p", { class: "lead", dir: "ltr" }, me.username));

  // Password.
  const msg = formMessage();
  const cur = pwField(t("currentPassword"), { autocomplete: "current-password" });
  const next = pwField(t("newPassword"), {}, t("passwordHelp"));
  const pwForm = h("form", { class: "card" }, h("h2", {}, t("changePassword")),
    h("input", { type: "text", autocomplete: "username", value: me.username, hidden: true, readonly: true }),
    cur, next, msg, h("button", { type: "submit", class: "primary" }, t("save")));
  onSubmit(pwForm, msg, async () => {
    await api("POST", "/me/password", { current: cur.input.value, new: next.input.value });
    cur.input.value = next.input.value = "";
    msg.ok(t("passwordChanged"));
  });
  page.append(pwForm);

  // Two-step sign-in.
  const totpCard = h("section", { class: "card" });
  const drawTotp = () => {
    totpCard.replaceChildren(h("h2", {}, t("totpTitle")), h("p", {}, me.totp ? t("totpOn") : t("totpOff")));
    const m = formMessage();
    if (me.totp) {
      const pw = pwField(t("password"), { autocomplete: "current-password" }, t("totpDisableHelp"));
      const f = h("form", {}, pw, m, h("button", { type: "submit", class: "danger" }, t("totpDisable")));
      onSubmit(f, m, async () => {
        await api("POST", "/me/totp/disable", { password: pw.input.value });
        me.totp = false;
        drawTotp();
      });
      totpCard.append(f);
      return;
    }
    totpCard.append(h("button", { type: "button", class: "primary", onclick: async () => {
      try {
        const st = await api("POST", "/me/totp/start");
        const code = h("input", { type: "text", inputmode: "numeric", autocomplete: "one-time-code", dir: "ltr", maxlength: "8", class: "mono", required: true });
        const pwConfirm = pwField(t("password"), { autocomplete: "current-password" }, t("totpPasswordHelp"));
        const f = h("form", {},
          h("p", {}, t("totpStep1")), secretBox(st.secret.replace(/(.{4})/g, "$1 ").trim()),
          h("p", {}, h("a", { href: st.url }, t("totpOpen"))),
          field(t("totpStep2"), code),
          pwConfirm, m,
          h("button", { type: "submit", class: "primary" }, t("totpConfirm")));
        onSubmit(f, m, async () => {
          await api("POST", "/me/totp/confirm", { secret: st.secret, code: code.value, password: pwConfirm.input.value });
          me.totp = true;
          drawTotp();
        });
        totpCard.replaceChildren(h("h2", {}, t("totpTitle")), f);
        code.focus();
      } catch (e) {
        m.error(e);
      }
    } }, t("totpStart")), m);
  };
  drawTotp();
  page.append(totpCard);

  // Sessions and language.
  const sm = formMessage();
  page.append(h("section", { class: "card" },
    h("button", { type: "button", onclick: async () => {
      try {
        await api("POST", "/me/sessions/revoke");
        sm.ok(t("otherSessionsDone"));
      } catch (e) {
        sm.error(e);
      }
    } }, t("otherSessions")), sm,
    h("h2", {}, t("language")),
    h("div", { class: "actions" },
      h("button", { type: "button", class: lang === "fa" ? "primary" : "", onclick: () => setLang("fa") }, "فارسی"),
      h("button", { type: "button", class: lang === "en" ? "primary" : "", onclick: () => setLang("en") }, "English"))));
  return page;
}

// ---------- start ----------

applyLang();
render();
