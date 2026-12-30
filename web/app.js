"use strict";
const $ = (id) => document.getElementById(id);
const key = new URLSearchParams(location.search).get("t");
const plural = (n, w) => `${n.toLocaleString()} ${w}${n === 1 ? "" : "s"}`;
const secs = (ms) => (ms < 100 ? "under 0.1 s" : `${(ms / 1000).toFixed(1)} s`);

function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) k.startsWith("aria") ? e.setAttribute(k, v) : (e[k] = v);
  e.append(...kids.filter((k) => k !== null && k !== undefined && k !== false));
  return e;
}

async function call(name, body = {}, signal) {
  let r;
  try {
    r = await fetch("/api/" + name, { method: "POST", headers: { "X-Spool": key, "Content-Type": "application/json" }, body: JSON.stringify(body), signal });
  } catch (e) {
    if (e.name === "AbortError") throw e;
    throw new Error("Spool has closed. Open it again from its icon.");
  }
  const j = await r.json().catch(() => ({ error: "Something went wrong (" + r.status + ")" }));
  if (!r.ok) throw new Error(j.error);
  return j;
}

function note(id, text, bad) { $(id).textContent = text; $(id).classList.toggle("bad", !!bad); }
let toastTimer;
function toast(text, label, act) {
  const t = $("toast");
  t.replaceChildren(text);
  if (label) t.append(el("button", { onclick: () => { t.hidden = true; act(); } }, label));
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (t.hidden = true), label ? 15000 : 5000);
}
// working covers the window with a progress bar while files are being moved.
let doing = "";
async function working(verb, total, f) {
  doing = verb;
  moveBar(0, total);
  $("work").showModal();
  try { return await f(); } finally { doing = ""; $("work").close(); }
}
function moveBar(done, total) {
  $("workText").textContent = `${doing} ${done.toLocaleString()} of ${plural(total, "file")}`;
  $("workBar").max = total || 1;
  $("workBar").value = done;
}
// loading shows the turning reel while files are read and looked up. Quick jobs finish
// before it appears, so it doesn't flash.
let loads = 0, loadTimer;
async function loading(text, f) {
  loads++;
  loadSay(text);
  if (loads === 1) loadTimer = setTimeout(() => ($("loading").hidden = false), 300);
  try { return await f(); } finally { if (!--loads) { clearTimeout(loadTimer); $("loading").hidden = true; } }
}
function loadSay(text, sub = "", done = 0, total = 0) {
  $("loadText").textContent = text;
  $("loadSub").textContent = sub;
  $("loadBar").style.visibility = total > 1 ? "visible" : "hidden";
  $("loadBar").max = total || 1;
  $("loadBar").value = done;
}
async function busy(btn, f) {
  btn.disabled = true;
  try { return await f(); } finally { btn.disabled = false; }
}

$("work").oncancel = (e) => e.preventDefault();

/* Screens */
let S = {};
const tabs = ["rename", "youtube", "history", "settings"];
function show(tab) {
  for (const t of tabs) $(t).hidden = t !== tab;
  for (const b of document.querySelectorAll("nav button")) b.dataset.tab === tab ? b.setAttribute("aria-current", "page") : b.removeAttribute("aria-current");
  if (tab === "history") drawHistory();
}
document.querySelectorAll("nav button").forEach((b) => (b.onclick = () => show(b.dataset.tab)));

/* Folder picker */
let pickDone;
async function openDir(p) {
  try {
    const d = await call("browse", { path: p });
    note("pickNote", d.files ? plural(d.files, "video or subtitle file") + " here" : "");
    $("pickPath").value = d.path;
    $("drives").replaceChildren(...d.drives.map((x) => el("button", { type: "button", onclick: () => openDir(x) }, x)));
    $("dirs").replaceChildren(...(d.up ? [el("li", {}, el("button", { type: "button", onclick: () => openDir(d.up) }, "Up one folder"))] : []),
      ...d.dirs.map((n) => el("li", {}, el("button", { type: "button", onclick: () => openDir(join(d.path, n)) }, n))));
    $("dirs").scrollTop = 0;
    return true;
  } catch (e) { note("pickNote", e.message, true); return false; }
}
const join = (a, b) => { const s = a.includes("\\") ? "\\" : "/"; return a.endsWith(s) ? a + b : a + s + b; };
async function pickFolders(title, start) {
  // The Windows folder window. The one built into this page is only a backup.
  try { return (await call("pick", { title, start: start || "", several: true })).paths || []; } catch { /* use the backup */ }
  const p = await pageFolder(title, start);
  return p ? [p] : [];
}
async function pickFolder(title, start) {
  try { return (await call("pick", { title, start: start || "" })).paths?.[0] || null; } catch { /* use the backup */ }
  return pageFolder(title, start);
}
async function pageFolder(title, start) {
  $("pickTitle").textContent = title;
  $("dirs").replaceChildren();
  $("picker").showModal();
  if (!(await openDir(start || ""))) await openDir("");
  return new Promise((r) => (pickDone = r));
}
$("pickOpen").onclick = () => openDir($("pickPath").value);
$("pickForm").onsubmit = (e) => { e.preventDefault(); openDir($("pickPath").value); };
$("pickUse").onclick = async () => { const p = $("pickPath").value; if (await openDir(p)) { $("picker").close(); pickDone($("pickPath").value); } };
$("pickCancel").onclick = () => $("picker").close();
$("picker").onclose = () => setTimeout(() => pickDone && pickDone(null), 0);

/* Rename */
let rows = [], moved = new Map(), found = {}, picks = {}, plans = {}, off = new Set(), on = new Set(), planNo = 0;
const reCode = /s\d{1,4}[\s._-]*e\d{1,4}(?:-?e?\d{1,3}(?!\d|p))*|\b\d{1,2}x\d{2,3}(?:-\d{2,3})*\b|\b(?:19|20)\d\d[ ._-]\d\d[ ._-]\d\d\b/i;
function lit(name) {
  const m = name.match(reCode);
  return m ? [name.slice(0, m.index), el("span", { className: "code" }, m[0]), name.slice(m.index + m[0].length)] : [name];
}

$("addForm").onsubmit = (e) => { e.preventDefault(); add([$("path").value]); };
$("browse").onclick = async () => { const p = await pickFolders("Choose folders to rename. Hold Ctrl to pick several.", S.lastFolder); if (p.length) add(p); };
$("clear").onclick = () => { planNo++; rows = []; dirs = []; keep = {}; verdicts.clear(); offDirs.clear(); moved.clear(); found = {}; picks = {}; plans = {}; off.clear(); on.clear(); view = S.view || "all"; note("scanNote", ""); draw(); };

async function add(paths) {
  if (!paths[0]?.trim()) return note("scanNote", "Paste a folder, or press Browse to find one.", true);
  const btn = $("addForm").querySelector(".main");
  await busy(btn, () => loading(paths.length > 1 ? `Reading ${paths.length} folders` : "Reading the folder", async () => {
    note("scanNote", "");
    try {
      const r = await call("scan", { paths });
      const have = new Set(rows.map((x) => x.path));
      const fresh = r.items.filter((x) => !have.has(x.path));
      rows.push(...fresh);
      if (r.items.length) $("path").value = "";
      draw();
      const read = `Read ${plural(r.items.length, "file")} in ${secs(r.ms)}.`;
      if (r.failed.length) note("scanNote", `${read} Couldn't open: ${r.failed.join("; ")}`, true);
      else if (!r.items.length) return note("scanNote", "No video, subtitle or music files there.", true);
      const t = performance.now();
      const errors = await lookupAll(fresh);
      await replan();
      if (errors.size) note("scanNote", `${read} ${[...errors].join(" ")}`, true);
      else if (!r.failed.length) { readTook = `${read} Lookups took ${secs(performance.now() - t)}.`; note("scanNote", ""); drawFolders(); }
    } catch (e) { note("scanNote", e.message, true); }
  }));
}

const site = { tvdb: "TheTVDB", tmdb: "TheMovieDB", tvmaze: "TVmaze", anidb: "AniDB", omdb: "OMDb", youtube: "YouTube playlists" };
let fits = {};
// Episodes picked by hand belong to one list, so a different list starts fresh.
const unfix = (group) => rows.forEach((r) => { if (r.group === group) delete r.fixed; });
async function lookup(group, kind, name, year) {
  delete picks[group]; delete fits[group]; unfix(group);
  if (kind === "movie") {
    if (S.source === "filebot") return;
    found[group] = await call("search", { name, year });
    const best = found[group].find((c) => c.close);
    if (best) picks[group] = best;
    return;
  }
  const m = await call("match", { name, year, items: rows.filter((r) => r.group === group) });
  found[group] = m.list;
  fits[group] = m.fits;
  if (m.best >= 0) picks[group] = m.list[m.best];
  if (m.problems.length) throw new Error(m.problems.join(" "));
}
// why says which episode list was chosen and how it compares.
function why(group, extra = "") {
  const p = picks[group], f = fits[group];
  if (!p || !f?.length) return null;
  if (p.source === "youtube") {
    const y = f.find((x) => x.source === "youtube");
    return el("p", { className: "why2" }, `Using the season playlists on YouTube. ${y ? `Matched ${y.found.toLocaleString()} of ${plural(y.total, "file")} by title. ` : ""}`,
      el("button", { className: "link", onclick: async () => { const r = rows.find((x) => x.group === group); await call("ytseasons", { show: r.show }); await relookOne(group, r); } }, "Stop using them"));
  }
  const mine = f.find((x) => x.source === p.source && x.id === p.id);
  if (!mine) return el("p", { className: "why2" }, `Using ${site[p.source]}, picked by you.${extra}`);
  const titled = mine.named;
  const say = (x) => (titled ? `${site[x.source]} matches ${x.agree.toLocaleString()} of ${titled.toLocaleString()} titles` : `${site[x.source]} has ${x.found.toLocaleString()} of ${plural(x.total, "file")}`);
  // The other sites' scores are on hover, to keep this to one line.
  return el("p", { className: "why2", title: f.map(say).join("\n") }, `${S.source === "auto" && f[0] === mine && f.length > 1 ? "Best fit: " : ""}${say(mine)}.${extra}`);
}

async function relookOne(group, r) {
  try { await lookup(group, "show", r.show, r.year); note("scanNote", ""); } catch (e) { note("scanNote", e.message, true); }
  replan();
}
// usePlaylists numbers a show by the creator's season playlists.
async function usePlaylists(group, show, link) {
  note("scanNote", "Reading the season playlists from YouTube. This can take a minute…");
  try {
    const y = await call("ytseasons", { show, link, items: rows.filter((r) => r.group === group) });
    found[group] = [y, ...(found[group] || []).filter((c) => c.source !== "youtube")];
    fits[group] = [y, ...(fits[group] || []).filter((c) => c.source !== "youtube")];
    picks[group] = y;
    note("scanNote", "");
  } catch (e) { note("scanNote", e.message, true); }
  replan();
}

// Season folders to rename, and the ones unticked by hand.
let dirs = [];
const offDirs = new Set();
// Only folders with something still on the list, so clearing or removing files takes them off too.
const liveDirs = () => (S.mode === "folders" ? [] : dirs.filter((d) => rows.some((r) => within(r.path, d.from) || within(plans[r.path]?.to || "", d.from))));
const chosenDirs = () => liveDirs().filter((d) => d.to && !offDirs.has(d.from));
const within = (p, dir) => p === dir || (p.startsWith(dir) && /[\\/]/.test(p[dir.length]));
// goAlong updates the list after folders were renamed, so its files are still found.
function goAlong(done) {
  for (const d of done) {
    const on2 = (p) => (within(p, d.from) ? d.to + p.slice(d.from.length) : p);
    for (const r of rows) { r.path = on2(r.path); r.dir = on2(r.dir); r.root = on2(r.root); }
    for (const set of [off, on]) for (const p of [...set]) if (on2(p) !== p) { set.delete(p); set.add(on2(p)); }
  }
}
function dirRow(d) {
  const tick = el("input", { type: "checkbox", "aria-label": "Rename the folder " + base(d.from), disabled: !d.to, checked: !!d.to && !offDirs.has(d.from), onchange: () => { tick.checked ? offDirs.delete(d.from) : offDirs.add(d.from); count(); } });
  return el("div", { className: "row" }, tick, el("div", { className: "old", title: d.from }, base(d.from)), el("div", { className: "new" }, d.to ? el("span", { className: "name" }, base(d.to)) : "Stays as it is", d.note || d.error ? el("span", { className: "why" }, d.error || d.note) : null));
}
function dirSet() {
  const shown = liveDirs().filter((d) => view === "all" || (view === "rename") === !!d.to);
  if (!shown.length) return [];
  const can = shown.filter((d) => d.to);
  const all = el("input", { type: "checkbox", "aria-label": "Select every folder", disabled: !can.length, checked: can.length > 0 && can.every((d) => !offDirs.has(d.from)), onchange: () => { can.forEach((d) => (all.checked ? offDirs.delete(d.from) : offDirs.add(d.from))); draw(); } });
  return [el("section", { className: "set" }, el("div", { className: "sethead" }, all, el("h2", {}, "Season folders"), el("span", { className: "count" }, plural(shown.length, "folder"))), ...shown.map(dirRow))];
}
/* Two copies of an episode: compare them, and keep the better one */
let keep = {}, verdicts = new Map();
const pairKey = (p) => [p.path, p.rival].sort().join("|");
// settle goes with the comparison where it's clear, unless you've chosen.
function settlePairs() {
  let changed = false;
  for (const p of Object.values(plans)) {
    const v = p.rival && verdicts.get(pairKey(p));
    if (v?.sure && ![p.path, p.rival].includes(keep[p.pair])) { keep[p.pair] = v.better; changed = true; }
  }
  return changed;
}
async function judgePairs(no) {
  if (settlePairs()) return replan();
  const todo = [...new Map(Object.values(plans).filter((p) => p.rival && !verdicts.has(pairKey(p))).map((p) => [pairKey(p), p])).values()];
  if (!todo.length) return;
  const total = todo.length;
  let done = 0;
  const say = () => note("scanNote", `Comparing copies to find the better one, ${done} of ${total} done…`);
  say();
  const next = async () => {
    for (let p; no === planNo && (p = todo.pop());) {
      // The one that already has the name goes first, since it wins a tie.
      const [a, b] = p.path.toLowerCase() === p.pair ? [p.path, p.rival] : [p.rival, p.path];
      let v;
      try { v = await call("compare", { a, b }); } catch (e) { v = { why: e.message }; }
      verdicts.set(pairKey(p), v);
      done++;
      if (no === planNo) say();
    }
  };
  await Promise.all([next(), next(), next()]);
  if (no !== planNo) return;
  note("scanNote", "");
  settlePairs() ? replan() : draw();
}
const dupesName = () => base(S.dupes || "") || "Spool duplicates";
function pairNote(r, p) {
  const v = verdicts.get(pairKey(p));
  if (!v) return el("span", { className: "why calm" }, "Comparing it with the other copy…");
  const me = v.a?.path === p.path ? v.a : v.b, it = me === v.a ? v.b : v.a, kept = keep[p.pair];
  const choose = (path) => () => { keep[p.pair] = path; off.delete(r.path); replan(); };
  const where = p.rival.split(/[\\/]/).slice(-2, -1)[0];
  return el("div", { className: "pair" },
    me ? el("span", {}, `This copy: ${me.say}`) : null,
    it ? el("span", {}, `Other copy, in ${where}: ${it.say}`) : null,
    el("span", { className: kept ? "good" : "why" }, kept ? `${kept === p.path ? "Keeping this one" : "Keeping the other one"}. ${kept === v.better ? `${v.why}.` : "Picked by you."}${kept === p.path ? "" : ` This one moves to ${dupesName()}.`}${kept === p.path && p.first ? ` The other moves to ${dupesName()}.` : ""}` : `${v.why}.${v.better ? ` The better one is probably ${v.better === p.path ? "this one" : "the other one"}.` : ""}`),
    el("span", { className: "acts" }, kept !== p.path ? el("button", { className: "link flush", onclick: choose(p.path) }, "Keep this one") : null, kept !== p.rival ? el("button", { className: "link flush", onclick: choose(p.rival) }, "Keep the other one") : null));
}
async function replan() {
  const no = ++planNo;
  if (!rows.length) { dirs = []; return draw(); }
  const lib = S.mode === "folders";
  if (lib && !S.library) { plans = {}; draw(); return note("scanNote", "Choose the library folder at the bottom to see new names.", true); }
  try {
    const r = await loading("Working out the new names", () => call("plan", { lift: !lib && !!S.seasonDirs, shelf: S.seasonDirs, keep, rows, picks, mode: S.mode, library: S.library, show: lib ? S.showTree : S.showFmt, movie: lib ? S.movieTree : S.movieFmt, music: lib ? S.musicTree : S.musicFmt, saved: S.source === "filebot" }));
    if (no !== planNo) return;
    const now = Object.fromEntries(r.map((p) => [p.path, p]));
    const files = rows.filter((x) => x.kind === "show").map((x) => ({ dir: ["ready", "same"].includes(now[x.path]?.status) && now[x.path].to ? now[x.path].to.replace(/[\\/][^\\/]*$/, "") : x.dir, show: picks[x.group]?.name || x.show, season: ["ready", "same"].includes(now[x.path]?.status) ? now[x.path].season : x.season }));
    const d = !lib && S.seasonDirs && files.length ? await call("folders", { files, style: S.seasonDirs }) : [];
    if (no !== planNo) return;
    plans = now; dirs = d;
    judgePairs(no);
  } catch (e) { note("scanNote", e.message, true); }
  draw();
}
// Files with a doubtful title only go ahead when ticked by hand.
const ticked = (r) => { const s = plans[r.path]?.status; return s === "ready" ? !off.has(r.path) : s === "doubt" && on.has(r.path); };
const chosen = () => rows.filter(ticked);
const needsLook = (r) => !["ready", "same"].includes(plans[r.path]?.status) || plans[r.path].guess || r.error;
// The list can show every file, only what will be renamed, or only what needs a look.
let view = "";
const inView = (r, v = view) => v === "all" || (!plans[r.path] ? false : v === "look" ? needsLook(r) : plans[r.path].status === "ready" || on.has(r.path));
// The folders you added stay folded up behind one button.
let foldersOpen = false, readTook = "";
// rootState counts what each folder you added still needs.
function rootState() {
  const roots = new Map();
  for (const r of rows) {
    if (!roots.has(r.root)) roots.set(r.root, { all: 0, known: 0, rename: 0, same: 0, look: 0, dirs: 0 });
    const n = roots.get(r.root), p = plans[r.path];
    n.all++;
    if (!p) continue;
    n.known++;
    p.status === "ready" ? n.rename++ : p.status === "same" ? n.same++ : n.look++;
  }
  for (const d of dirs) if (d.to) for (const [root, n] of roots) if (d.from === root || d.from.startsWith(join(root, ""))) n.dirs++;
  for (const n of roots.values()) n.done = n.known === n.all && n.same === n.all && !n.dirs;
  return roots;
}
function rootSay(n) {
  if (n.known < n.all) return el("span", { className: "tag" }, plural(n.all, "file"));
  if (n.done) return el("span", { className: "tag good" }, n.all === 1 ? "✓ Its 1 file is already right" : `✓ All ${n.all.toLocaleString()} files already right`);
  const move = [n.rename && plural(n.rename, "file"), n.dirs && plural(n.dirs, "folder")].filter(Boolean).join(" and ");
  const say = [move && `${move} to rename`, n.look && `${n.look.toLocaleString()} to look at`, n.same && `${n.same.toLocaleString()} already right`].filter(Boolean);
  return el("span", { className: "tag" }, say.join(", "));
}
function drawFolders() {
  const roots = rootState();
  const btn = $("foldersBtn"), list = [...roots].sort((a, b) => base(a[0]).localeCompare(base(b[0]), undefined, { numeric: true }));
  btn.textContent = list.length === 1 ? base(list[0][0]) || list[0][0] : plural(list.length, "folder") + (list.some(([, n]) => n.done) ? `, ${list.filter(([, n]) => n.done).length.toLocaleString()} done` : "");
  btn.title = readTook;
  btn.setAttribute("aria-expanded", String(foldersOpen));
  $("folders").hidden = !foldersOpen || !list.length;
  $("folders").replaceChildren(...list.map(([p, n]) => el("li", { title: p }, el("span", {}, base(p) || p), rootSay(n),
    el("button", { type: "button", className: "link", "aria-label": `Remove ${base(p)} from the list`, onclick: () => { rows = rows.filter((r) => r.root !== p); draw(); replan(); } }, "Remove"))));
  const n = { all: rows.length, rename: rows.filter((r) => inView(r, "rename")).length, look: rows.filter((r) => inView(r, "look")).length };
  const say = { all: "Every file", rename: "Only what will be renamed", look: "Only what needs a look" };
  for (const o of $("view").options) o.textContent = `${say[o.value]}, ${n[o.value].toLocaleString()}`;
  $("view").value = view;
}
new ResizeObserver(() => $("rename").style.setProperty("--top", $("top").offsetHeight + "px")).observe($("top"));
$("foldersBtn").onclick = () => { foldersOpen = !foldersOpen; drawFolders(); if (foldersOpen) $("rename").scrollTop = 0; };
$("view").onchange = async () => {
  view = $("view").value;
  draw(); $("rename").scrollTop = 0;
  if (view !== "look") await save({ view }); // remembered for next time
};
const needs = { tvdb: ["hasTvdb", "tvdbKey"], tmdb: ["hasTmdb", "tmdbKey"], omdb: ["hasOmdb", "omdbKey"], anidb: ["hasAnidb", "anidbClient"], sound: ["hasAcoustid", "acoustidKey"] };
// hasKey sends you to Settings if a source still needs its key.
function hasKey(v) {
  if (!needs[v] || S[needs[v][0]]) return true;
  show("settings");
  $("setForm")[needs[v][1]].focus();
  note("setNote", v === "sound" ? "Add an AcoustID key to match songs by sound." : `Add ${v === "anidb" ? "an AniDB client name" : `a key for ${site[v]}`} to use it.`);
  return false;
}
$("source").onchange = async () => {
  const v = $("source").value;
  if (!hasKey(v)) return void ($("source").value = S.source);
  await save({ episodeSource: v });
  relook();
};
$("movieSource").onchange = async () => {
  const v = $("movieSource").value;
  if (!hasKey(v)) return void ($("movieSource").value = S.movieSource);
  await save({ movieSource: v });
  relook();
};
// lookupAll finds names for these rows: shows and movies online, music from its tags.
async function lookupAll(list) {
  const errors = new Set(), fail = (e) => errors.add(e.message);
  if (S.source === "filebot") {
    const ask = list.filter((r) => r.kind !== "music");
    if (ask.length) {
      const saved = await working("Checking", ask.length, () => call("saved", { paths: ask.map((r) => r.path) })).catch(fail);
      for (const r of ask) if (saved?.[r.path]) {
        r.known = saved[r.path];
        r.orig ??= { kind: r.kind, group: r.group, show: r.show };
        Object.assign(r, { kind: r.known.kind, show: r.known.name, group: `${r.known.kind}:${r.known.name.toLowerCase()}` });
      }
    }
  } else {
    const groups = new Map(list.filter((x) => x.group && x.kind !== "music" && !found[x.group]).map((x) => [x.group, x]));
    let done = 0;
    const say = (name) => loadSay("Looking up names", groups.size > 1 ? `${done} of ${groups.size}${name ? `, ${name}` : ""}` : name, done, groups.size);
    if (groups.size) say(groups.size > 1 ? "" : [...groups.values()][0].show);
    await Promise.all([...groups.values()].map((x) => lookup(x.group, x.kind, x.show, x.year).catch(fail).finally(() => { done++; say(x.show); })));
  }
  const songs = list.filter((r) => r.kind === "music" && !r.track);
  if (songs.length) loadSay("Reading song tags", plural(songs.length, "file"));
  await readMusic(songs, false).catch(fail);
  return errors;
}

let bySound = false;
async function readMusic(list, sound) {
  if (!list.length) return;
  const go = () => call("music", { paths: list.map((r) => r.path), sound });
  const got = await (sound ? working("Listening to", list.length, go) : go());
  for (const r of list) r.track = got[r.path];
}

// relook repeats every lookup, after the source or a key changes.
async function relook() {
  if (!rows.length) return;
  found = {}; picks = {}; fits = {}; on.clear();
  for (const r of rows) { delete r.known; if (r.orig) { Object.assign(r, r.orig); delete r.orig; } }
  note("scanNote", "");
  await loading("Looking up names", async () => {
    const errors = await lookupAll(rows);
    note("scanNote", [...errors].join(" "), true);
    await replan();
  });
}

function draw() {
  $("empty").hidden = rows.length > 0;
  drawPats();
  $("dirsPick").hidden = S.mode === "folders" || !rows.some((r) => r.kind === "show");
  $("foot").hidden = $("clear").hidden = rows.length === 0;
  $("tools").hidden = rows.length === 0;
  drawFolders();
  $("movieFrom").hidden = !rows.some((r) => r.kind === "movie");
  const sets = new Map();
  for (const r of rows) {
    if (!inView(r)) continue;
    const k = r.kind === "show" ? r.group : r.kind;
    if (!sets.has(k)) sets.set(k, []);
    sets.get(k).push(r);
  }
  for (const l of sets.values()) l.sort((a, b) => a.season - b.season || (a.eps[0] || a.abs) - (b.eps[0] || b.abs) || a.name.localeCompare(b.name));
  const order = [...sets].sort((a, b) => rank(a[0]) - rank(b[0]));
  $("list").replaceChildren(...dirSet(), ...order.map(([k, list]) => el("section", { className: "set" }, head(k, list), ...list.map(row))));
  if (rows.length && !$("list").children.length && rows.every((r) => plans[r.path])) $("list").append(el("p", { className: "note nothing" }, view === "rename" ? "Nothing here needs renaming. " : "Nothing needs a look. ", el("button", { className: "link", onclick: () => { view = "all"; draw(); } }, "Show every file")));
  // With finished files hidden, say which folders have nothing left to do.
  const done = view === "rename" && $("list").querySelector(".set") ? [...rootState()].filter(([, n]) => n.done).map(([p]) => base(p) || p) : [];
  if (done.length) $("list").prepend(el("p", { className: "note alright good" }, `✓ Already right, nothing to rename: ${done.sort((a, b) => a.localeCompare(b, undefined, { numeric: true })).slice(0, 12).join(", ")}${done.length > 12 ? ` and ${done.length - 12} more` : ""}`));
  count();
}
const rank = (k) => ({ movie: 1, music: 2, unknown: 3 })[k] || 0;
const title = (c) => `${c.name}${c.year || c.country ? ` (${[c.year || "", c.country].filter(Boolean).join(", ")})` : ""}`;
const titleIn = (c, group) => title(c) + (new Set(found[group].map((x) => x.source)).size > 1 ? ` on ${site[c.source]}` : "");

function options(group) {
  const s = el("select", { "aria-label": "Match", onchange: () => { unfix(group); if (s.value === "") delete picks[group]; else picks[group] = found[group][s.value]; replan(); } },
    el("option", { value: "", selected: !picks[group] }, "Best guess from the file name"),
    ...found[group].map((c, i) => el("option", { value: i, selected: picks[group] === c }, titleIn(c, group))));
  return s;
}

function head(k, list) {
  const ready = list.filter((r) => plans[r.path]?.status === "ready").length;
  const same = list.filter((r) => plans[r.path]?.status === "same").length;
  const doubt = list.filter((r) => plans[r.path]?.status === "doubt");
  const moved = list.filter((r) => plans[r.path]?.moved && plans[r.path].status === "ready").length;
  const guessed = list.filter((r) => plans[r.path]?.guess).length;
  const allDoubt = doubt.length > 0 && doubt.every((r) => on.has(r.path));
  const all = el("input", { type: "checkbox", "aria-label": "Select every file in this group", checked: ready > 0 && list.every((r) => !off.has(r.path)), disabled: !ready,
    onchange: () => { list.forEach((r) => (all.checked ? off.delete(r.path) : off.add(r.path))); draw(); } });
  const n = el("span", { className: "count" }, `${plural(list.length, "file")}${same ? `, ${same} already right` : ""}`);
  if (k === "music") {
    const how = el("select", { "aria-label": "How to name songs", onchange: async () => {
      const sound = how.value === "sound";
      if (sound && !hasKey("sound")) return void (how.value = "tags");
      try { await readMusic(rows.filter((r) => r.kind === "music"), sound); bySound = sound; note("scanNote", ""); } catch (e) { note("scanNote", e.message, true); }
      replan();
    } }, el("option", { value: "tags", selected: !bySound }, "Use the tags in each file"), el("option", { value: "sound", selected: bySound }, "Match by sound, AcoustID"));
    return el("div", { className: "sethead" }, all, el("h2", {}, "Music"), how, n);
  }
  if (k === "movie" || k === "unknown") return el("div", { className: "sethead" }, all, el("h2", {}, k === "movie" ? "Movies" : "Left as they are"), n);
  const f = list[0], opts = found[k];
  const box = el("input", { value: f.show, "aria-label": "Show name to search for" });
  const again = el("form", { onsubmit: async (e) => {
    e.preventDefault();
    try { await lookup(k, "show", box.value, 0); f.asked = box.value; await replan(); if (!found[k].length) note("scanNote", `No show called "${box.value}" was found.`, true); } catch (x) { note("scanNote", x.message, true); }
  } }, box, el("button", {}, "Search"));
  again.hidden = !!opts?.length || !opts;
  const link = el("input", { placeholder: "Paste the channel or playlist link", "aria-label": "YouTube channel or playlist link", spellcheck: false });
  const tube = el("form", { className: "tube", hidden: true, onsubmit: (e) => { e.preventDefault(); if (link.value.trim()) busy(e.target.querySelector("button"), () => usePlaylists(k, f.show, link.value)); } }, link, el("button", {}, "Use these seasons"));
  return el("div", { className: "sethead" }, all, el("h2", {}, picks[k]?.name || f.show),
    opts?.length ? options(k) : null,
    again, opts?.length ? el("button", { className: "link", onclick: (e) => { again.hidden = false; e.target.hidden = true; box.focus(); box.select(); } }, "Different show?") : null,
    opts && picks[k]?.source !== "youtube" ? el("button", { className: "link", onclick: (e) => { tube.hidden = false; e.target.hidden = true; link.focus(); } }, "Use YouTube playlists") : null, n, tube, why(k, (moved ? ` ${plural(moved, "file")} ${moved === 1 ? "gets" : "get"} a new episode number to match.` : "") + (guessed ? ` ${plural(guessed, "file")} ${guessed === 1 ? "uses" : "use"} a best guess.` : "")), f.known ? el("p", { className: "why2" }, "Using what FileBot saved in these files.") : null,
    !picks[k] && !f.known && S.source !== "filebot" ? el("p", { className: "why2" }, opts && !opts.length ? "No site has this show, so these are best guesses from the file names." : "These are best guesses from the file names.") : null,
    doubt.length ? el("p", { className: "warn" }, `${plural(doubt.length, "file")} ${doubt.length === 1 ? "doesn't" : "don't"} fit this episode list, ${allDoubt ? "but" : "so"} ${doubt.length === 1 ? "it's" : "they're"} ${allDoubt ? "" : "not "}ticked. `,
      el("button", { className: "link", onclick: () => { doubt.forEach((r) => (allDoubt ? on.delete(r.path) : on.add(r.path))); draw(); } }, `${allDoubt ? "Untick" : "Tick"} ${doubt.length === 1 ? "it" : "them"}${allDoubt ? "" : " anyway"}`)) : null);
}

function row(r) {
  const p = plans[r.path] || {};
  const tick = el("input", { type: "checkbox", "aria-label": "Rename " + r.name, disabled: p.status !== "ready" && p.status !== "doubt", checked: ticked(r),
    onchange: () => { if (p.status === "doubt") tick.checked ? on.add(r.path) : on.delete(r.path); else tick.checked ? off.delete(r.path) : off.add(r.path); count(); } });
  const cell = el("div", { className: "new" });
  const text = p.rel || "";
  const edit = () => {
    const stem = (p.to ? p.rel.split(/[\\/]/).pop() : r.name).slice(0, -r.ext.length || undefined);
    const box = el("input", { value: r.newName || stem, "aria-label": "New name" });
    let over = false;
    const end = (save) => { if (over) return; over = true; if (save && box.value.trim() && box.value.trim() !== stem) nameByHand(r, box.value.trim(), cell.parentElement); else cell.parentElement.replaceWith(row(r)); };
    box.onkeydown = (e) => { if (e.key === "Enter") end(true); if (e.key === "Escape") end(false); };
    box.onblur = () => end(true);
    cell.replaceChildren(box); box.focus(); box.select();
  };
  if (p.status === "same") cell.append(el("span", { className: "tag" }, "Already right"));
  else if (p.to) cell.append(el("button", { className: "name", title: "Click to change", onclick: edit }, ...lit(text)));
  else if (p.status) cell.append(el("button", { className: "link flush", onclick: edit }, "Type a name"));
  if (p.rival) cell.append(pairNote(r, p));
  if ((p.note && !(p.rival && p.status === "clash")) || r.error) cell.append(el("span", { className: "why" + (p.status === "ready" && !r.error ? " calm" : "") }, r.error || p.note));
  if (r.kind === "show" && picks[r.group] && picks[r.group].source !== "youtube" && !p.aside && !r.newName && !r.known && (r.fixed || p.guess || (p.moved && r.part) || !["ready", "same"].includes(p.status))) {
    cell.append(el("button", { className: "link flush pick", onclick: (e) => pickEpisode(r, e.target) }, r.fixed ? "Pick another episode" : "Pick the episode"));
  }
  if (r.kind === "movie" && found[r.group]?.length && (found[r.group].length > 1 || !picks[r.group])) cell.append(options(r.group));
  return el("div", { className: "row " + (p.status || "") }, tick, el("div", { className: "old", title: r.path }, ...lit(r.name)), cell);
}

// pickEpisode swaps the link for a list of every episode, the file's own season first.
async function pickEpisode(r, btn) {
  let eps;
  btn.disabled = true;
  try { eps = await call("guide", picks[r.group]); } catch (e) { btn.disabled = false; return toast(e.message); }
  const code = (e) => `S${two(e.season)}E${two(e.number)}`;
  const used = new Set(rows.filter((x) => x !== r && x.group === r.group && ["ready", "same"].includes(plans[x.path]?.status)).flatMap((x) => { const m = (plans[x.path].is || "").split(/-?E/); return m.slice(1).map((n) => `${m[0]}E${n}`); }));
  const seasons = [...new Set(eps.map((e) => e.season))].sort((a, b) => (b === r.season) - (a === r.season) || (b === 0) - (a === 0) || a - b);
  const s = el("select", { "aria-label": "Episode for " + r.name, onchange: () => {
    if (s.value === "auto") delete r.fixed; else r.fixed = s.value.split("x").map(Number);
    off.delete(r.path); on.delete(r.path); replan();
  } }, el("option", { value: "", disabled: true, selected: true }, "Which episode is it?"), r.fixed ? el("option", { value: "auto" }, "Let Spool decide") : null,
    ...seasons.map((n) => el("optgroup", { label: n ? `Season ${n}` : "Specials" }, ...eps.filter((e) => e.season === n).map((e) => el("option", { value: `${e.season}x${e.number}` }, `${code(e)} - ${e.name}${used.has(code(e)) ? "  (you have this)" : ""}`)))));
  btn.replaceWith(s); s.focus();
  try { s.showPicker(); } catch { /* it still opens with a click */ }
}

// nameByHand shows a typed name at once, then checks only that file in the background.
async function nameByHand(r, name, line) {
  r.newName = name;
  off.delete(r.path);
  plans[r.path] = { path: r.path, to: join(r.dir, name + r.ext), rel: name + r.ext, status: "ready", note: "" };
  const redraw = () => { const next = row(r); line.replaceWith(next); line = next; drawFolders(); count(); };
  redraw();
  try {
    const [p] = await call("plan", { lift: S.mode !== "folders" && !!S.seasonDirs, shelf: S.seasonDirs, rows: [r], picks: {}, mode: S.mode, library: S.library, show: S.showFmt, movie: S.movieFmt });
    if (r.newName !== name) return;
    const same = p.to.toLowerCase();
    if (p.status === "ready" && rows.some((x) => x !== r && plans[x.path]?.to?.toLowerCase() === same)) Object.assign(p, { status: "clash", note: "Two of your files would get this name" });
    plans[r.path] = p;
    if (line.isConnected && !line.querySelector(".new input")) redraw();
  } catch (e) { note("scanNote", e.message, true); }
}

function count() {
  const n = chosen().reduce((a, r) => a + 1 + (plans[r.path].with?.length || 0) + (plans[r.path].first?.length || 0), 0);
  const f = chosenDirs().length;
  $("go").textContent = n || f ? `Rename ${[n && plural(n, "file"), f && plural(f, "folder")].filter(Boolean).join(" and ")}` : "Nothing to rename";
  $("go").disabled = !n && !f;
}

// sure asks before replacing titles that disagree with the episode list.
function sure(odd, all) {
  $("sureText").textContent = `${plural(odd, "file")} already ${odd === 1 ? "has" : "have"} a different title`;
  $("sureAll").textContent = `Rename all ${all.toLocaleString()} anyway`;
  $("sure").returnValue = "";
  $("sure").showModal();
  return new Promise((r) => ($("sure").onclose = () => r($("sure").returnValue === "yes")));
}

// dupesReady makes sure there's a folder for the copies that aren't kept, and asks if not.
async function dupesReady(r) {
  const p = plans[r.path], d = await call("dupes", { from: p.aside ? r.path : p.first[0].from });
  if (d.set && d.here) return true;
  $("dupesWhy").textContent = d.set ? "Spool can't find the duplicates folder in Settings. Its drive may be off, or the folder was moved or deleted." : "Some episodes have two copies. The better one stays, and the other goes to this folder. Nothing is deleted.";
  $("dupesWhere").textContent = d.path;
  $("dupesYes").textContent = d.set ? "Make it again" : "Use this folder";
  const path = await new Promise((done) => {
    let pick = "";
    $("dupesNo").onclick = () => $("dupesAsk").close();
    $("dupesYes").onclick = () => { pick = d.path; $("dupesAsk").close(); };
    $("dupesOther").onclick = async () => { const x = await pickFolder("Choose a folder for duplicates", d.path.replace(/[\\/][^\\/]*$/, "")); if (x) { pick = x; $("dupesAsk").close(); } };
    $("dupesAsk").onclose = () => done(pick);
    $("dupesAsk").showModal(); $("dupesYes").focus();
  });
  if (!path) return false;
  try { S = await call("setdupes", { path }); drawState(); } catch (e) { note("scanNote", e.message, true); return false; }
  await replan(); // the new names point at the folder that was picked
  return true;
}
$("go").onclick = async () => {
  const list = chosen(), odd = list.filter((r) => plans[r.path].status === "doubt").length;
  if (odd && !(await sure(odd, list.length))) return;
  const spare = list.find((r) => plans[r.path].aside || plans[r.path].first);
  if (spare && !(await dupesReady(spare))) return;
  const moves = list.flatMap((r) => { const p = plans[r.path]; return [...(p.first || []), { from: r.path, to: p.to, aside: !!p.aside }, ...(p.with || []).map((m) => ({ ...m, aside: !!p.aside }))]; });
  const folders = chosenDirs().map((d) => ({ from: d.from, to: d.to }));
  try {
    const b = await working("Renaming", moves.length + folders.length, () => call("rename", { folders, moves }));
    const bad = Object.fromEntries(b.moves.filter((m) => m.error).map((m) => [m.from, m.error]));
    const ok = b.moves.length - Object.keys(bad).length;
    const gone = new Set(b.moves.filter((m) => !m.error).map((m) => m.from));
    rows.filter((r) => gone.has(r.path)).forEach((r) => moved.set(r.path, r));
    rows = rows.filter((r) => !gone.has(r.path));
    rows.forEach((r) => (r.error = bad[r.path] ? "Not renamed: " + bad[r.path] : ""));
    note("scanNote", ok < b.moves.length ? `${plural(b.moves.length - ok, "file")} couldn't be renamed. The reason is next to each one.` : "", ok < b.moves.length);
    const went = (b.folders || []).filter((f) => !f.error), stuck = (b.folders || []).filter((f) => f.error);
    goAlong(went);
    const cleared = (b.gone || []).filter((d) => !d.why).length, kept = (b.gone || []).filter((d) => d.why);
    if (kept.length) note("scanNote", `Moved the episodes, but left ${plural(kept.length, "folder")} in place. ${base(kept[0].dir)}: ${kept[0].why}.`, true);
    if (stuck.length) note("scanNote", `Couldn't rename ${plural(stuck.length, "folder")}. ${base(stuck[0].from)}: ${stuck[0].error}.`, true);
    await replan();
    toast(`Renamed ${[ok && plural(ok, "file"), went.length && plural(went.length, "folder")].filter(Boolean).join(" and ") || "nothing"} in ${secs(b.ms)}.${cleared ? ` Removed ${plural(cleared, "empty folder")}.` : ""}`, ok || went.length ? "Undo" : "", () => undo([b.id], ok));
  } catch (e) { note("scanNote", e.message, true); }
  count();
};

function drawMode() {
  document.querySelectorAll("[name=mode]").forEach((r) => (r.checked = r.value === S.mode));
  $("library").hidden = S.mode !== "folders";
  $("library").textContent = S.library || "Choose library folder";
  drawPats();
  $("seasonDirs").value = S.seasonDirs;
}
$("seasonDirs").onchange = async () => { await save({ seasonDirs: $("seasonDirs").value }); await replan(); if (S.seasonDirs) $("rename").scrollTop = 0; };
async function save(change) { S = await call("settings", change); drawState(); }
document.querySelectorAll("[name=mode]").forEach((r) => (r.onchange = async () => { await save({ mode: r.value }); note("scanNote", ""); replan(); }));
$("library").onclick = async () => { const p = await pickFolder("Choose your library folder", S.library || S.lastFolder); if (p) { await save({ library: p }); note("scanNote", ""); replan(); } };

/* Naming styles, picked by example */
const samples = {
  show: { n: "Lantern Bay", y: "2019", s: "2", s00: "02", e: "1", e00: "01", s00e00: "S02E01", sxe: "2x01", t: "The Last Ferry", date: "2020-09-20" },
  movie: { n: "The Paper Rocket", y: "2021" },
  music: { n: "The Porch Owls", artist: "The Porch Owls", albumartist: "The Porch Owls", album: "Slow Rain", y: "2018", track: "11", disc: "1", t: "Paper Boats" },
};
const parts = {
  show: [["n", "Show name"], ["y", "Year"], ["s00e00", "S02E01"], ["sxe", "2x01"], ["s00", "Season number"], ["t", "Episode title"], ["date", "Air date"]],
  movie: [["n", "Movie name"], ["y", "Year"]],
  music: [["artist", "Artist"], ["albumartist", "Album artist"], ["album", "Album"], ["y", "Year"], ["disc", "Disc number"], ["track", "Track number"], ["t", "Song title"]],
};
// The first of each is the default.
const styles = {
  showFmt: ["{n} - {s00e00} - {t}", "{n} ({y}) - {s00e00} - {t}", "{n} - {sxe} - {t}", "{n} {s00e00} {t}", "{n} - {s00e00}", "{s00e00} - {t}"],
  showTree: ["{n} ({y})/Season {s00}/{n} ({y}) - {s00e00} - {t}", "{n}/Season {s00}/{n} - {s00e00} - {t}", "{n}/Season {s}/{n} - {s00e00} - {t}", "{n}/Season {s00}/{n} - {sxe} - {t}", "{n}/{n} - {s00e00} - {t}"],
  movieFmt: ["{n} ({y})", "{n} - {y}", "{n}"],
  movieTree: ["{n} ({y})/{n} ({y})", "Movies/{n} ({y})/{n} ({y})", "{n} ({y})", "{n}/{n}"],
  musicFmt: ["{track} - {artist} - {t}", "{track} - {t}", "{artist} - {t}", "{artist} - {album} - {track} - {t}"],
  musicTree: ["Music/{albumartist}/{album} ({y})/{track} - {t}", "{albumartist}/{album} ({y})/{track} - {t}", "{albumartist}/{album}/{track} - {t}", "{albumartist}/{album}/{track} - {artist} - {t}"],
};
const kindOf = (k) => k.replace(/Fmt|Tree/, "");
// example fills a style in the way rename.go does, for a made-up title.
const example = (k, style) => style.replace(/\{(\w+)\}/g, (_, x) => samples[kindOf(k)][x] || "").split(/[\\/]/)
  .map((p) => p.replace(/\(\)|\[\]/g, "").replace(/\s+/g, " ").replace(/( - )(- )+/g, " - ").replace(/^[ -]+|[ .-]+$/g, "")).filter(Boolean).join(" \\ ");
function fillStyles(sel, k) {
  const list = styles[k].includes(S[k]) ? styles[k] : [S[k], ...styles[k]];
  const say = (s) => example(k, s) + (!styles[k].includes(s) ? "  (yours)" : "");
  sel.replaceChildren(...list.map((s) => el("option", { value: s }, say(s))), el("option", { value: "own" }, "Make my own…"));
  sel.value = S[k];
  sel.onchange = async () => {
    const pick = sel.value === "own" ? await makeOwn(k) : sel.value;
    if (!pick) return void (sel.value = S[k]);
    try { await save({ [k]: pick }); sel.value = S[k]; replan(); } catch (e) { sel.value = S[k]; toast(e.message); }
  };
}
// drawPats shows a naming list for each kind of file waiting to be renamed.
function drawPats() {
  const has = new Set(rows.map((r) => r.kind)), end = S.mode === "folders" ? "Tree" : "Fmt";
  const want = [["show", "Show names"], ["movie", "Movie names"], ["music", "Song names"]].filter(([k]) => has.has(k)).map(([k, t]) => [k + end, t]);
  const now = want.map(([k]) => k + S[k]).join();
  if ($("pats").dataset.now === now) return; // leave an open list alone
  $("pats").dataset.now = now;
  $("pats").replaceChildren(...want.map(([k, t]) => { const s = el("select"); fillStyles(s, k); return el("label", { className: "pat" }, t, s); }));
}
function makeOwn(k) {
  const box = $("ownText"), kind = kindOf(k), tree = k.endsWith("Tree");
  const look = () => { const made = /\{\w+\}/.test(box.value) && [...box.value.matchAll(/\{(\w+)\}/g)].every((m) => m[1] in samples[kind]) ? example(k, box.value) : ""; $("ownLook").textContent = made || "Add at least one part"; $("ownSave").disabled = !made; };
  const put = (text) => { box.setRangeText(text, box.selectionStart, box.selectionEnd, "end"); box.focus(); look(); };
  $("ownParts").replaceChildren(...parts[kind].map(([x, t]) => el("button", { type: "button", onclick: () => put(`{${x}}`) }, t)), ...(tree ? [el("button", { type: "button", onclick: () => put("/") }, "New folder")] : []));
  box.value = S[k]; look(); box.oninput = look;
  return new Promise((done) => {
    let made = "";
    $("ownForm").onsubmit = (e) => { e.preventDefault(); made = box.value.trim(); $("own").close(); };
    $("ownCancel").onclick = () => $("own").close();
    $("own").onclose = () => done(made);
    $("own").showModal(); box.focus(); box.setSelectionRange(box.value.length, box.value.length);
  });
}

/* History */
async function undo(ids, total) {
  try {
    const back = await working("Putting back", total, () => call("undo", { ids })), m = back.moves;
    goAlong(back.folders);
    const bad = m.filter((x) => x.error).length;
    const have = new Set(rows.map((x) => x.path));
    for (const x of m) if (!x.error && moved.has(x.to) && !have.has(x.to)) rows.push(moved.get(x.to));
    replan();
    const what = [m.length - bad && plural(m.length - bad, "file"), back.folders.length && plural(back.folders.length, "folder")].filter(Boolean).join(" and ") || "nothing";
    toast(`Put back ${what}.${bad ? ` ${plural(bad, "file")} couldn't be put back.` : ""}`);
  } catch (e) { toast(e.message); }
  if (!$("history").hidden) drawHistory();
}
const base = (p) => p.split(/[\\/]/).pop();
let undoing = new Map(); // batches ticked in History, with how many files each holds
async function drawHistory() {
  const h = await call("history");
  const good = (b) => b.moves.filter((m) => !m.error).length;
  const dirsOf = (b) => (b.folders || []).filter((f) => !f.error).length;
  const open = h.filter((b) => !b.undone && (good(b) || dirsOf(b)));
  undoing = new Map([...undoing].filter(([id]) => open.some((b) => b.id === id)));
  const go = el("button", { className: "main", onclick: () => undo([...undoing.keys()], [...undoing.values()].reduce((a, n) => a + n, 0)) });
  const all = el("button", { onclick: () => { const full = undoing.size === open.length; undoing = new Map(full ? [] : open.map((b) => [b.id, good(b)])); ticks.forEach((t) => (t.checked = !full)); label(); } });
  const ticks = [];
  const label = () => {
    const files = [...undoing.values()].reduce((a, n) => a + n, 0);
    go.disabled = !undoing.size;
    go.textContent = undoing.size ? `Undo ${plural(undoing.size, "rename")}${files ? `, ${plural(files, "file")}` : ""}` : "Tick renames to undo";
    all.textContent = undoing.size === open.length ? "Untick all" : "Tick all";
  };
  label();
  const line = (b) => {
    const n = good(b), nd = dirsOf(b), can = !b.undone && (n || nd), all2 = [...(b.folders || []), ...b.moves];
    const tick = el("input", { type: "checkbox", "aria-label": "Select this rename", checked: undoing.has(b.id), disabled: !can, onclick: (e) => e.stopPropagation(), onchange: () => { tick.checked ? undoing.set(b.id, n) : undoing.delete(b.id); label(); } });
    if (can) ticks.push(tick);
    const from = [...new Set(b.moves.map((m) => m.from.split(/[\\/]/).slice(0, -1).pop()))];
    const d = el("details", {}, el("summary", {}, el("b", {}, new Date(b.when).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })),
      el("span", { className: "note" }, `${b.undone ? `${[b.moves.length && plural(b.moves.length, "file"), b.folders?.length && plural(b.folders.length, "folder")].filter(Boolean).join(" and ")}, undone` : `${[n && plural(n, "file"), nd && plural(nd, "folder")].filter(Boolean).join(" and ") || "0 files"} in ${secs(b.ms)}`}. ${all2.length ? base((b.moves[0] || all2[0]).to) : ""}${from.length > 1 ? ` and more, from ${from.length} folders` : b.moves.length > 1 ? " and more" : ""}`)));
    d.ontoggle = () => { if (d.open && d.children.length === 1) d.append(...all2.map((m) => el("div", { className: "move" }, el("span", {}, base(m.from)), el("span", {}, base(m.to), m.error && m.error !== "undone" ? el("span", { className: "bad" }, " " + m.error) : null)))); };
    return el("div", { className: "batch" }, tick, d);
  };
  $("batches").replaceChildren(...(h.length ? [open.length ? el("div", { className: "acts" }, go, open.length > 1 ? all : null) : null, ...h.map(line)].filter(Boolean)
    : [el("p", { className: "note" }, "Nothing renamed yet. Each rename shows up here, and you can undo it.")]));
}

/* YouTube */
let listing = null, jobs = new Map();
const length = (s) => { if (!s) return ""; const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(Math.floor(s % 60)).padStart(2, "0"); return h ? `${h}:${String(m).padStart(2, "0")}:${x}` : `${m}:${x}`; };
const two = (n) => String(n).padStart(2, "0");

const plain = (t) => t.toLowerCase().replace(/[^\p{L}\d]/gu, "");
const isName = (t) => !!t && !/^@|\/|youtube\.com|youtu\.be/i.test(t);
const tick = (c) => (c?.verified ? el("span", { className: "tick", role: "img", title: "Verified by YouTube", "aria-label": "Verified by YouTube" }, "✓") : null);
const fans = (n) => (n ? `${new Intl.NumberFormat("en", { notation: "compact", maximumSignificantDigits: 3 }).format(n)} subscribers` : "");

/* Channel suggestions while typing. Shows you follow appear at once; the rest come
   from a YouTube search, made only after a pause so each letter isn't a request. */
let nameTimer, nameStop, nameList = [], nameAt = -1;
const known = new Map(); // channels suggested so far, to fill the list while the next search runs
function hideNames() { clearTimeout(nameTimer); nameStop?.abort(); nameList = []; nameAt = -1; $("names").hidden = true; $("link").setAttribute("aria-expanded", "false"); $("link").removeAttribute("aria-activedescendant"); }
function drawNames(looking) {
  const row = (c, i) => el("li", { id: "name" + i, role: "option", "aria-selected": String(i === nameAt), onmousedown: (e) => { e.preventDefault(); pickName(c); } }, el("span", {}, c.title, tick(c)), el("span", { className: "tag" }, c.follow ? "Following" : fans(c.fans)));
  $("names").replaceChildren(...nameList.map(row), ...(looking ? [el("li", { className: "tag", role: "presentation" }, "Looking on YouTube…")] : []));
  $("names").hidden = !nameList.length && !looking;
  $("link").setAttribute("aria-expanded", String(!$("names").hidden));
  nameAt >= 0 ? $("link").setAttribute("aria-activedescendant", "name" + nameAt) : $("link").removeAttribute("aria-activedescendant");
}
function pickName(c) { hideNames(); c.follow ? openFollowed(c.follow) : findVideos(c.url); }
$("link").oninput = () => {
  const typed = $("link").value.trim();
  hideNames();
  if (!isName(typed)) return;
  const mine = S.channels.filter((c) => plain(c.name).includes(plain(typed))).map((c) => ({ title: c.season ? `${c.name}, season ${c.season}` : c.name, url: c.url, follow: c, verified: c.verified }));
  const join = (more) => [...mine, ...more.filter((c) => !mine.some((m) => m.url === c.url || plain(m.title) === plain(c.title)))].slice(0, 8);
  nameList = join([...known.values()].filter((c) => plain(typed).length > 1 && plain(c.title).includes(plain(typed))));
  const ask = typed.length >= 3;
  drawNames(ask);
  if (!ask) return;
  nameTimer = setTimeout(async () => {
    const stop = (nameStop = new AbortController());
    try {
      const got = await call("ytsuggest", { name: typed }, stop.signal);
      if (stop.signal.aborted) return;
      got.forEach((c) => known.set(c.url, c));
      const on = nameList[nameAt]?.url;
      nameList = join(got);
      nameAt = nameList.findIndex((c) => c.url === on);
      drawNames(false);
    } catch (e) { if (e.name !== "AbortError") hideNames(); }
  }, 350);
};
$("link").onkeydown = (e) => {
  if (e.key === "Escape") return hideNames();
  if ($("names").hidden || !nameList.length) return;
  if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); nameAt = (nameAt + (e.key === "ArrowDown" ? 1 : nameAt < 0 ? 0 : -1) + nameList.length) % nameList.length; drawNames(false); }
  if (e.key === "Enter" && nameAt >= 0) { e.preventDefault(); pickName(nameList[nameAt]); }
};
$("link").onblur = hideNames;

$("ytForm").onsubmit = (e) => {
  e.preventDefault();
  // A name you already follow opens that show.
  const typed = $("link").value.trim();
  hideNames();
  const mine = isName(typed) && S.channels.find((c) => plain(c.name) === plain(typed));
  mine ? openFollowed(mine) : findVideos(typed);
};
// more can set the show's name and season, and whether to list only what's missing.
let findNo = 0;
async function findVideos(link, limit = +$("limit").value, more = {}) {
  if (!link.trim()) return note("ytNote", "Paste a YouTube link, or type a channel's name.", true);
  $("link").value = link;
  const no = ++findNo, old = () => no !== findNo;
  await busy($("ytForm").querySelector(".main"), async () => {
    note("ytNote", "Asking YouTube for the list…");
    try {
      let l = isName(link.trim()) ? null : await call("ytlist", { url: link, limit, saved: true });
      const rest = "Checking YouTube for anything newer…";
      if (!l) {
        // A whole channel can take a while, so its newest videos come first.
        const whole = limit === 0 && !/[?&](list|v)=|youtu\.be/.test(link);
        l = await call("ytlist", { url: link, limit: whole ? 30 : limit });
        if (old()) return;
        if (l.choices?.length) { listing = null; choose(l.choices); return note("ytNote", ""); }
        open(l, more);
        if (!whole || l.videos.length < 30) return note("ytNote", l.videos.length || l.playlists.length ? "" : "No finished videos there.", true);
        return freshen(listing, link, limit, "Loading the rest of the channel…");
      }
      if (old()) return;
      open(l, more);
      freshen(listing, link, limit, rest);
    } catch (x) { if (!old()) note("ytNote", x.message, true); }
  });
}
// freshen swaps in the current list behind what's showing, keeping ticks and open playlists.
function freshen(l, link, limit, text) {
  note("ytNote", text);
  l.fresh = call("ytlist", { url: link, limit }).then((n) => {
    if (l !== listing) return;
    const ids = () => JSON.stringify([l.videos, l.playlists.map((p) => [p.title, p.id])].flat(2).map((v) => v.id || v)), was = ids();
    if (l.own) l.playlists[0].videos = n.videos; // one playlist by itself
    else {
      l.videos = n.videos;
      if (n.playlists.length) l.playlists = n.playlists.map((p) => l.playlists.find((o) => o.id === p.id) || { ...p, season: seasonIn(p.title), videos: null, open: false, reverse: false });
    }
    Object.assign(l, { fans: n.fans || l.fans, verified: n.verified || l.verified });
    dropGone(l);
    note("ytNote", "");
    if (l.own || ids() !== was) return compare();
    drawFound();
  }).catch((x) => { if (l === listing) note("ytNote", `Couldn't check for newer videos, so this may be out of date. ${x.message}`, true); }).finally(() => (l.fresh = null));
}
function dropGone(l) {
  const here = new Set(loaded().map((v) => v.id));
  for (const id of l.picked.keys()) if (!here.has(id)) l.picked.delete(id);
}
function choose(list) {
  $("found").replaceChildren(el("section", { className: "part" }, el("h3", {}, "Which channel?"),
    ...list.map((c) => el("div", { className: "pl plhead one" }, el("button", { className: "plname", onclick: () => findVideos(c.url) }, c.title, tick(c)), el("span", { className: "tag" }, fans(c.fans))))));
}
// openFollowed loads everything from a show you follow.
function openFollowed(c, newOnly = false) {
  $("found").scrollIntoView({ block: "nearest" });
  return findVideos(c.url, 0, { show: c.name, season: c.season, newOnly });
}

// open shows a channel, playlist or video. Everything ticked is kept in listing.picked,
// as video id to the playlist it was ticked in ("" for the plain video list).
function open(l, more = {}) {
  listing = { ...l, show: more.show || l.name, newOnly: !!more.newOnly, picked: new Map(), by: "list", guide: null };
  const single = !l.many;
  listing.playlists = l.playlists.map((p) => ({ ...p, season: seasonIn(p.title), videos: null, open: false, reverse: false }));
  if (l.many && !l.playlists.length && l.url.includes("list=")) {
    // One playlist on its own: treat it as a season too.
    const id = new URL(l.url).searchParams.get("list");
    listing.playlists = [{ id, title: l.title || l.name, url: l.url, season: seasonIn(l.title || ""), videos: l.videos, open: true, reverse: false }];
    listing.videos = [];
    listing.own = true;
  }
  if (more.season && listing.playlists.length === 1) listing.playlists[0].season = String(more.season);
  if (single) for (const v of l.videos) listing.picked.set(v.id, "");
  if (l.fixed) for (const v of l.videos) listing.picked.set(v.id, "");
  drawFound();
  compare();
}
const seasonIn = (t) => (t.match(/\b(?:season|series|temporada|staffel|saison|s)\s*0*(\d{1,4})\b/i) || [])[1] || "";

const loaded = () => [...new Map([...listing.playlists.flatMap((p) => p.videos || []), ...listing.videos].map((v) => [v.id, v])).values()];

// have is true for videos already on a drive, or downloaded by Spool before.
const have = (v) => v.have || !!listing.owned?.found[v.id];
let ownNo = 0;
async function findOwned() {
  const no = ++ownNo, l = listing, vids = loaded().map((v) => { const g = l.guide?.found[v.id]; return g ? { ...v, season: g[0], ep: g[1] } : v; });
  if (!vids.length) return;
  l.checking = !l.owned;
  try {
    const o = await call("ytowned", { show: l.show, videos: vids });
    if (no !== ownNo || l !== listing) return;
    l.owned = o;
    // Newly found copies drop out of a playlist that was ticked as a whole.
    for (const v of vids) if (o.found[v.id] && !l.forced?.has(v.id) && l.many) l.picked.delete(v.id);
  } catch (e) { note("ytNote", e.message, true); }
  l.checking = false;
  drawFound();
}
async function compare() { drawFound(); await findGuide(); await findOwned(); }

// findGuide looks for the show in the online episode lists and matches videos by title.
// seasonsSaid shows how a list numbers its seasons, since some use years.
function seasonsSaid(g) {
  const n = Object.values(g.found).map((x) => x[0]), a = Math.min(...n), b = Math.max(...n);
  return a === b ? `season ${a}` : `seasons ${a} to ${b}`;
}
let guideNo = 0;
async function findGuide() {
  const no = ++guideNo, l = listing, vids = loaded();
  if (!vids.length || l.fixed) return;
  try {
    const g = await call("ytguide", { show: l.show, videos: vids });
    if (no !== guideNo || l !== listing) return;
    const had = !!l.guide;
    l.guide = Object.keys(g.found).length ? g : null;
    // The creator's own season playlists come first. Online lists are the default only without them.
    if (l.guide && !had && !l.chose && !l.playlists.some((p) => p.season !== "") && Object.keys(g.found).length >= vids.length / 2) l.by = "guide";
    if (!l.guide && l.by === "guide") l.by = "list";
    drawFound();
  } catch { /* the show just isn't listed anywhere */ }
}

// Titles like "Episode 7" beat the video's place in the playlist, if every video has one.
function listNumbers(p) {
  const vids = p.videos || [];
  const said = vids.map((v) => +(v.title.match(/\b(?:episode|ep\.?|e)\s*0*(\d{1,3})\b/i) || v.title.match(/\bs\d+\s*e(\d{1,3})\b/i) || [])[1] || 0);
  const use = vids.length > 1 && said.every(Boolean) && new Set(said).size === vids.length;
  return new Map(vids.map((v, i) => [v.id, use ? said[i] : p.reverse ? vids.length - i : i + 1]));
}
// numberOf says which season and episode a video becomes, or null to go by upload date.
function numberOf(v, from) {
  if (listing.fixed) return v.ep ? [v.season, v.ep] : null;
  if (listing.by === "date") return null;
  if (listing.by === "guide" && listing.guide?.found[v.id]) return listing.guide.found[v.id];
  const p = listing.playlists.find((x) => x.id === from);
  return p && p.season !== "" ? [+p.season, listNumbers(p).get(v.id)] : null;
}

async function loadList(p) {
  if (p.videos) return;
  p.loading = true; drawFound();
  const l = listing;
  try {
    const was = (await call("ytlist", { url: p.url, limit: 0, saved: true }))?.videos;
    const now = call("ytlist", { url: p.url, limit: 0 }).then((n) => n.videos);
    if (was) {
      p.videos = was;
      p.fresh = now.then((v) => {
        if (l !== listing) return;
        const same = v.map((x) => x.id).join() === was.map((x) => x.id).join();
        p.videos = v; dropGone(l);
        if (!same) findOwned().then(findGuide);
      }).catch(() => {}).finally(() => (p.fresh = null));
    } else p.videos = await now;
  } catch (e) { note("ytNote", `${p.title}: ${e.message}`, true); }
  p.loading = false;
  await findOwned();
  findGuide().then(() => listing.guide && findOwned());
}

// otherNumber is how your copy is numbered, when that differs from the number shown here.
function otherNumber(v, from) {
  const a = listing.owned?.numbers[v.id], b = numberOf(v, from);
  return a && b && (a[0] !== b[0] || a[1] !== b[1]) ? a : null;
}

function videoRow(v, from) {
  const mine = listing.picked.get(v.id) === from, n = numberOf(v, from);
  const mineToo = have(v), file = listing.owned?.found[v.id];
  const c = el("input", { type: "checkbox", checked: mine, onchange: () => { if (c.checked) { listing.picked.set(v.id, from); (listing.forced ??= new Set()).add(v.id); } else listing.picked.delete(v.id); drawFound(); } });
  const as = otherNumber(v, from);
  const mark = mineToo ? el("span", { className: "got", title: file || "Downloaded with Spool" }, as ? `You have this as S${two(as[0])}E${two(as[1])}` : "You have this") : listing.owned?.folders.length ? el("span", { className: "fresh" }, "New") : null;
  return el("label", { className: "vid" + (mineToo ? " owned" : "") }, c, el("span", {}, v.title, " ", mark),
    el("span", { className: "code" }, n ? `S${two(n[0])}E${two(n[1])}` : ""), el("time", {}, length(v.duration)));
}

const l0 = () => listing.newOnly;
function playlistRow(p) {
  const vids = p.videos || [], free = vids.filter((v) => !have(v)), on = vids.filter((v) => listing.picked.get(v.id) === p.id).length;
  const all = el("input", { type: "checkbox", "aria-label": `Tick everything in ${p.title}`, disabled: p.loading, checked: on > 0 && on >= free.length, onchange: async () => {
    const want = all.checked;
    await loadList(p);
    for (const v of p.videos || []) if (want ? !have(v) : listing.picked.get(v.id) === p.id) want ? listing.picked.set(v.id, p.id) : listing.picked.delete(v.id);
    drawFound();
  } });
  all.indeterminate = on > 0 && on < free.length;
  const season = el("input", { className: "sea", inputMode: "numeric", value: p.season, placeholder: "none", "aria-label": `Season number for ${p.title}`, onchange: () => { p.season = season.value.replace(/\D/g, ""); listing.chose = true; drawFound(); } });
  const followed = S.channels.some((c) => c.url === p.url);
  return el("div", { className: "pl" }, el("div", { className: "plhead" }, all,
    el("button", { className: "plname", "aria-expanded": String(p.open), onclick: async () => { p.open = !p.open; drawFound(); if (p.open) { await loadList(p); drawFound(); } } }, p.title),
    el("span", { className: "tag" }, p.loading ? "Loading…" : p.videos ? `${plural(vids.length, "video")}${listing.owned?.folders.length || free.length < vids.length ? `, ${free.length || "none"} new` : ""}${on ? `, ${on} ticked` : ""}` : ""),
    el("label", { className: "seal" }, "Season", season)),
    p.open && p.videos ? el("div", { className: "plvids" },
      vids.length > 1 || !followed ? el("div", { className: "acts" },
        vids.length > 1 && listing.by !== "date" && p.season !== "" ? el("button", { className: "link flush", onclick: () => { p.reverse = !p.reverse; drawFound(); } }, "Number from the other end") : null,
        followed ? el("span", { className: "tag" }, "Following") : el("button", { className: "link flush", onclick: () => followThis({ ...listing, url: p.url, videos: p.videos }, p.season !== "" ? `${listing.show}, season ${p.season}` : listing.show, p) }, "Follow this playlist")) : null,
      ...vids.filter((v) => !l0() || !have(v)).map((v) => videoRow(v, p.id))) : null);
}

async function followThis(l, label, p) {
  try {
    S = await call("follow", { listing: { url: l.url, videos: l.videos, verified: !!listing.verified }, name: listing.show, season: p ? +p.season : 0, reverse: !!p?.reverse });
    drawState(); drawFound(); toast(`Following ${label}. Check for new compares it with what you have.`);
  } catch (e) { note("ytNote", e.message, true); }
}

// ownedLine says where Spool looked for copies you already have.
function ownedLine(l) {
  const o = l.owned, all = loaded();
  if (l.checking) return el("p", { className: "note" }, "Checking what you already have…");
  if (!o || !all.length) return null;
  const setup = (t) => el("button", { className: "link", onclick: () => { show("settings"); $("mediaAdd").focus(); } }, t);
  if (!S.mediaFolders.length) return el("p", { className: "note" }, "Tell Spool where your media is and it can mark what you already have. ", setup("Add media folders"));
  if (!o.folders.length) return el("p", { className: "note" }, o.failed.length ? `Couldn't open ${o.failed.join("; ")}. ` : `None of your media folders has a folder called ${l.show}, so everything here counts as new. `, setup("Check media folders"));
  const got = all.filter(have).length;
  const only = el("input", { type: "checkbox", checked: !!l.newOnly, onchange: () => { l.newOnly = only.checked; drawFound(); } });
  const odd = l.by === "list" ? l.playlists.flatMap((p) => (p.videos || []).filter((v) => otherNumber(v, p.id))).length : 0;
  const fix = odd ? el("p", { className: "warn" }, `${plural(odd, "copy").replace(/copys/, "copies")} you have ${odd === 1 ? "is" : "are"} numbered differently from these playlists. `, el("button", { className: "link", onclick: async (e) => {
    e.target.disabled = true;
    try { await call("yttie", { show: l.show, link: l.url }); show("rename"); await add(o.folders); } catch (x) { note("scanNote", x.message, true); }
  } }, "Renumber them in Rename")) : null;
  return el("div", { className: "note ownline" }, fix, el("span", { title: o.folders.join("\n") }, `You have ${got} of these ${plural(all.length, "video")}. Checked ${plural(o.files, "file")} in ${o.folders.map(base).join(", ")}.`), el("label", {}, only, " Only show new"));
}

function drawFound() {
  if (!listing) return $("found").replaceChildren(el("div", { className: "empty" }, el("p", { className: "big" }, "Pick what to download."),
    el("p", {}, "Type a channel name, or paste its link, to see its playlists and videos, then tick whole seasons or single episodes. Playlist and video links work too.")));
  const l = listing, main = $("youtube"), top = main.scrollTop;
  const go = el("button", { className: "main", disabled: !l.picked.size, onclick: () => busy(go, async () => {
    if (!S.ytFolder && !(await chooseYT())) return;
    // Episode numbers come from the current list, not the one kept from last time.
    await Promise.all([l.fresh, ...l.playlists.map((p) => p.fresh)]);
    if (l !== listing) return;
    const find = (id, from) => (l.playlists.find((p) => p.id === from)?.videos || l.videos).find((v) => v.id === id);
    // In playlist order, whatever order the boxes were ticked in.
    const order = [...l.playlists.flatMap((p) => (p.videos || []).filter((v) => l.picked.get(v.id) === p.id).map((v) => [v.id, p.id])), ...l.videos.filter((v) => l.picked.get(v.id) === "").map((v) => [v.id, ""])];
    const videos = order.map(([id, from]) => { const v = find(id, from), n = numberOf(v, from); return { ...v, season: n ? n[0] : 0, ep: n ? n[1] : 0 }; });
    // If the seasons came straight from the playlist names, Rename can use the same playlists later.
    const used = l.playlists.filter((p) => (p.videos || []).some((v) => l.picked.get(v.id) === p.id));
    const tie = l.by === "list" && used.length > 0 && used.every((p) => p.season !== "" && p.season === seasonIn(p.title));
    const seen = new Set(), twice = videos.filter((v) => v.ep && seen.size === seen.add(`${v.season}x${v.ep}`).size);
    if (twice.length) return note("ytNote", `Two of the videos you ticked would both be S${two(twice[0].season)}E${two(twice[0].ep)}. Give their playlists different season numbers.`, true);
    try { await call("ytget", { show: l.show, videos, link: tie ? l.url : "" }); l.picked.clear(); note("ytNote", ""); await refresh(); drawFound(); } catch (e) { note("ytNote", e.message, true); }
  }) }, l.picked.size ? `Download ${plural(l.picked.size, "video")}` : "Tick what you want");
  const free = l.videos.filter((v) => !have(v)), onV = free.filter((v) => l.picked.get(v.id) === "").length;
  const channel = l.many && l.url.includes("youtube.com/") && !l.url.includes("list=");
  const matched = l.guide ? Object.keys(l.guide.found).length : 0;
  const by = el("select", { onchange: () => { l.by = by.value; l.chose = true; drawFound(); } },
    ...[["list", "Playlist order, using the season numbers below"], ["date", "Upload date, one season a year"], ...(l.guide ? [["guide", `${site[l.guide.source]}, ${seasonsSaid(l.guide)}, has ${matched} of these ${loaded().length}`]] : [])].map(([v, t]) => el("option", { value: v, selected: l.by === v }, t)));
  $("found").replaceChildren(...[el("div", { className: "foundhead" },
    l.name && (l.verified || l.fans) ? el("div", { className: "from" }, l.name, tick(l), el("span", { className: "tag" }, fans(l.fans))) : null,
    el("label", {}, "Show name", el("input", { value: l.show, onchange: (e) => { l.show = e.target.value; l.guide = l.owned = null; compare(); }, oninput: (e) => (l.show = e.target.value) })),
    l.fixed ? null : el("label", {}, "Number episodes by", by),
    ownedLine(l),
    el("div", { className: "acts" }, go,
      l.picked.size ? el("button", { onclick: () => { l.picked.clear(); drawFound(); } }, "Untick all") : null,
      l.within ? el("button", { onclick: () => findVideos(l.within) }, "Show its whole playlist") : null,
      l.channel ? el("button", { onclick: () => findVideos(l.channel) }, "Show the whole channel") : null,
      channel && !l.fixed && !S.channels.some((c) => c.url === l.url) ? el("button", { onclick: () => followThis(l, l.show) }, "Follow this channel") : null)),
    l.playlists.length ? el("section", { className: "part" }, el("h3", {}, l.playlists.length > 1 ? `${plural(l.playlists.length, "playlist")}` : "Playlist"), ...l.playlists.map(playlistRow)) : null,
    l.videos.length ? el("section", { className: "part" }, el("div", { className: "parthead" }, el("h3", {}, l.playlists.length ? "Newest videos" : plural(l.videos.length, "video")),
      free.length > 1 ? el("button", { className: "link", onclick: () => { const full = onV === free.length; free.forEach((v) => (full ? l.picked.delete(v.id) : l.picked.set(v.id, ""))); drawFound(); } }, onV === free.length ? "Untick these" : "Tick these") : null),
      ...l.videos.filter((v) => !l.newOnly || !have(v)).map((v) => videoRow(v, ""))) : null].filter(Boolean));
  main.scrollTop = top;
}
const stateText = { waiting: "Waiting", downloading: "Downloading", finishing: "Finishing", done: "Saved", failed: "Failed", stopped: "Stopped" };
function drawJobs() {
  const l = [...jobs.values()];
  $("again").hidden = l.filter((j) => ["failed", "stopped"].includes(j.state)).length < 2;
  $("stop").hidden = !l.some((j) => ["waiting", "downloading", "finishing"].includes(j.state));
  $("jobs").replaceChildren(...(l.length ? l.map((j) => el("div", { className: "item" }, j.code ? el("span", { className: "code" }, j.code + " ") : null, j.title,
    el("div", { className: "tag" + (j.state === "failed" ? " bad" : "") }, stateText[j.state] + (j.state === "downloading" && j.pct ? ` ${j.pct}${/^\d/.test(j.speed) ? `, ${j.speed}` : ""}` : ["failed", "stopped", "waiting"].includes(j.state) && j.note ? `: ${j.note}` : "")),
    j.state === "downloading" ? el("progress", { max: 100, value: parseFloat(j.pct) || 0 }) : null,
    ["failed", "stopped"].includes(j.state) ? el("button", { className: "link flush", onclick: async () => { await call("ytretry", { id: j.id }); refresh(); } }, "Try again") : null)) : [el("p", { className: "note item" }, "Nothing downloading.")]));
}
$("stop").onclick = () => call("ytstop");
$("again").onclick = async () => { await call("ytretry", { id: "" }); refresh(); };
let news = {};
let checking = false;
function drawFollows() {
  $("check").hidden = !S.channels.length;
  $("follows").replaceChildren(...(S.channels.length ? S.channels.map((c) => {
    const n = news[c.url], miss = n && !n.error ? n.total - n.got : 0;
    const title = c.season ? `${c.name}, season ${c.season}` : c.name;
    return el("div", { className: "item" }, el("div", { className: "acts" }, el("button", { className: "plain", title: "Show its videos", onclick: () => openFollowed(c) }, title, tick(c)), el("button", { className: "link", onclick: async () => { S = await call("unfollow", { url: c.url }); drawState(); drawFound(); } }, "Unfollow")),
      checking ? el("div", { className: "tag" }, "Checking…") : !n ? null : n.error ? el("div", { className: "bad" }, n.error) : el("div", { className: "tag" },
        n.checked ? `You have ${n.got.toLocaleString()} of ${plural(n.total, "video")}.` : S.mediaFolders.length ? `No folder called ${c.name} in your media folders, so all ${plural(n.total, "video")} count as missing.` : `${plural(n.total, "video")}. Add your media folders in Settings to see which ones you have.`,
        n.videos.length ? ` ${n.videos.length} posted since you followed.` : ""),
      !checking && miss ? el("button", { onclick: () => openFollowed(c, true) }, n.checked ? `See the ${miss.toLocaleString()} you're missing` : `See all ${plural(miss, "video")}`) : null);
  }) : [el("p", { className: "note item" }, "Follow a channel or playlist to check it for new episodes.")]));
}
$("check").onclick = () => busy($("check"), async () => { checking = true; drawFollows(); try { news = Object.fromEntries((await call("ytcheck")).map((x) => [x.url, x])); S = await call("state"); note("ytNote", ""); } catch (e) { note("ytNote", e.message, true); } checking = false; drawFollows(); });
async function chooseYT() { const p = await pickFolder("Choose where YouTube shows are saved", S.ytFolder || S.lastFolder); if (p) await save({ ytFolder: p }); return p; }
$("ytFolder").onclick = chooseYT;
$("ytQuality").onchange = (e) => save({ ytQuality: e.target.value });
$("ytThumb").onchange = (e) => save({ ytThumb: e.target.checked });
$("ytSubs").onchange = (e) => save({ ytSubs: e.target.checked });
$("ytAgree").onclick = () => save({ ytOK: true });
$("ytPause").onchange = (e) => save({ ytPause: e.target.checked });
$("ytPauseSecs").onchange = (e) => save({ ytPauseSecs: Math.min(3600, Math.max(1, Math.round(+e.target.value) || 7)) });
async function install(btn, where, update) {
  await busy(btn, async () => { note(where, "Starting…"); try { await call("setup", { update }); note(where, update ? "Updated." : ""); await refresh(); } catch (e) { note(where, e.message, true); } });
}
$("setupGo").onclick = () => install($("setupGo"), "setupNote", false);
$("update").onclick = () => install($("update"), "updNote", true);

/* Settings */
const sameList = (a, b) => a.length === b.length && a.every((x, i) => x === b[i]);
async function setMedia(list) {
  const clean = [...new Set(list)];
  if (sameList(clean, S.mediaFolders)) return;
  await save({ mediaFolders: clean });
  if (listing) { listing.owned = null; findOwned(); }
}
async function saveDupes(path) {
  try { S = await call("setdupes", { path }); drawState(); note("dupesNote", path ? "Saved." : "Cleared. Spool will ask next time it needs one."); replan(); } catch (e) { note("dupesNote", e.message, true); }
}
$("dupesForm").onsubmit = (e) => { e.preventDefault(); saveDupes($("dupesPath").value.trim()); };
$("dupesPick").onclick = async () => { const p = await pickFolder("Choose a folder for duplicates", S.dupes || S.lastFolder); if (p) saveDupes(p); };
$("mediaAdd").onclick = async () => { const p = await pickFolders("Choose your media folders. Hold Ctrl to pick several.", S.mediaFolders.at(-1) || S.lastFolder); if (p.length) setMedia([...S.mediaFolders, ...p]).catch((e) => note("setNote", e.message, true)); };
$("mediaForm").onsubmit = (e) => { e.preventDefault(); const p = $("mediaPath").value.trim().replace(/^"|"$/g, ""); if (p) setMedia([...S.mediaFolders, p]).then(() => ($("mediaPath").value = "")).catch((x) => note("setNote", x.message, true)); };
function drawMedia() {
  $("media").replaceChildren(...(S.mediaFolders.length ? S.mediaFolders.map((p) => el("li", {}, el("span", {}, p), el("button", { type: "button", className: "link", onclick: () => setMedia(S.mediaFolders.filter((x) => x !== p)) }, "Remove"))) : [el("li", { className: "note" }, "None yet. Add the folders that hold your shows, such as your Plex TV folder.")]));
}

$("setForm").onsubmit = async (e) => {
  e.preventDefault();
  const f = Object.fromEntries(new FormData(e.target));
  const keys = ["tmdbKey", "tvdbKey", "tvdbPin", "omdbKey", "acoustidKey", "acoustidUser", "anidbClient"], fresh = keys.some((k) => f[k]);
  for (const k of keys) if (!f[k]) delete f[k];
  if (f.tvdbKey && !f.tvdbPin) f.tvdbPin = "";
  try {
    await save(f);
    keys.forEach((k) => (e.target[k].value = ""));
    if (!fresh) { note("setNote", "Saved."); return replan(); }
    note("setNote", "Checking your keys…");
    const bad = Object.values(await call("testkeys"));
    note("setNote", bad.length ? `Saved, but ${bad.join(" ")}` : f.anidbClient && keys.filter((k) => f[k]).length === 1 ? "Saved." : "Saved. Your keys work.", bad.length);
    relook();
  } catch (x) { note("setNote", x.message, true); }
};

function drawState() {
  $("dupesPath").value = S.dupes || "";
  view ||= S.view || "all";
  drawMode(); drawFollows(); drawMedia();
  $("source").value = S.source; $("movieSource").value = S.movieSource;
  for (const s of document.querySelectorAll("[data-name]")) fillStyles(s, s.dataset.name);
  for (const [box, has] of [["tvdbKey", "hasTvdb"], ["tmdbKey", "hasTmdb"], ["omdbKey", "hasOmdb"], ["acoustidKey", "hasAcoustid"], ["anidbClient", "hasAnidb"], ["acoustidUser", "hasAcoustidUser"], ["tvdbPin", "hasTvdbPin"]]) $("setForm")[box].placeholder = S[has] ? "Saved. Type a new one to replace it" : box === "tvdbPin" ? "Only if your key came with one" : "Not set";
  $("ytTerms").hidden = S.ytOK; $("setup").hidden = S.tools || !S.ytOK; $("ytMain").hidden = !S.tools || !S.ytOK; $("update").disabled = !S.tools;
  $("ytFolder").textContent = S.ytFolder || "Choose a folder";
  $("ytQuality").value = S.ytQuality; $("ytThumb").checked = S.ytThumb; $("ytSubs").checked = S.ytSubs;
  $("ytPause").checked = S.ytPause; $("ytPauseSecs").value = S.ytPauseSecs; $("ytPauseSecs").disabled = !S.ytPause;
  $("updates").checked = S.updates; drawRelease();
  $("ver").textContent = "Spool " + short(S.version) + ".";
}
async function refresh() { S = await call("state"); jobs = new Map(S.jobs.map((j) => [j.id, j])); drawState(); drawJobs(); }

// New versions from GitHub
const short = (v) => v.replace(/^(\d+\.\d+)\.0$/, "$1");
let later = "", getting = false;
function drawRelease() {
  const r = S.newest;
  if (getting) return;
  $("release-bar").hidden = !r || r.version === later || !$("update-bar").hidden;
  if (r) { $("releaseText").textContent = `Spool ${short(r.version)} is out.`; $("releaseText").classList.remove("bad"); }
}
$("releaseLater").onclick = () => { later = S.newest.version; drawRelease(); };
$("releaseNews").onclick = () => {
  $("newsTitle").textContent = "What's new in Spool " + short(S.newest.version);
  // The notes are shown as plain text, a line at a time, without their Markdown marks.
  $("newsText").replaceChildren(...S.newest.notes.split(/\r?\n/).filter((l) => l.trim()).map((l) => el("p", { className: /^\s*[-*] /.test(l) ? "dot" : "" }, l.replace(/^\s*(#+|[-*]) /, "").replace(/\[([^\]]+)\]\([^)]*\)/g, "$1").replace(/\*\*|`/g, ""))));
  $("news").showModal();
};
$("releaseGet").onclick = async () => {
  getting = true; $("releaseText").classList.remove("bad");
  for (const b of ["releaseGet", "releaseNews", "releaseLater"]) $(b).disabled = true;
  $("releaseText").textContent = "Downloading the update…";
  try { await call("getupdate"); await restart(); }
  catch (e) { $("releaseText").textContent = e.message; $("releaseText").classList.add("bad"); }
  getting = false;
  for (const b of ["releaseGet", "releaseNews", "releaseLater"]) $(b).disabled = false;
};
$("updates").onchange = (e) => save({ updates: e.target.checked });
$("checkNow").onclick = () => busy($("checkNow"), async () => {
  note("checkNote", "Checking…");
  try { const r = await call("checkupdate"); S.newest = r; later = ""; drawRelease(); note("checkNote", r ? `Spool ${short(r.version)} is out. Click Update at the top.` : `You have the newest version, Spool ${short(S.version)}.`); }
  catch (e) { note("checkNote", e.message, true); }
});
async function restart() {
  await call("update"); ev.close(); document.body.replaceChildren(el("div", { className: "empty" }, el("p", { className: "big" }, "Spool has updated."), el("p", {}, "The new version is opening in its own window. You can close this one."))); window.close();
}
$("updateGo").onclick = () => busy($("updateGo"), async () => { try { await restart(); } catch (e) { toast(e.message); } });

const ev = new EventSource("/api/events?t=" + encodeURIComponent(key));
ev.onmessage = (m) => {
  const { kind, data } = JSON.parse(m.data);
  if (kind === "rename" && doing) moveBar(data.done, data.total);
  if (kind === "reading" && loads) $("loadSub").textContent = `${plural(data, "file")} so far`;
  if (kind === "update" && !getting) { $("update-bar").hidden = false; drawRelease(); }
  if (kind === "release") { S.newest = data; drawRelease(); }
  if (kind === "getting" && getting) $("releaseText").textContent = `Downloading the update… ${data}%`;
  if (kind === "setup") note($("setup").hidden ? "updNote" : "setupNote", `${data.label}: ${data.pct}% (${data.step} of ${data.of})`);
  if (kind === "job") { jobs.set(data.id, data); drawJobs(); if (data.state === "done" && listing) { const l = [...listing.videos, ...listing.playlists.flatMap((p) => p.videos || [])].filter((x) => x.id === data.id); if (l.length) { l.forEach((v) => (v.have = true)); drawFound(); } } }
};
refresh().then(drawFound).catch((e) => note("scanNote", e.message, true));
