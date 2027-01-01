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
let doingWhat = "file";
async function working(verb, total, f, what = "file") {
  doing = verb; doingWhat = what;
  $("workNow").textContent = "";
  moveBar(0, total);
  $("work").showModal();
  try { return await f(); } finally { doing = ""; $("work").close(); }
}
function moveBar(done, total) {
  $("workText").textContent = `${doing} ${done.toLocaleString()} of ${doingWhat === "both" ? `${total.toLocaleString()} files and folders` : plural(total, doingWhat)}`;
  $("workBar").max = total || 1;
  $("workBar").value = done;
}
// loading shows the turning reel while files are read and looked up. Quick jobs finish
// before it appears, so it doesn't flash.
let loads = 0;
// lock keeps the rename buttons from being pressed twice while a rename or refresh is going.
let renaming = false;
function lock() {
  if (loads || renaming) for (const id of ["go", "goOne"]) $(id).disabled = true;
  else if (S) { $("goOne").disabled = false; count(); }
}
async function loading(text, f) {
  loads++;
  loadSay(text);
  // It takes the clicks right away, and only fades in if there is something to wait for.
  $("loading").hidden = false;
  lock();
  try { return await f(); } finally { if (!--loads) $("loading").hidden = true; lock(); }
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
let sets = {}; // whether each show's seasons are complete
let rows = [], moved = new Map(), found = {}, picks = {}, plans = {}, off = new Set(), on = new Set(), planNo = 0;
const reCode = /s\d{1,4}[\s._-]*e\d{1,4}(?:-?e?\d{1,3}(?!\d|p))*|\b\d{1,2}x\d{2,3}(?:-\d{2,3})*\b|\b(?:19|20)\d\d[ ._-]\d\d[ ._-]\d\d\b/i;
function lit(name) {
  const m = name.match(reCode);
  return m ? [name.slice(0, m.index), el("span", { className: "code" }, m[0]), name.slice(m.index + m[0].length)] : [name];
}

$("addForm").onsubmit = (e) => { e.preventDefault(); add([$("path").value]); };
$("browse").onclick = async () => { const p = await pickFolders("Choose folders to rename. Hold Ctrl to pick several.", S.lastFolder); if (p.length) add(p); };
$("clear").onclick = () => { planNo++; openKey = ""; looseOpen = extrasOpen = false; held = []; drawHeld(); rows = []; dirs = []; keep = {}; verdicts.clear(); offDirs.clear(); moved.clear(); found = {}; picks = {}; plans = {}; off.clear(); on.clear(); view = S.view || "all"; note("scanNote", ""); draw(); };

async function add(paths) {
  if (!paths[0]?.trim()) return note("scanNote", "Paste a folder, or press Browse to find one.", true);
  const btn = $("addForm").querySelector(".main");
  await busy(btn, () => loading(paths.length > 1 ? `Reading ${paths.length} folders` : "Reading the folder", async () => {
    note("scanNote", "");
    try {
      const r = await call("scan", { paths });
      const have = new Map(rows.map((x) => [x.path, x]));
      const fresh = r.items.filter((x) => !have.has(x.path));
      // Files that came along with a new one are now here in their own right.
      for (const x of r.items) { const h = have.get(x.path); if (h?.old) { h.old = false; off.delete(h.path); } }
      rows.push(...fresh);
      setHeld(paths, r.held);
      if (r.items.length) $("path").value = "";
      draw();
      const read = `Read ${plural(r.items.length, "file")} in ${secs(r.ms)}.`;
      if (r.failed.length) note("scanNote", `${read} Couldn't open: ${r.failed.join("; ")}`, true);
      else if (!r.items.length && r.held?.length) return;
      else if (!r.items.length) return note("scanNote", "No video, subtitle or music files there.", true);
      const t = performance.now();
      const errors = await lookupAll(fresh);
      await replan();
      if (errors.size) note("scanNote", `${read} ${[...errors].join(" ")}`, true);
      else if (!r.failed.length) { readTook = `${read} Lookups took ${secs(performance.now() - t)}.`; note("scanNote", ""); drawFolders(); }
    } catch (e) { note("scanNote", e.message, true); }
  }));
}

// Files that are still downloading stay off the list, and nothing around them is renamed.
let held = [], heldFrom = null; // heldFrom is what was added when they were found
function setHeld(from, list) {
  const now = new Set(rows.map((r) => r.path));
  held = [...held.filter((h) => !now.has(h.path) && !(list || []).some((x) => x.path === h.path) && !from?.some((p) => within(h.path, p))), ...(list || [])];
  if (list?.length) heldFrom = from;
  drawHeld();
}
function drawHeld() {
  const n = held.length, one = n === 1;
  $("heldNote").hidden = !n;
  if (!n) return;
  const names = el("ul", { hidden: n > 5 }, ...held.slice(0, 100).map((h) => el("li", { title: h.path }, h.name, el("span", { className: "why" }, h.why))), n > 100 ? el("li", {}, `and ${plural(n - 100, "more")}`) : null);
  const show = n > 5 && el("button", { type: "button", className: "link flush", "aria-expanded": "false", onclick: () => { names.hidden = !names.hidden; show.setAttribute("aria-expanded", String(!names.hidden)); show.textContent = names.hidden ? "Show which" : "Hide"; } }, "Show which");
  $("heldNote").replaceChildren(...[el("span", {}, el("b", {}, `${plural(n, "file")} still downloading.`), ` Spool will leave ${one ? "it" : "them"} alone until ${one ? "it's" : "they're"} done.`), show,
    el("button", { type: "button", className: "link flush", onclick: async () => {
      const from = heldFrom, paths = held.map((h) => h.path);
      try { await call("finished", { paths }); held = []; drawHeld(); from ? add(from) : checkLib(); } catch (e) { toast(e.message); }
    } }, one ? "Add it anyway" : "Add them anyway"), names].filter(Boolean));
}

/* The library: folders that are checked for new files when Spool opens */
let lib = { state: "", found: null }; // state: checking, done or failed
let libAgain = 0, libPause = 0; // looks again by itself for files that were still being written
let renames = 0; // how many have been done, to tell if a check is out of date
const libNew = () => rows.filter((r) => r.new && !r.did && plans[r.path]?.status !== "same");
async function checkLib() {
  if (!S.watch || !S.mediaFolders.length || lib.state === "checking") return;
  clearTimeout(libAgain);
  lib = { state: "checking", found: null, read: 0 };
  drawLib();
  try {
    let r, n;
    do { n = renames; r = await call("library"); } while (n !== renames);
    const have = new Set(rows.map((x) => x.path)); // some may be on the list since an earlier look
    r.new = r.items.filter((x) => x.new && !have.has(x.path)).length;
    libPause = r.wait ? Math.min((libPause || 65e3) * 2, 18e5) : 0;
    if (r.wait) libAgain = setTimeout(checkLib, libPause);
    lib = { state: "done", found: r };
    if (rows.length || r.new) setHeld(S.mediaFolders, r.held), heldFrom = null;
  } catch (e) { lib = { state: "failed", found: null, why: e.message }; }
  if (!S.watch) lib = { state: "", found: null };
  // With nothing else going on, the new files go straight on the list.
  if (lib.found?.new && !rows.length && !loads && !renaming) return takeNew();
  drawLib();
}
async function takeNew() {
  const r = lib.found;
  if (!r) return;
  lib.found = { ...r, new: 0, items: [] };
  const have = new Set(rows.map((x) => x.path)), fresh = r.items.filter((x) => !have.has(x.path));
  for (const x of fresh) if (!x.new) { x.old = true; off.add(x.path); }
  if (!rows.length && view === "all") view = "rename"; // the rest of a show is a click away under Show
  rows.push(...fresh);
  await loading("Looking up your new files", async () => {
    draw();
    const errors = await lookupAll(fresh);
    await replan();
    if (errors.size) note("scanNote", [...errors].join(" "), true);
  });
}
// skipNew takes the library's files off the list and counts the new ones as done.
async function skipNew() {
  const paths = [...new Set([...(lib.found?.new ? lib.found.items.filter((x) => x.new) : []), ...libNew()].map((r) => r.path))];
  try {
    await call("seen", { paths });
    lib.found = { ...lib.found, new: 0, items: [], skipped: true };
    rows = rows.filter((r) => !r.old && !(r.new && !r.did));
    draw(); replan();
    toast(`Skipped ${plural(paths.length, "file")}. Spool won't bring ${paths.length === 1 ? "it" : "them"} up again.`, "Undo", async () => { await call("seen", { paths, undo: true }); checkLib(); });
  } catch (e) { toast(e.message); }
}
// settleOld runs when names have been worked out. Files that came along with a new one stay
// as they are, unless the new one is a second copy of them.
function settleOld() {
  relist();
  const isNew = new Set(rows.filter((r) => r.new).map((r) => r.path));
  for (const r of rows) if (r.old && isNew.has(plans[r.path]?.rival)) off.delete(r.path);
  dirs = foldersOf(rows.filter((r) => !r.old), dirs).filter((d) => !held.some((h) => within(h.path, d.from)));
  const right = rows.filter((r) => r.new && !r.noted && plans[r.path]?.status === "same");
  right.forEach((r) => (r.noted = true));
  if (right.length) call("seen", { paths: right.map((r) => r.path) }).catch(() => {});
}
// organize puts the whole library on the list, showing only what needs to change.
function organize() {
  if (view === "all") view = "rename";
  add(S.mediaFolders);
}
async function attach() {
  let list = S.mediaFolders;
  if (!list.length) {
    list = await pickFolders("Choose the folders that hold your shows and movies. Hold Ctrl to pick several.", S.lastFolder);
    if (!list.length) return;
  }
  try { await save({ mediaFolders: list, watch: true }); checkLib(); } catch (e) { toast(e.message); }
}
function drawLib() {
  const f = lib.found, say = (...x) => el("p", {}, ...x), link = (t, onclick) => el("button", { type: "button", className: "link flush", onclick }, t), btn = (t, onclick, main) => el("button", { type: "button", className: main ? "main" : "", onclick }, t);
  const names = S.mediaFolders?.map((p) => base(p) || p).join(", "), waiting = f?.wait ? ` ${plural(f.wait, "file")} ${f.wait === 1 ? "is" : "are"} still downloading. Spool will add ${f.wait === 1 ? "it" : "them"} when ${f.wait === 1 ? "it's" : "they're"} done.` : "", took = f?.ms ? ` It took ${secs(f.ms)}.` : "";
  const shut = f?.failed.length ? `Couldn't open ${f.failed.join("; ")}. Its drive or computer may be off.` : "";
  const here = libNew().length, n = rows.length ? (f?.new || 0) + here : 0;
  $("libNote").hidden = !n && !(rows.length && shut);
  $("libNote").replaceChildren(...(n ? [el("span", {}, ...[el("b", {}, `${plural(n, "new file")} in your library.`), shut ? el("span", { className: "bad" }, ` ${shut}`) : null].filter(Boolean)), f?.new ? btn("Add to the list", takeNew) : null, btn(n === 1 ? "Skip it" : "Skip them", skipNew)].filter(Boolean) : shut ? [el("span", { className: "bad" }, shut), btn("Check again", checkLib)] : []));
  const card = [];
  if (!S.watch || !S.mediaFolders.length) card.push(el("h2", {}, "Attach your library"), say(`Pick your shows and movies folders once. Each time Spool opens, it looks there and puts only the new files on this list.${S.watch !== undefined && S.mediaFolders?.length ? ` It will use your media folders: ${names}.` : ""}`), el("p", { className: "acts" }, btn("Attach my library", attach, true), S.mediaFolders?.length ? link("Change folders", () => show("settings")) : null));
  else {
    card.push(el("h2", {}, "Your library"));
    if (lib.state === "checking") card.push(say(`Looking for new files in ${names}…${lib.read ? ` ${plural(lib.read, "file")} so far.` : ""}`));
    else if (lib.state === "failed") card.push(say(el("span", { className: "bad" }, lib.why)), btn("Check again", checkLib));
    else if (f) {
      if (shut) card.push(say(el("span", { className: "bad" }, shut)));
      card.push(say(f.first ? `${plural(f.first, "file")} attached and counted as done. From now on, only files added after this show up here.` : f.new ? `${plural(f.new, "new file")}.` : shut && !f.files ? "" : el("span", { className: "good" }, `✓ Nothing new in ${plural(f.files, "file")}.`), waiting, f.first || f.new ? "" : took));
      if (f.new) card.push(el("p", { className: "acts" }, btn("Add to the list", takeNew, true)));
      card.push(say("Organize goes through everything you have, and lists what has the wrong name or is in the wrong folder. Then one click fixes it all."),
        el("p", { className: "acts" }, btn("Organize my library", organize, !f.new), link("Check for new files", checkLib), link("Change folders", () => show("settings"))));
    }
  }
  $("libCard").replaceChildren(...card);
  $("watch").checked = !!S.watch; $("tidy").checked = !!S.tidy; $("tidy").disabled = !S.watch;
  note("watchNote", !S.watch ? "" : !S.mediaFolders.length ? "Add a folder below to start." : lib.state === "checking" ? "Looking now…" : shut || (f?.first ? `${plural(f.first, "file")} counted as done. Only files added after this will show up.` : f ? `Last look: ${f.new || here ? plural(f.new || here, "new file") : "nothing new"} in ${plural(f.files, "file")}.` : ""), !!shut);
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
function setSay(s) {
  if (!s?.say) return null;
  if (s.full) return el("span", { className: "good" }, s.say);
  const out = el("span", { className: "missing" }, s.say);
  if (s.gaps?.length > 4) out.append(" ", el("button", { type: "button", className: "link flush", onclick: (e) => e.target.replaceWith(s.gaps.join(", ")) }, "Show which"));
  return out;
}
function why(group, extra = "") {
  const p = picks[group], f = fits[group];
  if (!p || !f?.length) return null;
  if (p.source === "youtube") {
    const y = f.find((x) => x.source === "youtube");
    return el("p", { className: "why2" }, `Using the season playlists on YouTube. ${y ? `Matched ${y.found.toLocaleString()} of ${plural(y.total, "file")} by title. ` : ""}`,
      el("button", { className: "link", onclick: async () => { const r = rows.find((x) => x.group === group); await call("ytseasons", { show: r.show }); await relookOne(group, r); } }, "Stop using them"));
  }
  const mine = f.find((x) => x.source === p.source && x.id === p.id);
  if (!mine) return el("p", { className: "why2" }, `Using ${site[p.source]}, picked by you.${extra} `, setSay(sets[group]));
  const titled = mine.named;
  const say = (x) => (titled ? `${site[x.source]} matches ${x.agree.toLocaleString()} of ${titled.toLocaleString()} titles` : `${site[x.source]} has ${x.found.toLocaleString()} of ${plural(x.total, "file")}`);
  // The other sites' scores are on hover, to keep this to one line.
  return el("p", { className: "why2", title: f.map(say).join("\n") }, `${S.source === "auto" && f[0] === mine && f.length > 1 ? "Best fit: " : ""}${say(mine)}.${extra} `,
    setSay(sets[group]));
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
const liveDirs = () => (S.mode === "folders" ? [] : dirs.filter((d) => look().under.has(d.from)));
// look is an index of the list, made once and used for everything that's drawn in one go. With
// a whole library on the list, going through every file for each row would freeze the window.
let looked = null;
const relist = () => { looked = null; };
function look() {
  if (looked) return looked;
  const under = new Map(), films = new Map(); // each folder and the first file in it, and each movie's files
  for (const r of rows) {
    const to = plans[r.path]?.to;
    climb(r.dir, under, r);
    if (to) climb(dirOf(to), under, r);
    if (r.kind === "movie") films.has(r.group) ? films.get(r.group).push(r) : films.set(r.group, [r]);
  }
  queueMicrotask(relist);
  return (looked = { under, films });
}
// climb notes a folder and all the ones around it, up to one that's been noted already.
function climb(dir, seen, what) {
  for (let d = dir; d && !seen.has(d); d = dirOf(d)) {
    seen.set(d, what);
    if (dirOf(d) === d) break;
  }
}
// foldersOf picks the folders that have any of these files in them.
function foldersOf(list, from) {
  if (!from.length || !list.length) return [];
  const seen = new Map();
  for (const r of list) { climb(r.dir, seen, 1); const to = plans[r.path]?.to; if (to) climb(dirOf(to), seen, 1); }
  return from.filter((d) => seen.has(d.from));
}
const chosenDirs = () => liveDirs().filter((d) => d.to && !offDirs.has(d.from));
const within = (p, dir) => p === dir || (p.startsWith(dir) && /[\\/]/.test(p[dir.length]));
// goAlong updates the list after folders were renamed, so its files are still found.
const at = (r, path) => ({ ...r, path, dir: path.replace(/[\\/][^\\/]*$/, ""), name: base(path) });
const dirOf = (p) => p.replace(/[\\/][^\\/]*$/, "");
function goAlong(done) {
  relist();
  for (const d of done) {
    const down = d.names && dirOf(d.to) === d.from; // an undo put these back in the inner folder
    const on2 = (p) => (down ? (d.names.some((n) => within(p, join(d.from, n))) ? d.to + p.slice(d.from.length) : p) : within(p, d.from) ? d.to + p.slice(d.from.length) : p);
    for (const r of rows) { r.path = on2(r.path); r.dir = on2(r.dir); r.root = on2(r.root); if (r.home) r.home = on2(r.home); }
    for (const set of [off, on]) for (const p of [...set]) if (on2(p) !== p) { set.delete(p); set.add(on2(p)); }
  }
}
const nested = (d) => d.to ? d.to === dirOf(d.from) : /two folders/.test(d.note);
function dirRow(d) {
  const tick = el("input", { type: "checkbox", "aria-label": "Rename the folder " + base(d.from), disabled: !d.to, checked: !!d.to && !offDirs.has(d.from), onchange: () => { tick.checked ? offDirs.delete(d.from) : offDirs.add(d.from); count(); } });
  return el("div", { className: "row" }, tick, el("div", { className: "old", title: d.from }, nested(d) || d.across ? `${base(dirOf(d.from))} \\ ${base(d.from)}` : base(d.from)), el("div", { className: "new" }, d.to ? el("span", { className: "name" }, d.across ? `${base(dirOf(d.to))} \\ ${base(d.to)}` : base(d.to)) : "Stays as it is", d.note || d.error ? el("span", { className: "why" + (d.to && !d.error ? " calm" : "") }, d.error || d.note) : null));
}
const dirsInView = (list) => list.filter((d) => view === "all" || (view === "rename") === !!d.to);
function dirSet() {
  const shown = dirsInView(liveDirs());
  if (!shown.length) return [];
  const can = shown.filter((d) => d.to);
  const all = el("input", { type: "checkbox", "aria-label": "Select every folder", disabled: !can.length, checked: can.length > 0 && can.every((d) => !offDirs.has(d.from)), onchange: () => { can.forEach((d) => (all.checked ? offDirs.delete(d.from) : offDirs.add(d.from))); draw(); } });
  return [el("section", { className: "set" }, el("div", { className: "sethead" }, all, el("h2", {}, "Folders"), el("span", { className: "count" }, plural(shown.length, "folder"))), ...shown.map(dirRow))];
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
      v.why = v.why.replace(/\.+$/, "");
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
// replanOne works out one show or movie again and leaves the rest of the list as it is, so
// a change to one file is quick however long the list. It falls back to the whole list when
// the change could reach other shows.
async function replanOne(group) {
  const mine = rows.filter((r) => r.group === group), lib = S.mode === "folders", p = picks[group];
  const roots = new Set(mine.map((r) => r.root));
  const twin = rows.some((r) => r.group !== group && r.kind === "show" && roots.has(r.root) && p && picks[r.group]?.name.toLowerCase() === p.name.toLowerCase());
  const near = (d) => mine.some((r) => within(r.path, d.from) || within(plans[r.path]?.to || "", d.from));
  const old = dirs.filter(near), shared = old.some((d) => rows.some((r) => r.group !== group && r.kind === "show" && within(r.path, d.from)));
  if (lib || !mine.length || twin || shared || mine.some((r) => !plans[r.path])) return replan();
  const no = ++planNo;
  try {
    const { files: r, sets: full, dirs: films } = await call("plan", { lift: !!S.seasonDirs, shelf: S.seasonDirs, keep, rows: mine, picks: p ? { [group]: p } : {}, mode: S.mode, library: S.library, show: S.showFmt, movie: S.movieFmt, movieDir: S.movieDirs, music: S.musicFmt, saved: S.source === "filebot" });
    if (no !== planNo) return;
    const now = Object.fromEntries(r.map((x) => [x.path, x]));
    const d = mine[0].kind === "show" ? await call("folders", { files: seasonFiles(mine, now), style: S.seasonDirs, shows: S.showDirs }) : [];
    if (no !== planNo) return;
    Object.assign(plans, now);
    dirs = [...dirs.filter((x) => !old.includes(x)), ...d, ...films];
    settleOld();
    delete sets[group]; Object.assign(sets, full);
    judgePairs(no);
  } catch (e) { note("scanNote", e.message, true); }
  draw();
}
const seasonFiles = (list, now) => list.filter((x) => x.kind === "show").map((x) => { const p = now[x.path], ok = !p?.aside && ["ready", "same"].includes(p?.status); return { dir: ok && p.to ? dirOf(p.to) : x.dir, show: picks[x.group]?.name || x.show, year: picks[x.group]?.year || x.year || 0, season: ok ? p.season : x.season, sure: ok && !!picks[x.group] && !p.guess && !x.loose && x.eps.length > 0 && !x.old }; });
async function replan(text = "Working out the new names") {
  const no = ++planNo;
  if (!rows.length) { dirs = []; return draw(); }
  const lib = S.mode === "folders";
  if (lib && !S.library) { plans = {}; draw(); return note("scanNote", "Choose the library folder under File and folder names to see new names.", true); }
  try {
    await joinSame();
    if (no !== planNo) return;
    const work = await loading(text, async () => {
      const { files: r, sets: full, dirs: films } = await call("plan", { lift: !lib && !!S.seasonDirs, shelf: S.seasonDirs, keep, rows, picks, mode: S.mode, library: S.library, show: lib ? S.showTree : S.showFmt, movie: lib ? S.movieTree : S.movieFmt, movieDir: lib ? "" : S.movieDirs, music: lib ? S.musicTree : S.musicFmt, saved: S.source === "filebot" });
      if (no !== planNo) return;
      const now = Object.fromEntries(r.map((p) => [p.path, p]));
      const files = seasonFiles(rows, now);
      const d = !lib && files.length ? await call("folders", { files, style: S.seasonDirs, shows: S.showDirs }) : [];
      return { now, full, dirs: [...d, ...films] };
    });
    if (no !== planNo || !work) return;
    plans = work.now; dirs = work.dirs; sets = work.full;
    settleOld();
    judgePairs(no);
  } catch (e) { note("scanNote", e.message, true); }
  draw();
}
// Files with a doubtful title only go ahead when ticked by hand.
const ticked = (r) => { const s = plans[r.path]?.status; return s === "ready" ? !off.has(r.path) : s === "doubt" && on.has(r.path); };
const chosen = () => rows.filter(ticked);
const left = (r) => r.old && !ticked(r); // came along with a new file, and stays as it is
const needsLook = (r) => !left(r) && !["ready", "same", "extra"].includes(plans[r.path]?.status) || plans[r.path].guess || r.error;
// The list can show every file, only what will be renamed, or only what needs a look.
let view = "";
const inView = (r, v = view) => v === "all" || (!plans[r.path] ? false : v === "look" ? needsLook(r) : !left(r) && plans[r.path].status === "ready" || on.has(r.path) || r.new && needsLook(r));
// The folders you added stay folded up behind one button.
let foldersOpen = false, readTook = "";
// rootState counts what each folder you added still needs.
const rootState = () => tally((r) => r.root, (d, root) => within(d.from, root));
// tally counts what each group of files still needs, with the season folders that go with it.
function tally(key, holds) {
  const roots = new Map();
  for (const r of rows) {
    const k = key(r);
    if (!roots.has(k)) roots.set(k, { all: 0, known: 0, rename: 0, same: 0, look: 0, left: 0, extra: 0, dirs: 0, did: 0, shows: new Set() });
    const n = roots.get(k), p = plans[r.path];
    n.all++;
    if (r.kind === "show") n.shows.add(r.group);
    if (!p) continue;
    n.known++;
    p.status === "extra" ? n.extra++ : left(r) && p.status !== "same" ? n.left++ : p.status === "ready" || on.has(r.path) ? n.rename++ : p.status === "same" ? (r.did ? n.did++ : n.same++) : n.look++;
  }
  for (const d of dirs) if (d.to) for (const [k, n] of roots) if (holds(d, k)) n.dirs++;
  for (const n of roots.values()) n.done = n.known === n.all && n.same + n.did + n.extra + n.left === n.all && !n.dirs;
  return roots;
}
function rootSay(n, checked) {
  if (n.known < n.all) return el("span", { className: "tag" }, plural(n.all, "file"));
  const shows = [...n.shows].map((g) => sets[g]).filter((s) => s?.say), full = shows.filter((s) => s.full).length;
  // One show gets its own words; for several, how many have nothing missing.
  const set = n.shows.size === 1 ? setSay(shows[0]) : full ? el("span", { className: full === n.shows.size ? "good" : "" }, `Nothing missing in ${full === n.shows.size ? "any" : full} of ${n.shows.size} shows.`) : null;
  const move = [n.rename && plural(n.rename, "file"), n.dirs && plural(n.dirs, "folder")].filter(Boolean).join(" and ");
  const did = n.did && `${n.did.toLocaleString()} renamed`, same = n.same && `${n.same.toLocaleString()} already right`;
  const mark = checked ? "" : "✓ ";
  const say = n.done ? (n.did ? `${mark}Rename complete, ${n.same ? [did, same].join(", ") : plural(n.did, "file")}.` : `${mark}${n.same === 1 ? "Its 1 file is" : `All ${n.same.toLocaleString()} files are`} already right.`)
    : [move && `${move} to rename`, n.look && `${n.look.toLocaleString()} to look at`, did, same, n.left && `${n.left.toLocaleString()} left alone`].filter(Boolean).join(", ") + ".";
  return el("span", { className: "tag" }, el("span", { className: n.done ? "good" : "" }, say), set ? " " : null, set, n.extra ? ` Plus ${plural(n.extra, "extra")}.` : null);
}
function drawFolders() {
  const roots = rootState();
  const btn = $("foldersBtn"), list = [...roots].sort((a, b) => base(a[0]).localeCompare(base(b[0]), undefined, { numeric: true }));
  btn.textContent = list.length === 1 ? (base(list[0][0]) || list[0][0]) + (list[0][1].done ? ", done" : "") : plural(list.length, "folder") + (list.some(([, n]) => n.done) ? `, ${list.filter(([, n]) => n.done).length.toLocaleString()} done` : "");
  btn.title = readTook;
  btn.setAttribute("aria-expanded", String(foldersOpen));
  $("folders").hidden = !foldersOpen || !list.length;
  $("folders").replaceChildren(...list.map(([p, n]) => el("li", { title: p }, el("span", {}, base(p) || p), rootSay(n),
    el("button", { type: "button", className: "link", "aria-label": `Remove ${base(p)} from the list`, onclick: () => { rows = rows.filter((r) => r.root !== p); draw(); replan(); } }, "Remove"))));
  const n = { all: rows.length, rename: rows.filter((r) => inView(r, "rename")).length, look: rows.filter((r) => inView(r, "look")).length };
  const say = { all: "Every file", rename: rows.some((r) => r.new) ? "Only new files" : "Only what will be renamed", look: "Only what needs a look" };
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
    const ask = list.filter((r) => r.kind !== "music" && r.kind !== "extra");
    if (ask.length) {
      const saved = await working("Checking", ask.length, () => call("saved", { paths: ask.map((r) => r.path) })).catch(fail);
      for (const r of ask) if (saved?.[r.path]) {
        r.known = saved[r.path];
        r.orig ??= { kind: r.kind, group: r.group, show: r.show };
        Object.assign(r, { kind: r.known.kind, show: r.known.name, group: `${r.known.kind}:${r.known.name.toLowerCase()}` });
      }
    }
  } else {
    const groups = new Map(list.filter((x) => x.group && x.kind !== "music" && x.kind !== "extra" && !found[x.group]).map((x) => [x.group, x]));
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

// joinSame puts files back together when their names spell one show two ways, such as
// "Law Night Patrol" and "Night Patrol". They have to sit in the same folder you added, and
// have found the same show or one with the same name.
async function joinSame() {
  if (S.source === "filebot") return;
  const kinds = new Map();
  for (const r of rows) if (r.kind === "show" && picks[r.group]) {
    if (!kinds.has(r.group)) kinds.set(r.group, { group: r.group, show: r.show, n: 0, roots: new Set(), years: new Set() });
    const k = kinds.get(r.group);
    k.n++; k.roots.add(r.root);
    if (r.year) k.years.add(r.year);
  }
  const main = [], into = new Map();
  for (const k of [...kinds.values()].sort((a, b) => b.n - a.n)) {
    const p = picks[k.group];
    const same = main.find((m) => { const q = picks[m.group];
      return [...k.roots].some((x) => m.roots.has(x)) && ((p.source === q.source && p.id === q.id) || (p.name.toLowerCase() === q.name.toLowerCase() && ![...k.years].some((y) => m.years.size && !m.years.has(y)))); });
    if (same) into.set(k.group, same); else main.push(k);
  }
  if (!into.size) return;
  for (const r of rows) {
    const m = into.get(r.group);
    if (!m) continue;
    r.orig ??= { kind: r.kind, group: r.group, show: r.show };
    Object.assign(r, { group: m.group, show: m.show });
  }
  for (const g of into.keys()) { delete picks[g]; delete fits[g]; delete found[g]; if (openKey === g) openKey = into.get(g).group; }
  // More files can point to a better list, so the joined show is checked again as one. A
  // show you picked yourself stays picked.
  for (const m of new Set(into.values())) {
    const kept = picks[m.group], best = fits[m.group]?.[0], mine = !best || best.source !== kept.source || best.id !== kept.id;
    if (kept.source === "youtube") continue;
    const got = await call("match", { name: m.show, year: rows.find((r) => r.group === m.group).year, items: rows.filter((r) => r.group === m.group) });
    found[m.group] = got.list; fits[m.group] = got.fits;
    picks[m.group] = (mine && got.list.find((c) => c.source === kept.source && c.id === kept.id)) || got.list[got.best] || kept;
  }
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
  relist();
  findHomes();
  drawLib();
  $("empty").hidden = rows.length > 0;
  drawPats();
  $("foot").hidden = $("clear").hidden = rows.length === 0;
  $("tools").hidden = rows.length === 0;
  drawFolders();
  $("movieFrom").hidden = !rows.some((r) => r.kind === "movie");
  const groups = new Map();
  for (const r of rows) {
    const k = keyOf(r);
    if (k === "unknown") continue; // these get their own box at the bottom
    if (!groups.has(k)) groups.set(k, []);
    groups.get(k).push(r);
  }
  for (const l of groups.values()) l.sort((a, b) => a.season - b.season || (a.eps[0] || a.abs) - (b.eps[0] || b.abs) || a.name.localeCompare(b.name));
  const order = [...groups].sort((a, b) => rank(a[0]) - rank(b[0]) || nameOf(a[0]).localeCompare(nameOf(b[0]), undefined, { numeric: true }));
  folded = order.length > 1;
  const right = (what) => el("p", { className: "note nothing" }, what, el("button", { className: "link", onclick: () => { view = "all"; draw(); } }, "Show every file"));
  if (folded) drawFolded(order);
  else {
    $("list").replaceChildren(...dirSet(), ...order.map(([k, l]) => [k, l.filter((r) => r.kind !== "extra" && inView(r)), l.filter((r) => r.kind === "extra" && plans[r.path])]).filter(([, l, x]) => l.length || x.length).map(([k, l, x]) => el("section", { className: "set" }, l.length ? head(k, l) : null, ...l.map(row), extrasOf(x))));
    if (order.length && !$("list").querySelector(".row:not(.extra)") && !$("list").querySelector(".sethead") && rows.every((r) => plans[r.path])) $("list").prepend(right([...rootState().values()].every((n) => n.done) ? el("span", { className: "good" }, "✓ Everything here is already right. ") : view === "rename" ? "Nothing here needs renaming. " : "Nothing needs a look. "));
  }
  $("list").append(...leftovers());
  count();
}
// With several shows on the list, each one folds to a line. One is open at a time, and that
// is the one the smaller button at the bottom renames. Finished ones move below the rest and
// show a check.
let folded = false, openKey = "", wasDone = new Set();
const keyOf = (r) => (r.kind === "show" ? r.group : r.kind === "extra" ? homes.get(r.home) || "unknown" : r.kind);
// homes ties each folder that has extras to the show or movie it belongs to: the one with
// the most files in there.
let homes = new Map();
function findHomes() {
  const votes = new Map(rows.filter((r) => r.kind === "extra").map((r) => [r.home, new Map()]));
  homes = new Map();
  if (!votes.size) return;
  for (const r of rows) {
    if (r.kind !== "show" && r.kind !== "movie") continue;
    for (let d = r.dir, i = 0; i < 12; i++) {
      const v = votes.get(d);
      if (v) { const k = keyOf(r); v.set(k, (v.get(k) || 0) + 1); }
      const up = d.replace(/[\\/][^\\/]*$/, "");
      if (up === d) break;
      d = up;
    }
  }
  for (const [d, v] of votes) if (v.size) homes.set(d, [...v].sort((a, b) => b[1] - a[1])[0][0]);
}
const nameOf = (k) => ({ movie: "Movies", music: "Music" })[k] || picks[k]?.name || rows.find((r) => r.group === k)?.show || "";
function heading(k) {
  if (!folded) return el("h2", {}, nameOf(k));
  return el("h2", {}, el("button", { type: "button", className: "fold", "aria-expanded": String(k === openKey), onclick: () => openOne(k) }, nameOf(k)));
}
function openOne(k) {
  openKey = openKey === k ? "" : k;
  extrasOpen = false;
  draw();
  const s = $("list").querySelector(".set.open");
  const y = s?.getBoundingClientRect().top;
  if (s && (y < $("top").getBoundingClientRect().bottom || y > innerHeight * .6)) s.scrollIntoView({ block: "start" });
  ($("list").querySelector(".set.open .fold") || [...$("list").querySelectorAll(".fold")].find((b) => b.dataset.key === k))?.focus({ preventScroll: true });
}
// leftovers lists the files Spool can't name in a box of their own, under the folder each
// one is in, so they don't look like one more show.
let looseOpen = false, extrasOpen = false;
const steps = (p) => p.split(/[\\/]/).filter(Boolean);
function byFolder(list, label) {
  const m = new Map();
  for (const r of list) { const k = label(r); if (!m.has(k)) m.set(k, []); m.get(k).push(r); }
  return [...m].sort((a, b) => a[0].localeCompare(b[0], undefined, { numeric: true }));
}
const tallies = (groups) => groups.slice(0, 5).map(([n, l]) => (groups.length === 1 ? n : `${n}, ${l.length.toLocaleString()}`)).join("; ") + (groups.length > 5 ? `; and ${plural(groups.length - 5, "more folder")}` : "");
function folderRows([where, files]) {
  files.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
  // When every file in a folder is left for the same reason, say it once.
  const whys = new Set(files.map((r) => (r.error ? "" : plans[r.path].note || ""))), why = whys.size === 1 && files.length > 1 ? [...whys][0] : "";
  const many = why.startsWith("An extra") ? "Extra or half episodes that no list covers." : why.replace("what this is", "what these are").replace("the name you want", "the names you want");
  return [el("p", { className: "where" }, el("b", {}, where), ` ${plural(files.length, "file")}. ${many}`), ...files.map((r) => { const line = row(r); if (why) line.classList.add("said"); return line; })];
}
function leftovers() {
  const list = rows.filter((r) => keyOf(r) === "unknown" && plans[r.path] && plans[r.path].status !== "same");
  if (!list.length) return [];
  const top = (r) => base(r.root) || r.root, one = list.length === 1;
  return [el("section", { className: "loose", "aria-label": "Files Spool can't name" },
    el("p", {}, el("button", { type: "button", className: "fold", "aria-expanded": String(looseOpen), onclick: () => { looseOpen = !looseOpen; draw(); $("list").querySelector(".loose .fold").focus({ preventScroll: true }); } }, `${plural(list.length, "file")} Spool can't name`), el("span", { className: "tag" }, `In ${tallies(byFolder(list, top))}`)),
    el("p", { className: "note" }, `${one ? "It isn't" : "These aren't"} part of a show or movie Spool knows, so ${one ? "it stays" : "they stay"} as ${one ? "it is" : "they are"} unless you type a name.`),
    ...(looseOpen ? byFolder(list, (r) => [top(r), ...steps(r.dir.slice(r.root.length))].join(" \\ ")).flatMap(folderRows) : []))];
}
// extrasOf lists the trailers, clips and songs in a show's own folder, at the end of the show.
function extrasOf(list) {
  if (!list.length) return null;
  const inside = (r) => (r.kind === "extra" && homes.get(r.home) === "movie" ? [base(r.home)] : []).concat(steps(r.dir.slice(r.home.length)));
  return el("div", { className: "extras" },
    el("p", {}, el("button", { type: "button", className: "fold", "aria-expanded": String(extrasOpen), onclick: () => { extrasOpen = !extrasOpen; draw(); $("list").querySelector(".extras .fold")?.focus({ preventScroll: true }); } }, `Extras, ${list.length.toLocaleString()}`), el("span", { className: "tag" }, `${tallies(byFolder(list, (r) => inside(r)[0] || "In the show's folder"))}. They keep their names.`)),
    ...(extrasOpen ? byFolder(list, (r) => inside(r).join(" \\ ") || "In the show's folder").flatMap(folderRows) : []));
}
function drawFolded(order) {
  const live = liveDirs(), holds = new Map();
  for (const x of rows) if (x.kind === "show" || x.kind === "movie") { climb(x.dir, holds, x); const to = plans[x.path]?.to; if (to) climb(dirOf(to), holds, x); }
  const own = new Map(live.map((d) => { const r = holds.get(d.from); return [d, r && keyOf(r)]; }));
  const state = tally(keyOf, (d, k) => own.get(d) === k);
  // A show folds up when it's finished, and can still be opened again.
  if (state.get(openKey)?.done && !wasDone.has(openKey)) openKey = "";
  wasDone = new Set([...state].filter(([, n]) => n.done).map(([k]) => k));
  const line = ([k, every]) => {
    const list = every.filter((r) => r.kind !== "extra"), extra = every.filter((r) => r.kind === "extra" && plans[r.path]);
    const n = state.get(k), mine = live.filter((d) => own.get(d) === k);
    if (k === openKey) {
      let shown = list.filter((r) => inView(r));
      const folders = dirsInView(mine);
      if (!shown.length && !folders.length) shown = list.filter(needsLook);
      if (!shown.length && !folders.length) shown = list;
      return el("section", { className: "set open" }, head(k, shown.length ? shown : list), ...(folders.length ? [el("p", { className: "sub" }, "Folders"), ...folders.map(dirRow), shown.length ? el("p", { className: "sub" }, "Files") : null] : []), ...shown.map(row), extrasOf(extra));
    }
    const can = list.filter((r) => plans[r.path]?.status === "ready" && !left(r)), dirs = mine.filter((d) => d.to), some = can.some(ticked) || dirs.some((d) => !offDirs.has(d.from));
    const all = el("input", { type: "checkbox", "aria-label": `Rename ${nameOf(k)}`, disabled: !can.length && !dirs.length, checked: some, onchange: () => {
      can.forEach((r) => (all.checked ? off.delete(r.path) : off.add(r.path)));
      dirs.forEach((d) => (all.checked ? offDirs.delete(d.from) : offDirs.add(d.from)));
      draw();
    } });
    all.indeterminate = some && (can.some((r) => !ticked(r)) || dirs.some((d) => offDirs.has(d.from)));
    const h = heading(k);
    h.firstChild.dataset.key = k;
    return el("section", { className: "set line", onclick: (e) => { if (!e.target.closest("button, input")) openOne(k); } }, n.done ? el("span", { className: "good check", "aria-hidden": "true" }, "✓") : all, h, rootSay(n, true));
  };
  const done = order.filter(([k]) => state.get(k).done), todo = order.filter(([k]) => !state.get(k).done && (view !== "look" || state.get(k).known < state.get(k).all || k === openKey || rows.some((r) => keyOf(r) === k && inView(r))));
  const out = todo.map(line);
  if (!todo.length) out.push(el("p", { className: "note nothing" }, done.length === order.length ? el("span", { className: "good" }, rows.some((r) => keyOf(r) === "unknown") ? "✓ Every show and movie here is already right." : "✓ Everything here is already right.") : "Nothing needs a look."));
  out.push(...done.map(line));
  $("list").replaceChildren(...out);
}
const rank = (k) => ({ movie: 1, music: 2 })[k] || 0;
const title = (c) => `${c.name}${c.year || c.country ? ` (${[c.year || "", c.country].filter(Boolean).join(", ")})` : ""}`;
const titleIn = (c, group) => title(c) + (new Set(found[group].map((x) => x.source)).size > 1 ? ` on ${site[c.source]}` : "");

function options(group) {
  const s = el("select", { "aria-label": "Match", onchange: () => { unfix(group); if (s.value === "") delete picks[group]; else picks[group] = found[group][s.value]; s.disabled = true; replanOne(group); } },
    el("option", { value: "", selected: !picks[group] }, "Best guess from the file name"),
    ...found[group].map((c, i) => el("option", { value: i, selected: picks[group] === c }, titleIn(c, group))));
  return s;
}

function head(k, list) {
  const ready = list.filter((r) => plans[r.path]?.status === "ready" && !r.old).length;
  const same = list.filter((r) => plans[r.path]?.status === "same").length;
  const doubt = list.filter((r) => plans[r.path]?.status === "doubt");
  const moved = list.filter((r) => plans[r.path]?.moved && plans[r.path].status === "ready").length;
  const guessed = list.filter((r) => plans[r.path]?.guess).length;
  const allDoubt = doubt.length > 0 && doubt.every((r) => on.has(r.path));
  const all = el("input", { type: "checkbox", "aria-label": "Select every file in this group", checked: ready > 0 && list.every((r) => r.old || !off.has(r.path)), disabled: !ready,
    onchange: () => { list.filter((r) => !r.old).forEach((r) => (all.checked ? off.delete(r.path) : off.add(r.path))); draw(); } });
  const n = el("span", { className: "count" }, `${plural(list.length, "file")}${same ? `, ${same} already right` : ""}`);
  if (k === "music") {
    const how = el("select", { "aria-label": "How to name songs", onchange: async () => {
      const sound = how.value === "sound";
      if (sound && !hasKey("sound")) return void (how.value = "tags");
      try { await readMusic(rows.filter((r) => r.kind === "music"), sound); bySound = sound; note("scanNote", ""); } catch (e) { note("scanNote", e.message, true); }
      replan();
    } }, el("option", { value: "tags", selected: !bySound }, "Use the tags in each file"), el("option", { value: "sound", selected: bySound }, "Match by sound, AcoustID"));
    return el("div", { className: "sethead" }, all, heading(k), how, n);
  }
  if (k === "movie") return el("div", { className: "sethead" }, all, heading(k), n);
  const f = list[0], opts = found[k];
  const box = el("input", { value: f.show, "aria-label": "Show name to search for" });
  const again = el("form", { onsubmit: async (e) => {
    e.preventDefault();
    try { await lookup(k, "show", box.value, 0); f.asked = box.value; await replan(); if (!found[k].length) note("scanNote", `No show called "${box.value}" was found.`, true); } catch (x) { note("scanNote", x.message, true); }
  } }, box, el("button", {}, "Search"));
  again.hidden = !!opts?.length || !opts;
  const link = el("input", { placeholder: "Paste the channel or playlist link", "aria-label": "YouTube channel or playlist link", spellcheck: false });
  const tube = el("form", { className: "tube", hidden: true, onsubmit: (e) => { e.preventDefault(); if (link.value.trim()) busy(e.target.querySelector("button"), () => usePlaylists(k, f.show, link.value)); } }, link, el("button", {}, "Use these seasons"));
  return el("div", { className: "sethead" }, all, heading(k),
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
    onchange: () => { if (p.status === "doubt") tick.checked ? on.add(r.path) : on.delete(r.path); else tick.checked ? off.delete(r.path) : off.add(r.path); drawFolders(); count(); } });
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
  if (r.kind === "movie" && found[r.group]?.length && (found[r.group].length > 1 || !picks[r.group])) {
    const which = () => el("label", { className: "which" }, "Which movie is it?", options(r.group));
    // With the year in its name and a match for it, the choice stays out of the way.
    const sure = picks[r.group] && r.year && picks[r.group].year === r.year;
    cell.append(sure ? el("button", { type: "button", className: "link flush pick", onclick: (e) => { const w = which(); e.target.replaceWith(w); w.querySelector("select").focus(); } }, "Different movie?") : which());
  }
  return el("div", { className: `row ${p.status || ""}${r.kind === "movie" ? " film" : ""}` }, tick, el("div", { className: "old", title: r.path }, ...lit(r.name)), cell, r.kind === "movie" ? solo(() => filmOf(r), "one", true) : null);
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
    off.delete(r.path); on.delete(r.path); s.disabled = true; replanOne(r.group);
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
    const { files: [p] } = await call("plan", { lift: S.mode !== "folders" && !!S.seasonDirs, shelf: S.seasonDirs, rows: [r], picks: {}, mode: S.mode, library: S.library, show: S.showFmt, movie: S.movieFmt });
    if (r.newName !== name) return;
    const same = p.to.toLowerCase();
    if (p.status === "ready" && rows.some((x) => x !== r && plans[x.path]?.to?.toLowerCase() === same)) Object.assign(p, { status: "clash", note: "Two of your files would get this name" });
    plans[r.path] = p;
    if (line.isConnected && !line.querySelector(".new input")) redraw();
  } catch (e) { note("scanNote", e.message, true); }
}

// filesOf counts what a rename would move, with the captions and notes that go along.
const filesOf = (list) => list.reduce((a, r) => a + 1 + (plans[r.path].with?.length || 0) + (plans[r.path].first?.length || 0), 0);
const sayMoves = (n, f) => [n && plural(n, "file"), f && plural(f, "folder")].filter(Boolean).join(" and ");
// Season folders that hold these files, now or once they've moved.
const dirsFor = (list, live = chosenDirs()) => foldersOf(list, live);
// filmOf gives a movie's button everything that belongs to it, such as its captions. Only
// the first row that will be renamed gets the button, and a video comes before captions.
const captions = /\.(srt|ass|ssa|sub|idx|vtt|smi|sup)$/i;
function filmOf(r) {
  const all = look().films.get(r.group) || [], go = all.filter((x) => ticked(x) && inView(x));
  return r === (go.find((x) => !captions.test(x.ext)) || go[0]) ? all : [];
}
// onItsOwn lists what can be renamed on its own: each show, each movie, and the music together.
const jobOf = (r) => (r.kind === "show" ? "show " + r.group : r.kind === "movie" ? "movie " + r.group : r.kind === "extra" ? "show " + keyOf(r) : r.kind);
function onItsOwn(live) {
  const from = new Set(live.map((d) => d.from)), known = new Map();
  const inOne = (dir) => { if (!known.has(dir)) { const up = dirOf(dir); known.set(dir, from.has(dir) || (up !== dir && inOne(up))); } return known.get(dir); };
  return new Set(rows.filter((r) => ticked(r) || (from.size && inOne(r.dir))).map(jobOf));
}
// solo makes a button that renames one show, movie or folder and leaves the rest alone.
// It hides when it would do the same as the big button.
let solos = [], several = false;
function solo(of, className, short) {
  const b = el("button", { type: "button", className, onclick: () => { const list = of(); renameThese(list.filter(ticked), dirsFor(list)); } });
  const label = (live) => {
    const list = of(), what = sayMoves(filesOf(list.filter(ticked)), dirsFor(list, live).length);
    b.hidden = !what || !several;
    b.textContent = short ? "Rename" : `Rename ${what}`;
    b.title = short ? `Rename only this, ${what}` : "Rename only this one";
  };
  label(chosenDirs()); solos.push([b, label]);
  return b;
}
function count() {
  relist();
  const live = chosenDirs(), n = filesOf(chosen()), f = live.length;
  several = onItsOwn(live).size > 1;
  $("go").textContent = n || f ? `Rename ${several ? "all " : ""}${sayMoves(n, f)}` : "Nothing to rename";
  $("go").disabled = !n && !f || renaming || loads > 0;
  const mine = folded && openKey ? rows.filter((r) => keyOf(r) === openKey) : [];
  const what = sayMoves(filesOf(mine.filter(ticked)), dirsFor(mine, live).length);
  $("goOne").hidden = !several || !what;
  $("goOne").textContent = `Rename ${({ movie: "the movies", music: "the music" })[openKey] || nameOf(openKey)}`;
  $("goOne").title = `Rename only this, ${what}`;
  $("goHint").hidden = !several || !folded || !!openKey;
  solos = solos.filter(([b]) => b.isConnected);
  for (const [, label] of solos) label(live);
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
$("go").onclick = () => renameThese(chosen(), chosenDirs());
$("goOne").onclick = () => { const mine = rows.filter((r) => keyOf(r) === openKey); renameThese(mine.filter(ticked), dirsFor(mine)); };
async function renameThese(list, dirs) {
  if (renaming || loads) return;
  renaming = true;
  lock();
  try { await renameNow(list, dirs); } finally { renaming = false; lock(); }
}
async function renameNow(list, dirs) {
  if (!list.length && !dirs.length) return;
  const odd = list.filter((r) => plans[r.path].status === "doubt").length;
  if (odd && !(await sure(odd, list.length))) return;
  const spare = list.find((r) => plans[r.path].aside || plans[r.path].first);
  if (spare && !(await dupesReady(spare))) return;
  const moves = list.flatMap((r) => { const p = plans[r.path]; return [...(p.first || []), { from: r.path, to: p.to, aside: !!p.aside, filed: !!p.filed }, ...(p.with || []).map((m) => ({ ...m, aside: !!p.aside }))]; });
  const folders = dirs.map((d) => ({ from: d.from, to: d.to, across: !!d.across }));
  try {
    const b = await working("Renaming", moves.length + folders.length, () => call("rename", { folders, moves }), !folders.length ? "file" : moves.length ? "both" : "folder");
    renames++;
    const bad = Object.fromEntries(b.moves.filter((m) => m.error).map((m) => [m.from, m.error]));
    const ok = b.moves.length - Object.keys(bad).length;
    const gone = new Map(b.moves.filter((m) => !m.error).map((m) => [m.from, m]));
    // Renamed files stay on the list under their new names, so the counts add up. Copies
    // that were set aside leave it.
    rows = rows.flatMap((r) => {
      const m = gone.get(r.path);
      if (!m) return [r];
      moved.set(r.path, r); on.delete(r.path);
      return m.aside ? [] : [{ ...at(r, m.to), did: true }];
    });
    rows.forEach((r) => (r.error = !bad[r.path] ? "" : /^in use/.test(bad[r.path]) ? `I${bad[r.path].slice(1)}. Try again once it's closed.` : "Not renamed: " + bad[r.path]));
    note("scanNote", ok < b.moves.length ? `${plural(b.moves.length - ok, "file")} couldn't be renamed. The reason is next to each one.` : "", ok < b.moves.length);
    const went = (b.folders || []).filter((f) => !f.error), stuck = (b.folders || []).filter((f) => f.error);
    goAlong(went);
    const cleared = (b.gone || []).filter((d) => !d.why).length, kept = (b.gone || []).filter((d) => d.why);
    if (kept.length) note("scanNote", `Moved the episodes, but left ${plural(kept.length, "folder")} in place. ${base(kept[0].dir)}: ${kept[0].why}.`, true);
    if (stuck.length) note("scanNote", `Couldn't rename ${plural(stuck.length, "folder")}. ${base(stuck[0].from)}: ${stuck[0].error}.`, true);
    await replan("Refreshing the list");
    toast(`Renamed ${[ok && plural(ok, "file"), went.length && plural(went.length, "folder")].filter(Boolean).join(" and ") || "nothing"} in ${secs(b.ms)}.${cleared ? ` Removed ${plural(cleared, "empty folder")}.` : ""}`, ok || went.length ? "Undo" : "", () => undo([b.id], ok));
  } catch (e) { note("scanNote", e.message, true); }
  count();
}

function drawMode() {
  document.querySelectorAll("[name=mode]").forEach((r) => (r.checked = r.value === S.mode));
  $("library").hidden = S.mode !== "folders";
  $("library").textContent = S.library || "Choose library folder";
  drawPats();
}
$("useDefaults").onclick = async () => {
  const keys = ["mode", "view", "showFmt", "showTree", "seasonDirs", "showDirs", "movieFmt", "movieTree", "movieDirs", "musicFmt", "musicTree", "movieSource", "ytQuality", "ytThumb", "ytSubs", "ytPause", "ytPauseSecs", "updates", "tidy"];
  const was = Object.fromEntries(keys.map((k) => [k, S[k]]));
  was.episodeSource = S.source;
  const again = () => { view = S.view || "all"; rows.length ? relook() : draw(); };
  try { S = await call("defaults"); drawState(); again(); toast("Every choice is back to the default.", "Undo", async () => { await save(was); again(); }); } catch (e) { toast(e.message); }
};
async function save(change) { S = await call("settings", change); drawState(); }
document.querySelectorAll("[name=mode]").forEach((r) => (r.onchange = async () => { await save({ mode: r.value }); note("scanNote", ""); renamed(); }));
$("library").onclick = async () => { const p = await pickFolder("Choose your library folder", S.library || S.lastFolder); if (p) { await save({ library: p }); note("scanNote", ""); renamed(); } };

/* Naming styles, picked by example */
const samples = {
  show: { n: "Lantern Bay", y: "2019", s: "2", s00: "02", e: "1", e00: "01", s00e00: "S02E01", sxe: "2x01", t: "The Last Ferry", date: "2020-09-20" },
  movie: { n: "The Paper Rocket", y: "2021", quality: "2160p" },
  showDirs: { n: "Lantern Bay", y: "2019" },
  seasonDirs: { s: "2", s00: "02" },
  movieDirs: { n: "The Paper Rocket", y: "2021" },
  music: { n: "The Porch Owls", artist: "The Porch Owls", albumartist: "The Porch Owls", album: "Slow Rain", y: "2018", track: "11", disc: "1", t: "Paper Boats" },
};
const parts = {
  show: [["n", "Show name"], ["y", "Year"], ["s00e00", "S02E01"], ["sxe", "2x01"], ["s00", "Season number"], ["t", "Episode title"], ["date", "Air date"]],
  movie: [["n", "Movie name"], ["y", "Year"], ["quality", "Quality"]],
  showDirs: [["n", "Show name"], ["y", "Year"]],
  seasonDirs: [["s00", "Season, 02"], ["s", "Season, 2"]],
  movieDirs: [["n", "Movie name"], ["y", "Year"]],
  music: [["artist", "Artist"], ["albumartist", "Album artist"], ["album", "Album"], ["y", "Year"], ["disc", "Disc number"], ["track", "Track number"], ["t", "Song title"]],
};
// The first of each is the default.
const styles = {
  showFmt: ["{n} - {s00e00} - {t}", "{n} ({y}) - {s00e00} - {t}", "{n} - {sxe} - {t}", "{n} {s00e00} {t}", "{n} - {s00e00}", "{s00e00} - {t}"],
  showTree: ["{n}/S{s00}/{n} - {s00e00} - {t}", "{n} ({y})/Season {s00}/{n} ({y}) - {s00e00} - {t}", "{n}/Season {s00}/{n} - {s00e00} - {t}", "{n}/Season {s}/{n} - {s00e00} - {t}", "{n}/Season {s00}/{n} - {sxe} - {t}", "{n}/{n} - {s00e00} - {t}"],
  movieFmt: ["{n} ({y}) - {quality}", "{n} ({y})", "{n} ({y}) ({quality})", "{n} - {y}", "{n}"],
  movieDirs: ["{n} ({y})", "{n}", ""],
  seasonDirs: ["S{s00}", "Season {s00}", "Season {s}", ""],
  showDirs: ["", "{n}", "{n} ({y})"],
  movieTree: ["{n} ({y})/{n} ({y}) - {quality}", "Movies/{n} ({y})/{n} ({y}) - {quality}", "{n} ({y})/{n} ({y})", "{n} ({y})", "{n}/{n}"],
  musicFmt: ["{track} - {artist} - {t}", "{track} - {t}", "{artist} - {t}", "{artist} - {album} - {track} - {t}"],
  musicTree: ["Music/{albumartist}/{album} ({y})/{track} - {t}", "{albumartist}/{album} ({y})/{track} - {t}", "{albumartist}/{album}/{track} - {t}", "{albumartist}/{album}/{track} - {artist} - {t}"],
};
const kindOf = (k) => k.replace(/Fmt|Tree/, "");
// example fills a style in the way rename.go does, for a made-up title.
const example = (k, style) => style.replace(/\{(\w+)\}/g, (_, x) => samples[kindOf(k)][x] || "").split(/[\\/]/)
  .map((p) => p.replace(/\(\)|\[\]/g, "").replace(/\s+/g, " ").replace(/( - )(- )+/g, " - ").replace(/^[ -]+|[ .-]+$/g, "")).filter(Boolean).join(" \\ ");
function fillStyles(sel, k) {
  const list = styles[k].includes(S[k]) ? styles[k] : [S[k], ...styles[k]];
  const say = (s) => (s ? example(k, s) : "Leave as they are") + (!styles[k].includes(s) ? "  (yours)" : "");
  sel.replaceChildren(...list.map((s) => el("option", { value: s }, say(s))), el("option", { value: "own" }, "Make my own…"));
  sel.value = S[k];
  sel.onchange = async () => {
    const pick = sel.value === "own" ? await makeOwn(k) : sel.value;
    if (!pick && sel.value !== "") return void (sel.value = S[k]);
    try { await save({ [k]: pick }); sel.value = S[k]; renamed(); } catch (e) { sel.value = S[k]; toast(e.message); }
  };
}
// The naming choices live in one window. The button that opens it shows how names look now.
function sampleOf(kind) {
  const folder = (k, none) => (S[k] ? example(k, S[k]) : none), end = kind === "music" ? ".mp3" : ".mkv";
  if (S.mode === "folders") return [base(S.library || "") || "Your library", example(kind + "Tree", S[kind + "Tree"]) + end].join(" \\ ");
  const dirs = { show: [folder("showDirs", "Your show folder"), folder("seasonDirs", "Your season folder")], movie: [folder("movieDirs", "Your folder")], music: [] }[kind];
  return [...dirs, example(kind + "Fmt", S[kind + "Fmt"]) + end].join(" \\ ");
}
function drawPats() {
  const kinds = ["show", "movie", "music"], on = kinds.filter((k) => rows.some((r) => r.kind === k));
  for (const p of document.querySelectorAll("[data-look]")) p.textContent = sampleOf(p.dataset.look);
  for (const b of document.querySelectorAll(".fmtLook")) b.replaceChildren(...(b.closest("footer") && on.length ? on : ["show", "movie"]).map((k) => el("span", {}, sampleOf(k))));
  $("fmtBox").dataset.mode = S.mode;
}
let namesChanged = false;
for (const b of document.querySelectorAll("button.fmt")) b.onclick = () => { namesChanged = false; $("fmtBox").showModal(); };
// A long list is only worked out again once, when the window closes.
$("fmtBox").onclose = () => { if (namesChanged) replan(); };
const renamed = () => ($("fmtBox").open ? (namesChanged = true) : replan());
function makeOwn(k) {
  const box = $("ownText"), kind = kindOf(k), tree = k.endsWith("Tree");
  // Folders need enough in their name for Spool, and Plex, to know what they are.
  const wrong = { seasonDirs: (s) => (/(?:^|[\s._-])(?:season|series|s)[\s.-]*\d+(?:[\s._-]|$)/i.test(s) ? "" : "Start it with S or Season, such as S02"), showDirs: () => (box.value.includes("{n}") ? "" : "Add the show name"), movieDirs: () => (box.value.includes("{n}") ? "" : "Add the movie name") }[k];
  const look = () => { let made = /\{\w+\}/.test(box.value) && [...box.value.matchAll(/\{(\w+)\}/g)].every((m) => m[1] in samples[kind]) ? example(k, box.value) : ""; const no = made && k.endsWith("Dirs") ? (/[\\/]/.test(box.value) ? "This names one folder, so leave out the slash" : wrong(made)) : ""; if (no) made = ""; $("ownLook").textContent = made || no || "Add at least one part"; $("ownSave").disabled = !made; };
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
async function undo(ids, total, only = {}) {
  try {
    const back = await working("Putting back", total, () => call("undo", { ids, only })), m = back.moves;
    goAlong(back.folders);
    const bad = m.filter((x) => x.error).length;
    const now = new Map(m.filter((x) => !x.error).map((x) => [x.from, x.to])), have = new Set();
    rows = rows.map((r) => { const to = now.get(r.path); if (to) have.add(to); return to ? moved.get(to) || { ...at(r, to), did: false } : r; });
    for (const r of rows) have.add(r.path);
    for (const to of now.values()) if (moved.has(to) && !have.has(to)) rows.push(moved.get(to)); // copies that were set aside
    replan();
    const what = [m.length - bad && plural(m.length - bad, "file"), back.folders.length && plural(back.folders.length, "folder")].filter(Boolean).join(" and ") || "nothing";
    toast(`Put back ${what}.${bad ? ` ${plural(bad, "file")} couldn't be put back.` : ""}`);
  } catch (e) { toast(e.message); }
  if (!$("history").hidden) drawHistory();
}
const base = (p) => p.split(/[\\/]/).pop();
let undoing = new Map(); // ticked in History: each rename, with the shows in it to undo
let opened = new Set(); // renames that are open to see their files
async function drawHistory() {
  const h = await call("history");
  // Each rename is split by show, so one can be undone without the rest.
  const shows = new Map(h.map((b) => {
    const m = new Map();
    for (const [list, what] of [[b.folders || [], "dirs"], [b.moves, "files"]]) for (const x of list) {
      if (!m.has(x.show)) m.set(x.show, { show: x.show, dirs: [], files: [], n: 0, nd: 0 });
      const s = m.get(x.show);
      s[what].push(x);
      if (!x.error && !b.undone) what === "dirs" ? s.nd++ : s.n++;
    }
    return [b.id, [...m.values()].sort((a, c) => base(a.show).localeCompare(base(c.show), undefined, { numeric: true }))];
  }));
  const can = (b) => (b.undone ? [] : shows.get(b.id).filter((s) => s.n || s.nd));
  const open = h.filter((b) => can(b).length);
  undoing = new Map([...undoing].flatMap(([id, set]) => { const b = open.find((x) => x.id === id), left = b && can(b).filter((s) => set.has(s.show)).map((s) => s.show); return left?.length ? [[id, new Set(left)]] : []; }));
  const count2 = () => open.reduce((a, b) => { for (const s of can(b)) if (undoing.get(b.id)?.has(s.show)) { a.files += s.n; a.dirs += s.nd; a.shows.push(base(s.show)); } return a; }, { files: 0, dirs: 0, shows: [] });
  const go = el("button", { className: "main", onclick: () => {
    const only = {};
    for (const b of open) { const set = undoing.get(b.id); if (set && set.size < can(b).length) only[b.id] = [...set]; }
    undo([...undoing.keys()], count2().files, only);
  } });
  const every = () => open.every((b) => undoing.get(b.id)?.size === can(b).length);
  const all = el("button", { onclick: () => { undoing = new Map(every() ? [] : open.map((b) => [b.id, new Set(can(b).map((s) => s.show))])); label(); } });
  const ticks = [];
  const label = () => {
    const n = count2(), part = open.some((b) => undoing.has(b.id) && undoing.get(b.id).size < can(b).length);
    const what = sayMoves(n.files, n.dirs);
    go.disabled = !undoing.size;
    go.textContent = !undoing.size ? "Tick what to undo" : part && n.shows.length === 1 ? `Undo ${n.shows[0]}, ${what}` : `Undo ${plural(undoing.size, "rename")}, ${what}`;
    all.textContent = every() ? "Untick all" : "Tick all";
    ticks.forEach((f) => f());
  };
  const move = (m) => el("div", { className: "move" }, el("span", {}, base(m.from)), el("span", {}, base(m.to), m.error === "undone" ? el("span", { className: "tag" }, " Put back") : m.error ? el("span", { className: "bad" }, " " + m.error) : null));
  const line = (b) => {
    const mine = shows.get(b.id), left = can(b), split = mine.length > 1;
    const n = left.reduce((a, s) => a + s.n, 0), nd = left.reduce((a, s) => a + s.nd, 0);
    const tick = el("input", { type: "checkbox", "aria-label": "Select this rename", disabled: !left.length, onclick: (e) => e.stopPropagation(), onchange: () => { tick.checked ? undoing.set(b.id, new Set(left.map((s) => s.show))) : undoing.delete(b.id); label(); } });
    ticks.push(() => { const k = undoing.get(b.id)?.size || 0; tick.checked = k > 0; tick.indeterminate = k > 0 && k < left.length; });
    const names = mine.map((s) => base(s.show)), gone = mine.length - left.length;
    const said = b.undone ? `${sayMoves(b.moves.length, (b.folders || []).length)}, undone. ` : `${sayMoves(n, nd) || "0 files"}${gone ? ` left, ${plural(gone, "show")} put back` : ` in ${secs(b.ms)}`}. `;
    const d = el("details", { open: opened.has(b.id) }, el("summary", {}, el("b", {}, new Date(b.when).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })),
      el("span", { className: "note" }, said + names.slice(0, 6).join(", ") + (names.length > 6 ? ` and ${names.length - 6} more` : ""))));
    const fill = () => {
      if (d.children.length > 1) return;
      for (const s of mine) {
        const ok = !b.undone && (s.n || s.nd), files = [...s.dirs, ...s.files];
        if (!split) { d.append(...files.map(move)); continue; }
        const pick = el("input", { type: "checkbox", "aria-label": `Select ${base(s.show)}`, disabled: !ok, onclick: (e) => e.stopPropagation(), onchange: () => {
          const set = undoing.get(b.id) || new Set();
          pick.checked ? set.add(s.show) : set.delete(s.show);
          set.size ? undoing.set(b.id, set) : undoing.delete(b.id);
          label();
        } });
        ticks.push(() => (pick.checked = !!undoing.get(b.id)?.has(s.show)));
        pick.checked = !!undoing.get(b.id)?.has(s.show);
        const list = el("details", {}, el("summary", { title: s.show }, el("b", {}, base(s.show)), el("span", { className: "note" }, ok ? sayMoves(s.n, s.nd) : `${sayMoves(s.files.length, s.dirs.length)}, put back`)));
        list.ontoggle = () => { if (list.open && list.children.length === 1) list.append(...files.map(move)); };
        d.append(el("div", { className: "batch part" }, pick, list));
      }
    };
    if (d.open) fill();
    d.ontoggle = () => { if (d.open) { opened.add(b.id); fill(); } else opened.delete(b.id); };
    return el("div", { className: "batch" }, tick, d);
  };
  const lines = h.map(line);
  label();
  $("batches").replaceChildren(...(h.length ? [open.length ? el("div", { className: "acts" }, go, open.length > 1 ? all : null) : null, ...lines].filter(Boolean)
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
function openFollowed(c) {
  $("found").scrollIntoView({ block: "nearest" });
  return findVideos(c.url, 0, { show: c.name, season: c.season });
}

// open shows a channel, playlist or video. Everything ticked is kept in listing.picked,
// as video id to the playlist it was ticked in ("" for the plain video list).
function open(l, more = {}) {
  listing = { ...l, show: more.show || l.name, picked: new Map(), by: "list", guide: null };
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

// aired is the exact day a video came out, from the matched episode. YouTube's own lists
// only say "3 weeks ago", so a video without a match shows none.
function aired(v) {
  const day = listing.guide?.aired?.[v.id] || v.aired, d = new Date(day + "T12:00");
  return el("span", { className: "aired" }, isNaN(d) ? "" : d.toLocaleDateString([], { year: "numeric", month: "short", day: "numeric" }));
}
function videoRow(v, from) {
  const mine = listing.picked.get(v.id) === from, n = numberOf(v, from);
  const mineToo = have(v), file = listing.owned?.found[v.id];
  const c = el("input", { type: "checkbox", checked: mine, onchange: () => { if (c.checked) { listing.picked.set(v.id, from); (listing.forced ??= new Set()).add(v.id); } else listing.picked.delete(v.id); drawFound(); } });
  const as = otherNumber(v, from);
  const mark = mineToo ? el("span", { className: "got", title: file || "Downloaded with Spool" }, as ? `Yours is S${two(as[0])}E${two(as[1])}` : "") : null;
  return el("label", { className: "vid" + (mineToo ? " owned" : "") }, c, el("span", {}, v.title, " ", mark), aired(v),
    el("span", { className: "code" }, n ? `S${two(n[0])}E${two(n[1])}` : ""), el("time", {}, length(v.duration)));
}

// The list opens on what's new. What you already have waits in its own tab.
const onHave = (l = listing) => (l.tab || (loaded().some((v) => !have(v)) ? "new" : "have")) === "have" && loaded().some(have);
function tabsRow(l) {
  const all = loaded(), got = all.filter(have).length;
  if (!got) return null;
  const tab = (id, text) => el("button", { type: "button", role: "tab", "aria-selected": String(onHave() === (id === "have")), onclick: () => { l.tab = id; drawFound(); } }, text);
  return el("div", { className: "tabs", role: "tablist", "aria-label": "Which videos to show" }, tab("new", `New, ${(all.length - got).toLocaleString()}`), tab("have", `Already have, ${got.toLocaleString()}`));
}
// haveList is every video you have, once each, numbered as your own files are.
function haveList(l) {
  const from = (v) => l.playlists.find((p) => p.videos?.some((x) => x.id === v.id))?.id || "";
  return el("section", { className: "part" }, ...loaded().filter(have).map((v) => videoRow(v, from(v))));
}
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
      free.length ? null : el("p", { className: "note" }, vids.length ? "Nothing new. You have all of these." : "No videos here."),
      ...free.map((v) => videoRow(v, p.id))) : null);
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
  const odd = l.by === "list" ? l.playlists.flatMap((p) => (p.videos || []).filter((v) => otherNumber(v, p.id))).length : 0;
  const fix = odd ? el("p", { className: "warn" }, `${plural(odd, "copy").replace(/copys/, "copies")} you have ${odd === 1 ? "is" : "are"} numbered differently from these playlists. `, el("button", { className: "link", onclick: async (e) => {
    e.target.disabled = true;
    try { await call("yttie", { show: l.show, link: l.url }); show("rename"); await add(o.folders); } catch (x) { note("scanNote", x.message, true); }
  } }, "Renumber them in Rename")) : null;
  return el("div", { className: "note ownline" }, fix, el("span", { title: o.folders.join("\n") }, `You have ${got} of these ${plural(all.length, "video")}. Checked ${plural(o.files, "file")} in ${o.folders.map(base).join(", ")}.`));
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
    tabsRow(l), onHave(l) ? haveList(l) : null,
    !onHave(l) && l.playlists.length ? el("section", { className: "part" }, el("h3", {}, l.playlists.length > 1 ? `${plural(l.playlists.length, "playlist")}` : "Playlist"), ...l.playlists.map(playlistRow)) : null,
    !onHave(l) && l.videos.length ? el("section", { className: "part" }, el("div", { className: "parthead" }, el("h3", {}, l.playlists.length ? "Newest videos" : plural(l.videos.length, "video")),
      free.length > 1 ? el("button", { className: "link", onclick: () => { const full = onV === free.length; free.forEach((v) => (full ? l.picked.delete(v.id) : l.picked.set(v.id, ""))); drawFound(); } }, onV === free.length ? "Untick these" : "Tick these") : null),
      free.length ? null : el("p", { className: "note" }, "Nothing new here. You have all of these."),
      ...free.map((v) => videoRow(v, ""))) : null].filter(Boolean));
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
      !checking && miss ? el("button", { onclick: () => openFollowed(c) }, n.checked ? `See the ${miss.toLocaleString()} you're missing` : `See all ${plural(miss, "video")}`) : null);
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
  checkLib();
  if (listing) { listing.owned = null; findOwned(); }
}
async function saveDupes(path) {
  try { S = await call("setdupes", { path }); drawState(); note("dupesNote", path ? "Saved." : "Cleared. Spool will ask next time it needs one."); replan(); } catch (e) { note("dupesNote", e.message, true); }
}
$("dupesForm").onsubmit = (e) => { e.preventDefault(); saveDupes($("dupesPath").value.trim()); };
$("dupesPick").onclick = async () => { const p = await pickFolder("Choose a folder for duplicates", S.dupes || S.lastFolder); if (p) saveDupes(p); };
$("tidy").onchange = async (e) => { await save({ tidy: e.target.checked }); replan(); };
$("watch").onchange = async (e) => { try { await save({ watch: e.target.checked }); if (S.watch) checkLib(); else { lib = { state: "", found: null }; drawLib(); } } catch (x) { note("watchNote", x.message, true); } };
$("mediaAdd").onclick = async () => { const p = await pickFolders("Choose your media folders. Hold Ctrl to pick several.", S.mediaFolders.at(-1) || S.lastFolder); if (p.length) setMedia([...S.mediaFolders, ...p]).catch((e) => note("setNote", e.message, true)); };
$("mediaForm").onsubmit = (e) => { e.preventDefault(); const p = $("mediaPath").value.trim().replace(/^"|"$/g, ""); if (p) setMedia([...S.mediaFolders, p]).then(() => ($("mediaPath").value = "")).catch((x) => note("setNote", x.message, true)); };
// Each folder is for shows, movies or both, which decides where a stray one goes.
function kindOfFolder(p) {
  const now = Object.entries(S.mediaKinds || {}).find(([k]) => k === p.replace(/(?<=.)[\\/]+$/, "").toLowerCase())?.[1] || "mixed";
  const s = el("select", { "aria-label": `What ${base(p) || p} is for`, disabled: !S.tidy || !S.watch, onchange: async () => { await save({ mediaKinds: { [p]: s.value } }); replan(); } }, ...[["tv", "Shows"], ["movie", "Movies"], ["mixed", "Mixed"]].map(([v, t]) => el("option", { value: v, selected: v === now }, t)));
  return s;
}
function drawMedia() {
  $("media").replaceChildren(...(S.mediaFolders.length ? S.mediaFolders.map((p) => el("li", {}, el("span", {}, p), kindOfFolder(p), el("button", { type: "button", className: "link", onclick: () => setMedia(S.mediaFolders.filter((x) => x !== p)) }, "Remove"))) : [el("li", { className: "note" }, "None yet. Add the folders that hold your shows, such as your Plex TV folder.")]));
}

// A key saves as soon as you leave its box.
for (const box of $("setForm").querySelectorAll("input")) box.onchange = () => $("setForm").requestSubmit();
$("setForm").onsubmit = async (e) => {
  e.preventDefault();
  const f = Object.fromEntries(new FormData(e.target));
  const keys = ["tmdbKey", "tvdbKey", "tvdbPin", "omdbKey", "acoustidKey", "acoustidUser", "anidbClient"], fresh = keys.some((k) => f[k]);
  for (const k of keys) if (!f[k]) delete f[k];
  if (!fresh) return;
  if (f.tvdbKey && !f.tvdbPin) f.tvdbPin = "";
  try {
    await save(f);
    keys.forEach((k) => (e.target[k].value = ""));
    note("setNote", "Checking your keys…");
    const bad = Object.values(await call("testkeys"));
    note("setNote", bad.length ? `Saved, but ${bad.join(" ")}` : f.anidbClient && keys.filter((k) => f[k]).length === 1 ? "Saved." : "Saved. Your keys work.", bad.length);
    relook();
  } catch (x) { note("setNote", x.message, true); }
};

function drawState() {
  $("dupesPath").value = S.dupes || "";
  view ||= S.view || "all";
  drawMode(); drawFollows(); drawMedia(); drawLib();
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
  if (kind === "now" && doing) $("workNow").textContent = data;
  if (kind === "step" && loads) loadSay($("loadText").textContent, `${data.say}, ${data.done.toLocaleString()} of ${data.total.toLocaleString()}`, data.done, data.total);
  if (kind === "reading" && lib.state === "checking") { lib.read = data; if (!rows.length) drawLib(); }
  if (kind === "reading" && loads) $("loadSub").textContent = `${plural(data, "file")} so far`;
  if (kind === "update" && !getting) { $("update-bar").hidden = false; drawRelease(); }
  if (kind === "release") { S.newest = data; drawRelease(); }
  if (kind === "getting" && getting) $("releaseText").textContent = `Downloading the update… ${data}%`;
  if (kind === "setup") note($("setup").hidden ? "updNote" : "setupNote", `${data.label}: ${data.pct}% (${data.step} of ${data.of})`);
  if (kind === "job") { jobs.set(data.id, data); drawJobs(); if (data.state === "done" && listing) { const l = [...listing.videos, ...listing.playlists.flatMap((p) => p.videos || [])].filter((x) => x.id === data.id); if (l.length) { l.forEach((v) => (v.have = true)); drawFound(); } } }
};
refresh().then(() => { drawFound(); checkLib(); }).catch((e) => note("scanNote", e.message, true));
