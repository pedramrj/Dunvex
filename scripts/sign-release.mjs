// Signs a release: node scripts/sign-release.mjs v1.48.0
//
// Servers bring themselves up to date every night, and they install only what a signed list names. The release workflow
// cannot make that list: the key never leaves the maker's computer, so whoever gets hold of the GitHub account can still
// not hand anybody a program. This script downloads the published files, holds them against the manifest of the build and
// the build against the commit of the tag here, writes RELEASE-LIST.txt with the SHA-256 of every file and of the program
// inside every dunvex archive, signs it (RELEASE-LIST.txt.sig) and uploads both with gh.
//
//   --key <file>    the private key (else the one in ~/.dunvex/signing that belongs to internal/release/keys)
//   --dry-run       everything but the upload, with any key; says where the two files lie
//   --take-back     takes the signature away again: whoever has not installed the release yet will not install it
//   --dir <folder>  a trial: signs a folder on this computer, with any key, and asks GitHub nothing
//
// Until a release is signed, it does not exist for any server. Needs only Node, git and gh.
import { execFileSync } from "node:child_process";
import { createHash, createPrivateKey, createPublicKey, sign, verify } from "node:crypto";
import { existsSync, mkdtempSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { gunzipSync } from "node:zlib";

const REPO = "pedramrj/Dunvex";
const LIST = "RELEASE-LIST.txt", SIG = `${LIST}.sig`, MANIFEST = "BUILD-MANIFEST.txt";
const root = join(dirname(fileURLToPath(import.meta.url)), "..");

const args = process.argv.slice(2);
const option = (name) => (args.includes(name) ? args[args.indexOf(name) + 1] : undefined);
const tag = args[0], dry = args.includes("--dry-run"), trial = option("--dir");
const stop = (why) => { console.error(`Not signed: ${why}`); process.exit(1); };
if (!/^v\d+\.\d+\.\d+$/.test(tag ?? "")) stop("name the release first, like v1.48.0");

const gh = (...a) => execFileSync("gh", [...a, "--repo", REPO], { stdio: ["ignore", "pipe", "inherit"] }).toString();
const sum = (data) => createHash("sha256").update(data).digest("hex");

if (args.includes("--take-back")) {
  gh("release", "delete-asset", tag, SIG, "--yes");
  console.log(`The signature of ${tag} is gone. Servers that have not installed it yet will not.`);
  process.exit(0);
}

// ---- what was published is what was built ----------------------------------------------------------------------

const dir = trial ? resolve(trial) : mkdtempSync(join(tmpdir(), `dunvex-${tag}-`));
if (!trial) gh("release", "download", tag, "--dir", dir);
const files = Object.fromEntries(readdirSync(dir).filter((n) => ![LIST, SIG].includes(n)).map((n) => [n, readFileSync(join(dir, n))]));

if (!files[MANIFEST]) stop(`${tag} has no ${MANIFEST}`);
const manifest = files[MANIFEST].toString().replace(/\r\n/g, "\n").split("\n");
const [, version, commit] = manifest[0].match(/^dunvex (\S+) \(([0-9a-f]{40})\)$/) ?? stop(`${MANIFEST} does not begin with a version and a commit`);
if (version !== tag) stop(`${MANIFEST} is that of ${version}`);
if (!trial) {
  const here = execFileSync("git", ["rev-list", "-n", "1", tag], { cwd: root }).toString().trim();
  if (here !== commit) stop(`it was built from the commit ${commit}, and ${tag} is ${here} here`);
}
const built = new Map(manifest.map((l) => l.match(/^([0-9a-f]{64}) [ *](\S+)$/)).filter(Boolean).map(([, s, n]) => [n, s]));
if (!built.size) stop(`${MANIFEST} names no files`);
for (const [name, want] of built) {
  if (!files[name]) stop(`${name} was built and is not in the release`);
  if (sum(files[name]) !== want) stop(`${name} is not the file that was built`);
}
for (const [name, data] of Object.entries(files)) {
  if (name === MANIFEST || built.has(name)) continue;
  const of = name.replace(/\.sha256$/, "");
  if (of === name || !built.has(of)) stop(`${name} is in the release and was not built`);
  if (data.toString().split(/\s/)[0] !== built.get(of)) stop(`${name} has another sum`);
}

// ---- the list --------------------------------------------------------------------------------------------------

/** One program of a .tar.gz. */
function inside(archive, program) {
  const tar = gunzipSync(archive);
  for (let at = 0; at + 512 <= tar.length && tar[at]; ) {
    const text = (from, length) => tar.toString("utf8", at + from, at + from + length).replace(/\0[^]*$/, "").trim();
    const size = parseInt(text(124, 12), 8);
    if (basename(text(0, 100)) === program && ["", "0"].includes(text(156, 1))) return tar.subarray(at + 512, at + 512 + size);
    at += 512 + Math.ceil(size / 512) * 512;
  }
  return stop(`an archive holds no ${program}`);
}

const lines = [];
for (const name of [...built.keys()].sort()) {
  lines.push(`${built.get(name)}  ${name}`);
  // a server gets the program from its panel without the archive, so the list vouches for it as well
  if (/^dunvex-.*\.tar\.gz$/.test(name)) lines.push(`${sum(inside(files[name], "dunvex"))}  ${name}:dunvex`);
}
if (!lines.some((l) => l.endsWith(":dunvex"))) stop("no Dunvex is in the release");
const list = Buffer.from(`Dunvex release list 1\nversion ${tag}\ntime ${new Date().toISOString().replace(/\.\d+Z$/, "Z")}\n\n${lines.join("\n")}\n`);

// ---- the signature ---------------------------------------------------------------------------------------------

const raw = (key) => key.export({ type: "spki", format: "der" }).toString("hex");
const known = ["dunvex-update.pub", "dunvex-update-reserve.pub"].map((n) => createPublicKey(readFileSync(join(root, "internal/release/keys", n))));

/** The key in the maker's folder that servers know, the one in use before the reserve. */
function ownKey() {
  const folder = join(homedir(), ".dunvex", "signing");
  const keys = !existsSync(folder) ? [] : readdirSync(folder).flatMap((n) => {
    try { return [createPrivateKey(readFileSync(join(folder, n)))]; } catch { return []; }
  });
  for (const k of known) for (const own of keys) if (raw(createPublicKey(own)) === raw(k)) return own;
  return stop(`no key that servers know lies in ${folder}; name one with --key`);
}

const key = option("--key") ? createPrivateKey(readFileSync(option("--key"))) : ownKey();
if (key.asymmetricKeyType !== "ed25519") stop("the key is not an Ed25519 key");
const isKnown = known.some((k) => raw(k) === raw(createPublicKey(key)));
if (!isKnown && !trial && !dry) stop("this key is not one of the two that servers know (internal/release/keys)");
const signature = sign(null, list, key);
if (!verify(null, list, createPublicKey(key), signature)) stop("the signature does not hold");

const out = trial ? dir : mkdtempSync(join(tmpdir(), `dunvex-${tag}-signed-`));
writeFileSync(join(out, LIST), list);
writeFileSync(join(out, SIG), signature);
console.log(`${tag}: ${built.size} files, from the commit ${commit.slice(0, 8)}`);
if (!isKnown) console.log("The key is one for a trial: no real server knows it.");
if (trial) {
  console.log(`Signed in ${out}.`);
} else if (dry) {
  console.log(`Nothing was uploaded. The list and its signature lie in ${out}.`);
} else {
  // the list goes first: a release without a signature is not there yet, one with a wrong signature is an alarm
  if (existsSync(join(dir, SIG))) gh("release", "delete-asset", tag, SIG, "--yes");
  gh("release", "upload", tag, join(out, LIST), "--clobber");
  gh("release", "upload", tag, join(out, SIG), "--clobber");
  console.log(`Signed and uploaded. Servers install ${tag} from now on, and all of them at 4 in the morning.`);
}
