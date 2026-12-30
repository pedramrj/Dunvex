// Signs a release: node scripts/sign-release.mjs v1.48.0
//
// Servers bring themselves up to date every night, and they install only what a signed list names. The signature means:
// the maker has built the same programs from the tagged source on his own computer, and what GitHub has published is the
// same to the byte. Whoever gets hold of the GitHub account, or of something that the workflow there uses, can publish
// files that no server installs, and he can delay a release. He cannot hand a program to a server that runs Dunvex.
//
//   1. The commit of the tag comes from the repository here, and GitHub's tag has to name the same one.
//   2. The published files are downloaded. The script has to know each of them, and the sums have to fit.
//   3. scripts/build-release.sh builds the release again from a clean copy of that commit, in a folder of its own.
//   4. Every program, every core and the data have to be the ones that were built here.
//   5. RELEASE-LIST.txt names the SHA-256 of every file and of the program inside every dunvex archive. It is signed
//      (RELEASE-LIST.txt.sig), and gh uploads both.
//   6. The workflow leaves the release as a draft, which nobody sees. Now it is published, as the newest one. So a new
//      server never meets a release that it may not install yet, and what does not fit here was never offered to anybody.
// It names the first thing that does not fit and signs nothing then. What it made is deleted at the end; only what Go and
// npm have downloaded stays in their own caches.
//
//   --key <file>    the private key (else the one in ~/.dunvex/signing that belongs to internal/release/keys). Up to four
//                   times: the signature of each key stands behind the one before
//   --app <folder>  the finished files of the app, with their names in a release (Dunvex-App-*, Dunvex-App.json). They are
//                   made on this computer and cannot be made again to the byte, so the published ones have to be these
//   --dry-run       everything but the upload, with any key; says where the two files lie
//   --take-back     takes the signature away again and hides the release: whoever has not installed it yet will not
//                   install it, and a new server gets the one before it
//   --dir <folder>  a trial: signs a folder on this computer as it is, with a key that no server knows
//
// Until a release is signed, it does not exist for any server. Needs Node, Go, gh and git (on Windows with its bash). The
// exact Go and Node of the release (scripts/tools.lock) are fetched when others are installed.
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash, createPrivateKey, createPublicKey, sign, verify } from "node:crypto";
import { once } from "node:events";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { constants, homedir, setPriority, tmpdir } from "node:os";
import { basename, delimiter, dirname, join, resolve } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { gunzipSync } from "node:zlib";

const REPO = "pedramrj/Dunvex";
const LIST = "RELEASE-LIST.txt", SIG = `${LIST}.sig`, MANIFEST = "BUILD-MANIFEST.txt";
const root = join(dirname(fileURLToPath(import.meta.url)), ".."), windows = process.platform === "win32";

// what is told may come from a file that somebody forged: nothing in it steers the terminal
const stop = (why) => { console.error(`Not signed: ${why.replace(/[^\n\x20-\x7e\xa0-\uffff]/g, "?")}`); process.exit(1); };
const began = Date.now();
const say = (what) => console.log(`${new Date(Date.now() - began).toISOString().slice(11, 19)}  ${what}`);
const sum = (data) => createHash("sha256").update(data).digest("hex");

const { values: option, positionals: [tag] } = (() => {
  const text = { type: "string" }, yes = { type: "boolean" };
  try {
    return parseArgs({ allowPositionals: true, options: { key: { ...text, multiple: true }, app: text, dir: text, "dry-run": yes, "take-back": yes } });
  } catch (e) { return stop(e.message); }
})();
const dry = option["dry-run"], trial = option.dir;
if (!/^v\d+\.\d+\.\d+$/.test(tag ?? "")) stop("name the release first, like v1.48.0");

/** What a program answers. Where it fails, this script ends. */
function ask(program, ...args) {
  try {
    return execFileSync(program, args, { cwd: root, stdio: ["ignore", "pipe", "pipe"] }).toString().trim();
  } catch (e) {
    if (e.code === "ENOENT") return stop(`${program} is not installed, or not in the PATH`);
    return stop(`${program} ${args.slice(0, 2).join(" ")}: ${e.stderr?.toString().trim() || e.message}`);
  }
}

if (option["take-back"]) {
  ask("gh", "release", "delete-asset", tag, SIG, "--yes", "--repo", REPO); // first: from here on no server takes it
  ask("gh", "release", "edit", tag, "--draft=true", "--repo", REPO);
  console.log(`The signature of ${tag} is gone, and the release is hidden. Servers that have not installed it yet will not.`);
  process.exit(0);
}

// a folder of its own, and it is gone again however this ends
const temp = tmpdir(), work = mkdtempSync(join(temp, `dunvex-${tag}-`));
let builder;
process.on("exit", () => {
  try { rmSync(work, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }); } catch (e) { console.error(`${work} is still there: ${e.message}`); }
});
for (const signal of ["SIGINT", "SIGTERM", "SIGHUP"]) {
  process.on(signal, () => {
    if (windows && builder) spawnSync("taskkill", ["/pid", String(builder.pid), "/t", "/f"]);
    else builder?.kill();
    stop("it was interrupted");
  });
}

// ---- the keys --------------------------------------------------------------------------------------------------

const raw = (key) => key.export({ type: "spki", format: "der" }).toString("hex");
const known = ["dunvex-update.pub", "dunvex-update-reserve.pub"].map((n) => raw(createPublicKey(readFileSync(join(root, "internal/release/keys", n)))));

/** The key in the maker's folder that servers know, the one in use before the reserve. */
function ownKey() {
  const folder = join(homedir(), ".dunvex", "signing");
  const keys = !existsSync(folder) ? [] : readdirSync(folder).flatMap((n) => {
    try { return [createPrivateKey(readFileSync(join(folder, n)))]; } catch { return []; }
  });
  for (const k of known) for (const own of keys) if (raw(createPublicKey(own)) === k) return own;
  return stop(`no key that servers know lies in ${folder}; name one with --key`);
}

if (trial && !option.key) stop("a trial needs a key of its own; name it with --key");
const keys = option.key?.map((file) => {
  try { return createPrivateKey(readFileSync(file)); } catch (e) { return stop(`${file} is not a private key: ${e.message}`); }
}) ?? [ownKey()];
if (keys.some((k) => k.asymmetricKeyType !== "ed25519")) stop("the key is not an Ed25519 key");
const signers = keys.map((k) => raw(createPublicKey(k)));
if (keys.length > 4 || new Set(signers).size < keys.length) stop("a release takes up to four keys, each of them once");
const strangers = signers.filter((k) => !known.includes(k)).length;
if (trial && strangers < keys.length) stop("servers know this key, and nobody has built what a trial signs: take another key");
if (!trial && !dry && strangers) stop("this key is not one of the two that servers know (internal/release/keys)");

// ---- the tag, here and on GitHub -------------------------------------------------------------------------------

let here;
if (!trial) {
  if (!ask("git", "tag", "--list", tag)) stop(`there is no tag ${tag} in the repository here`);
  here = ask("git", "rev-parse", `refs/tags/${tag}^{commit}`);
  const at = (path) => JSON.parse(ask("gh", "api", `repos/${REPO}/git/${path}`)).object;
  let there = at(`ref/tags/${tag}`);
  if (there.type === "tag") there = at(`tags/${there.sha}`); // a tag with a message is an object of its own
  if (there.sha !== here) stop(`on GitHub ${tag} is the commit ${there.sha}, and here it is ${here}`);
}

// ---- the published files, and what the release says of them ----------------------------------------------------

const dir = trial ? resolve(trial) : join(work, "published");
if (!trial) {
  say(`downloads what GitHub has published as ${tag}`);
  mkdirSync(dir);
  ask("gh", "release", "download", tag, "--dir", dir, "--repo", REPO);
}
const read = (name) => readFileSync(join(dir, name));
const published = new Map(readdirSync(dir).filter((n) => n !== LIST && n !== SIG).sort().map((n) => [n, sum(read(n))]));

/** What a manifest says before its sums, and the sums. */
function manifest(data) {
  const [head, ...rest] = data.toString().replace(/\r\n/g, "\n").trim().split("\n\n");
  return { head, sums: rest.join("\n").split("\n").map((l) => l.match(/^([0-9a-f]{64}) [ *](\S+)$/) ?? stop(`${MANIFEST} names no files, or something else than files`)) };
}
if (!published.has(MANIFEST)) stop(`${tag} has no ${MANIFEST}`);
const { head, sums } = manifest(read(MANIFEST));
const [, version, commit] = head.match(/^dunvex (\S+) \(([0-9a-f]{40})\)/) ?? stop(`${MANIFEST} does not begin with a version and a commit`);
if (version !== tag) stop(`${MANIFEST} is that of ${version}`);
if (!trial && commit !== here) stop(`it was built from the commit ${commit}, and ${tag} is ${here} here`);
const built = new Set(sums.map(([, , name]) => name));
for (const [, want, name] of sums) {
  if (!published.has(name)) stop(`${name} was built and is not in the release`);
  if (published.get(name) !== want) stop(`${name} is not the file that was built`);
}

const isApp = (name) => /^Dunvex-App[-.]/.test(name), listed = [];
for (const [name, is] of published) {
  const of = name.replace(/\.sha256$/, "");
  if (of !== name) {
    const [, s, n] = read(name).toString().match(/^([0-9a-f]{64}) [ *](\S+)\s*$/) ?? [];
    if (!s || n !== of || published.get(of) !== s) stop(`${name} has another sum, or one of nothing`);
  } else if (isApp(name)) {
    if (!option.app) stop(`${name} is a package of the app, and only the finished ones on this computer can tell whether it is genuine: name their folder with --app`);
    const own = join(option.app, name);
    if (!existsSync(own)) stop(`${name} is not in ${option.app}`);
    if (sum(readFileSync(own)) !== is) stop(`${name} is another one than in ${option.app}`);
    listed.push(name);
  } else if (built.has(name)) listed.push(name);
  else if (name !== MANIFEST) stop(`${name} is in the release and was not built`);
}

// ---- the same release, built here ------------------------------------------------------------------------------

/** The files in a .tar.gz, in their order. `what` is all that is said of one, but for who has packed it and when. */
function unpack(name, archive) {
  const files = [], broken = () => stop(`${name} is not a whole archive`);
  let tar, at = 0;
  try { tar = gunzipSync(archive, { maxOutputLength: 2 ** 29 }); } catch { return broken(); }
  while (tar[at]) {
    const block = Buffer.from(tar.subarray(at, at + 512));
    const number = (from, to) => parseInt(block.toString("latin1", from, to).match(/^ *([0-7]+)[ \0]*$/)?.[1] ?? broken(), 8);
    const rights = number(100, 108), size = number(124, 136), check = number(148, 156);
    if (block.fill(" ", 148, 156).reduce((a, b) => a + b, 0) !== check || at + 512 + size > tar.length) broken();
    for (const [from, to] of [[100, 124], [136, 156], [257, 345]]) block.fill(0, from, to);
    files.push({ name: block.toString("utf8", 0, 100).replace(/\0[^]*$/, ""), plain: "0\0".includes(String.fromCharCode(block[156])), rights, what: block, data: tar.subarray(at + 512, at + 512 + size) });
    at += 512 + Math.ceil(size / 512) * 512;
  }
  if (tar.subarray(at).some((byte) => byte)) broken();
  return files;
}

/** Ends this script unless a published archive holds the same as the one that was built here. */
function compare(name, there, own) {
  const names = (files) => files.map((f) => f.name).join(", ");
  if (names(there) !== names(own)) stop(`${name} holds ${names(there)}, and the one that was built here holds ${names(own)}`);
  there.forEach((f, i) => {
    if (!f.what.equals(own[i].what) || !f.data.equals(own[i].data)) stop(`${name}: its ${f.name} is not the one that was built here`);
    if (f.rights & ~0o755) stop(`${name}: its ${f.name} has rights that nothing in a release has`);
  });
}

/** Go's proxies as this computer has them, without the ones that do not answer: Go would wait for those at every file. */
async function proxies(set) {
  const all = set.split(/[,|]/), servers = all.filter((p) => p.startsWith("http"));
  const up = await Promise.all(servers.map((p) => fetch(`${p}/golang.org/x/sys/@v/list`, { signal: AbortSignal.timeout(10_000) }).then((r) => r.ok, () => false)));
  if (up.includes(true) || !servers.length) return all.filter((p) => up[servers.indexOf(p)] ?? true).join("|");
  say(`none of Go's servers answers (${servers.join(", ")}): only what is on this computer already can be used`);
  return "off";
}

/** The folder of the exact Node, when another one runs this script. */
async function otherNode(lock) {
  const want = lock.NODE_VERSION, name = `node-v${want}-win-x64`;
  if (!windows || process.arch !== "x64") stop(`the web pages need Node ${want}, and this is ${process.versions.node}: run this script with that one`);
  say(`fetches Node ${want}`);
  const zip = await fetch(`https://nodejs.org/dist/v${want}/${name}.zip`).then((r) => r.arrayBuffer()).then(Buffer.from).catch((e) => stop(`nodejs.org does not answer: ${e.message}`));
  if (sum(zip) !== lock.NODE_SHA256_WIN_X64) stop(`${name}.zip is not the one in scripts/tools.lock`);
  writeFileSync(join(work, "node.zip"), zip);
  ask(join(process.env.SystemRoot, "System32/tar.exe"), "-xf", join(work, "node.zip"), "-C", work);
  return join(work, name);
}

/** The month of DB-IP's data in a published file. Only a wish: the same file has to come out of it here. */
function month(name) {
  if (!built.has(name)) return "";
  try { return gunzipSync(read(name)).toString("latin1", 0, 200).match(/ (20\d\d-\d\d) /)?.[1] ?? ""; } catch { return ""; }
}

/** Builds the release of the tag and gives the folder with its files. */
async function build() {
  say(`builds ${tag} from the commit ${here.slice(0, 8)}, which takes a while`);
  setPriority(constants.priority.PRIORITY_BELOW_NORMAL); // everything that it starts is as modest
  const source = join(work, "source"), its = join(work, "temp");
  mkdirSync(its);
  const [GOPROXY, GOMODCACHE] = ask("go", "env", "-C", temp, "GOPROXY", "GOMODCACHE").split(/\r?\n/);
  const env = {
    ...process.env, VERSION: tag, TMPDIR: its, TMP: its, TEMP: its,
    // the source as it is in the repository, without the line ends of Windows
    GIT_CONFIG_COUNT: "2", GIT_CONFIG_KEY_0: "core.autocrlf", GIT_CONFIG_VALUE_0: "false", GIT_CONFIG_KEY_1: "core.eol", GIT_CONFIG_VALUE_1: "lf",
    // nothing from an earlier build, and what Go fetches has to be in its public list of sums
    GOENV: "off", GOCACHE: join(work, "go"), GOMODCACHE, GOPROXY: await proxies(GOPROXY),
    GOSUMDB: "sum.golang.org", GONOSUMDB: "", GOPRIVATE: "", GOINSECURE: "", GOFLAGS: "",
    GOMAXPROCS: "3", RAYON_NUM_THREADS: "3",
    DBIP_COUNTRY_MONTH: month("geoip-country.bin.gz"), DBIP_CITY_MONTH: month("geoip-city.bin.gz"),
  };
  const run = (program, args, cwd) => {
    builder = spawn(program, args, { cwd, env, stdio: ["ignore", "pipe", "pipe"] });
    const log = [];
    for (const stream of [builder.stdout, builder.stderr]) {
      createInterface({ input: stream }).on("line", (l) => { log.push(l); if (l.startsWith("== ")) say(`  ${l.slice(3)}`); });
    }
    return once(builder, "close").then(([code]) => code !== 0 && `${program} ended with ${code}`, (e) => e.message).then((wrong) => {
      builder = undefined;
      if (wrong) { console.error(log.slice(-30).join("\n")); stop(`${tag} cannot be built here: ${wrong}`); }
    });
  };

  const repository = pathToFileURL(ask("git", "rev-parse", "--path-format=absolute", "--git-common-dir")).href;
  await run("git", ["clone", "-q", "--depth", "1", "--no-tags", "--branch", tag, "-c", "advice.detachedHead=false", repository, source], work);
  if (ask("git", "-C", source, "rev-parse", "HEAD") !== here) stop(`the copy is not the commit ${here}; is there a branch called ${tag}?`);

  // a release from before there was this file was built with what the first one names
  const file = [source, root].map((d) => join(d, "scripts/tools.lock")).find(existsSync);
  const lock = Object.fromEntries([...readFileSync(file, "utf8").matchAll(/^(\w+)=(\S+)/gm)].map(([, k, v]) => [k, v]));
  env.GOTOOLCHAIN = `go${lock.GO_VERSION}`;
  const go = spawnSync("go", ["version"], { cwd: its, env, timeout: 20 * 60_000 }); // fetches it where it is not here yet
  if (go.status !== 0) stop(`Go ${lock.GO_VERSION} is not on this computer and could not be fetched: ${go.error?.message ?? go.stderr.toString().trim().split("\n").pop()}`);
  const node = process.versions.node === lock.NODE_VERSION ? dirname(process.execPath) : await otherNode(lock);
  env.PATH = node + delimiter + process.env.PATH;

  const bash = windows ? join(ask("git", "--exec-path"), "../../../bin/bash.exe") : "bash"; // another one in the PATH may be that of WSL
  await run(bash, ["scripts/build-release.sh"], source);
  return join(source, "dist");
}

if (!trial) {
  const dist = await build(), own = (name) => readFileSync(join(dist, name)), made = readdirSync(dist).filter((n) => n.endsWith(".gz"));
  const ours = manifest(own(MANIFEST)).head;
  if (head !== ours) stop(`${MANIFEST} says\n${head}\nand here it was\n${ours}`);
  for (const name of made.filter((n) => !built.has(n))) {
    if (name.endsWith(".tar.gz")) stop(`${name} was built here and is not in the release`);
    say(`${name} is not in the release; servers keep the one that they have`);
  }
  for (const name of listed.filter((n) => !isApp(n))) {
    if (!made.includes(name)) stop(`${name} did not come out of the build here`);
    if (name.endsWith(".tar.gz")) compare(name, unpack(name, read(name)), unpack(name, own(name)));
    else if (!own(name).equals(read(name))) stop(`${name} is not the one that was built here (if DB-IP has changed its data since, run the release workflow again)`);
  }
  say("what GitHub has published is the same as what was built here");
}

// ---- the list and its signature --------------------------------------------------------------------------------

const lines = listed.flatMap((name) => {
  const line = `${published.get(name)}  ${name}`;
  if (!/^dunvex-.*\.tar\.gz$/.test(name)) return [line];
  // a server gets the program from its panel without the archive, so the list vouches for it as well
  const program = unpack(name, read(name)).find((f) => f.plain && basename(f.name) === "dunvex") ?? stop(`${name} holds no dunvex`);
  return [line, `${sum(program.data)}  ${name}:dunvex`];
});
if (!lines.some((l) => l.endsWith(":dunvex"))) stop("no Dunvex is in the release");
const list = Buffer.from(`Dunvex release list 1\nversion ${tag}\ntime ${new Date().toISOString().replace(/\.\d+Z$/, "Z")}\n\n${lines.join("\n")}\n`);
const signatures = keys.map((k) => sign(null, list, k));
if (!keys.every((k, i) => verify(null, list, createPublicKey(k), signatures[i]))) stop("the signature does not hold");

const out = trial ? dir : dry ? mkdtempSync(join(temp, `dunvex-${tag}-signed-`)) : work;
writeFileSync(join(out, LIST), list);
writeFileSync(join(out, SIG), Buffer.concat(signatures));
console.log(`${tag}: ${listed.length} files, from the commit ${commit.slice(0, 8)}`);
if (strangers) console.log("The key is one for a trial: no real server knows it.");
if (trial) {
  console.log(`Signed in ${out}.`);
} else if (dry) {
  console.log(`Nothing was uploaded. The list and its signature lie in ${out}.`);
} else {
  // the list goes first: a release without a signature is not there yet, one with a wrong signature is an alarm
  if (existsSync(join(dir, SIG))) ask("gh", "release", "delete-asset", tag, SIG, "--yes", "--repo", REPO);
  for (const file of [LIST, SIG]) ask("gh", "release", "upload", tag, join(out, file), "--clobber", "--repo", REPO);
  ask("gh", "release", "edit", tag, "--draft=false", "--repo", REPO);
  console.log(`Signed and published. Servers install ${tag} from now on, and all of them at 4 in the morning.`);
}
