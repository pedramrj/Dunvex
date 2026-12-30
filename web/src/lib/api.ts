// Thin client for the Dunvex admin API.
import type { Lang } from "./langs";
import type { Currency, MoneyInfo } from "./money";
declare global {
  interface Window {
    __DVX__?: { base: string; version: string; lang?: string };
  }
}

export const BASE = (window.__DVX__?.base ?? "/panel/") + "api/";
export const VERSION = window.__DVX__?.version ?? "dev";
/** The version as shown: releases already carry their "v" ("v1.19.0"); a development build is "dev". */
export const VERSION_LABEL = /^v|^dev$/.test(VERSION) ? VERSION : "v" + VERSION;

export class ApiError extends Error {
  status: number;
  data: any;
  constructor(status: number, msg: string, data?: any) {
    super(msg);
    this.status = status;
    this.data = data;
  }
}

import { markDown, markOk, NO_ANSWER, noReason, unavailable } from "./conn";

/** Whether the answer to a request got lost: none came, or a gateway answered for the panel.
 *  The panel may have done what it was asked all the same. */
export const answerLost = (e: unknown) => e instanceof ApiError && (e.status === 0 || (unavailable(e.status) && !e.data?.error));

let onUnauthorized: () => void = () => {};
let onStepUp: (() => Promise<boolean>) | null = null;
/** Asks the person to confirm their password for a sensitive action; true when they did. */
export function setStepUpHandler(fn: (() => Promise<boolean>) | null) {
  onStepUp = fn;
}
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

export async function api<T = unknown>(path: string, opts: { method?: string; body?: unknown; form?: FormData; again?: boolean } = {}): Promise<T> {
  const method = opts.method ?? (opts.body !== undefined || opts.form ? "POST" : "GET");
  const headers: Record<string, string> = { "X-Dunvex": "1" };
  let body: BodyInit | undefined;
  if (opts.form) body = opts.form;
  else if (opts.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(opts.body);
  }
  let res: Response;
  try {
    res = await fetch(BASE + path, { method, headers, body, credentials: "same-origin" });
  } catch (e) {
    // no answer at all: the network or the server is down, the session is not over
    markDown(e instanceof Error ? e.message : String(e));
    throw new ApiError(0, NO_ANSWER);
  }
  if (unavailable(res.status)) markDown(res.status + " " + res.statusText);
  else markOk();
  // a refused sign-in, or a wrong password when confirming, is no lost session
  if (res.status === 401 && !path.startsWith("login") && !path.startsWith("account/step-up")) onUnauthorized();
  const text = await res.text();
  let data: any = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = text;
  }
  // a sensitive action: confirm the password, then the same request once more
  if (res.status === 403 && data?.code === "step_up" && onStepUp && !opts.again && (await onStepUp())) return api<T>(path, { ...opts, again: true });
  if (!res.ok) throw new ApiError(res.status, (data && data.error) || noReason(res.status), data);
  return data as T;
}

// ---------------------------------------------------------------- types

export type Status = "active" | "pending" | "limited" | "expired" | "disabled" | "paused";

export interface User {
  id: number;
  name: string;
  /** the language of their page, pack and bot ("" = the panel's default) */
  lang?: string;
  /** their IANA time zone ("" = the panel's default) */
  tz?: string;
  uuid: string;
  password: string;
  subToken: string;
  enabled: boolean;
  dataLimit: number;
  usedUp: number;
  usedDown: number;
  lifetimeUsed: number;
  expireAt: number;
  durationDays: number;
  firstUseAt: number;
  resetPeriod: "none" | "daily" | "weekly" | "monthly";
  inboundIds: number[];
  note: string;
  createdAt: number;
  lastOnlineAt: number;
  status: Status;
  online: boolean;
  used: number;
  subUrl: string;
  speedUp: number;
  speedDown: number;
  daysLeft: number | null;
  ipLimit: number;
  pausedUntil: number;
  ownerId: number;
  devices: number;
  owner?: string;
  deviceList?: DeviceInfo[];
  loc?: { city?: string; cc?: string; places: number; org?: string }; // where the user is now (the list)
  tags: string[]; // the owner's labels
  region?: string; // the country the owner set for the user ("": found by itself)
  regionSeen?: string; // the served country the subscription was last fetched from
  country?: { code: string; from: "user" | "tag" | "detected" | "seen" | "default" }; // the country the user is counted in, and why
}

/** A tag and how many users carry it (GET /users/tags). */
export interface TagCount {
  tag: string;
  count: number;
}

/** support and finance are team roles with a scope: the Support inbox, or Sales (both read users). */
export type Role = "owner" | "admin" | "reseller" | "support" | "finance";

/** A signed-in browser of an admin. */
export interface AdminSession {
  id: string;
  adminId: number;
  admin: string;
  ip: string;
  agent: string;
  device: string;
  createdAt: number;
  lastSeen: number;
  expiresAt: number;
  current: boolean;
}

/** An API key; the key itself is shown only when it is made. */
export interface ApiKey {
  id: number;
  adminId: number;
  admin: string;
  name: string;
  prefix: string;
  readOnly: boolean;
  createdAt: number;
  lastUsed: number;
  expiresAt: number;
}

export interface Admin {
  id: number;
  username: string;
  role: Role;
  totp: boolean;
  maxUsers: number;
  maxData: number;
  enabled: boolean;
  createdAt: number;
  userCount?: number;
  allocated?: number;
  balance?: number;
  /** a reseller may add time, data, devices or protocols without paying from the wallet */
  freeChanges?: boolean;
  /** the admin's own language, calendar and time zone, the same in every browser */
  prefs?: AdminPrefs;
}

export interface AdminPrefs {
  lang?: string;
  calendar?: string;
  tz?: string;
}

export interface Quota {
  users: number;
  maxUsers: number;
  allocated: number;
  maxData: number;
}

export interface Me {
  admin: Admin;
  version: string;
  quota?: Quota;
  /** the shop's money: its own currency, the ones it sells in (lib/money.ts) */
  money?: MoneyInfo;
  /** the domains of the panel and its servers, which presentation mode covers (lib/present.ts) */
  names?: string[];
}

export interface StatusInfo {
  online: number;
  devices: number;
  users: number;
  cores: { name: string; installed: boolean; running: boolean; version: string; idle?: boolean }[];
  problems: number;
  version: string;
  outdated?: number; // servers not on the newest release (admins)
}

/** One server's version against the newest release (GET /versions). */
export interface ServerVersion {
  id: number; // 0: this server
  name: string;
  version: string;
  behind: boolean;
  online: boolean;
  can: "" | "panel" | "node";
  reason?: string;
}
export interface Versions { latest: string; checked: number; error?: string; servers: ServerVersion[]; behind: number; pending?: string;
  /** the next night brings what is behind up to date */
  night?: boolean;
  /** the newest one did not work on this server: no night tries it again */
  failed?: boolean }

export interface Geo {
  ip: string;
  country: string;
  countryCode: string;
  city: string;
  lat: number;
  lon: number;
  isp: string;
  /** placed by the offline country data: no city */
  offline?: boolean;
}

/** One country users connect from, for the map's arcs. */
export interface ClientCountry {
  cc: string;
  lat: number;
  lon: number;
  devices: number;
  users: number;
}

/** Connected clients by country (counts only; addresses never leave the server). */
export interface ClientMap {
  countries: ClientCountry[];
  unplaced: number;
  devices: number;
  users: number;
  window: number;
  source: string;
  built: number;
  missing?: string;
}

export interface Event {
  id: number;
  at: number;
  kind: string;
  message: string;
}

export interface Field {
  key: string;
  label: string;
  labelFa: string;
  type: "text" | "number" | "select" | "bool" | "secret";
  options?: string[];
  /** names of the options in the panel (same order) */
  optionLabels?: string[];
  optionLabelsFa?: string[];
  advanced?: boolean;
  /** the options are suggestions: the form offers a box for a value of one's own */
  custom?: boolean;
  placeholder?: string;
  /** the protocol does nothing until this is filled in (a DNS tunnel's domain) */
  required?: boolean;
  /** a new line starts with this switch on */
  on?: boolean;
  /** what goes into the field (or that box) */
  hint?: string;
  hintFa?: string;
  /** shown only while this other (on/off) field is on */
  when?: string;
}

export type Group = "reality" | "cdn" | "udp" | "classic";

export interface Preset {
  id: string;
  name: string;
  engine: string; // xray | singbox | the program of a sidecar or built-in server (mtg, awg, mita, …)
  group: Group;
  desc: string;
  descFa: string;
  network: "tcp" | "udp";
  defaultPort: number;
  security: string;
  needsDomain: boolean;
  status: "ready" | "beta";
  recommended: boolean;
  fields: Field[];
  content?: "cdn" | "app" | "open"; // who else than the server can read what passes: a CDN, whoever poses as the server, everyone on the way
  looks: "web" | "odd" | "vpn"; // what somebody on the way takes it for: a website, nothing with a name, what it is
}

/** The free trial the Telegram bot gives (Settings › Telegram). */
export interface TrialSettings {
  on: boolean;
  dataMB: number; // 0 = no limit
  hours: number;
  devices: number; // 0 = no limit
  inbounds: number[]; // empty = every protocol
  daily: number; // 0 = no cap
  channel: string; // "@name" to join first, "" = none
  cleanupDays: number; // 0 = keep ended trials
}

export interface TrialInfo {
  settings: TrialSettings;
  stats: { total: number; day: number; bought: number; active: number };
  recent: { chat: number; userId: number; name: string; at: number; ends: number; bought: boolean; status: string }[];
  bot?: { configured: boolean; username: string };
}

/** A backup kept on the server (Settings › Backup). */
export interface BackupFile {
  name: string;
  size: number;
  at: number;
  encrypted?: boolean;
  safety?: boolean; // the copy taken just before a restore
}

/** One backup and where its copies went ("ok", the error, or absent when not due). */
export interface BackupRun {
  at: number;
  reason: "schedule" | "manual" | "update";
  file?: string;
  size?: number;
  encrypted?: boolean;
  telegram?: string;
  s3?: string;
  error?: string;
}

export interface BackupInfo {
  settings: {
    hours: number;
    keep: number;
    telegram: boolean;
    encrypted: boolean;
    s3: { endpoint: string; region: string; bucket: string; prefix: string; access: string; secretSet: boolean };
  };
  files: BackupFile[];
  runs: BackupRun[];
  next: number;
  telegram: { configured: boolean; admins: number };
  /** a restore, of either kind, is being prepared or waits for the restart that does it */
  restoring: boolean;
  lastRestore: RestoreOutcome | null;
  lastMoment: MomentOutcome | null;
}

/** How the last restore of a backup went. It runs while the panel restarts. */
/** With an error nothing was changed, unless it is broken too: then the old database did not go back either, or files of the backup are still here. */
export interface RestoreOutcome { at: number; from: string; rows?: number; error?: string; broken?: boolean }

/** How the last restore to a moment (target) went; with an error, nothing was changed. A note is on one that went through: there is no copy from before it. */
export interface MomentOutcome { at: number; target: number; error?: string; note?: string }

/** One pgBackRest backup (point-in-time recovery). */
export interface PITRBackup { label: string; type: "full" | "diff" | "incr"; start: number; stop: number; size: number; repo: number; error: boolean }

/** Point-in-time recovery: the window a restore can reach, WAL archiving and the backups. */
export interface PITRInfo {
  enabled: boolean;
  reason?: string;
  cluster?: string;
  /** of the archive: on, fails (the changes wait for it), paused (they do not) */
  state?: "on" | "fails" | "paused";
  why?: string;
  from: number;
  to: number;
  status?: string;
  archived: number;
  failed: number;
  every: number;
  backups: PITRBackup[];
  pending: number;
  last?: MomentOutcome;
}

export type BroadcastAudience = "all" | "active" | "ending" | "ended" | "selected" | "tag" | "plan";
/** How a broadcast travels: the Telegram bot, the Dunvex app or both. */
export type BroadcastChannel = "telegram" | "app" | "both";
/** An audience's size: its users, those the bot reaches, those with the app, and those with either. */
export interface AudienceCount { users: number; linked: number; app: number; either: number }

/** One message sent (or sending) to many users through the Telegram bot. */
export interface BroadcastRun {
  id: number;
  at: number;
  done: number; // 0 while sending
  by: string;
  audience: BroadcastAudience;
  tag?: string; // for the "tag" audience
  text: string;
  html: boolean;
  total: number;
  sent: number;
  failed: number;
  blocked: number; // blocked the bot or left Telegram (unlinked)
  canceled?: boolean;
  interrupted?: boolean;
  errors?: string[];
}

export interface BroadcastInfo {
  counts: Record<"all" | "active" | "ending" | "ended", AudienceCount>;
  tags?: ({ tag: string } & AudienceCount)[]; // the audience of every tag
  plans?: ({ id: number; name: string } & AudienceCount)[]; // users by their latest plan
  history: BroadcastRun[]; // Telegram
  notices: AppNotice[]; // the Dunvex app
  app: { users: number; release: string }; // users whose app checked in lately; the build in the apps folder
  userBot: boolean;
  bot?: { configured: boolean; running: boolean; username: string; admins: number; lang?: "fa" | "en" };
}

export type NoticePriority = "low" | "normal" | "high";
/** What tapping a notification does in the app. */
export type NoticeAction =
  | { type: "link"; url: string }
  | { type: "renew" }
  | { type: "update"; version?: string }
  | { type: "emergency"; relay?: string }
  | { type: "server"; key?: string; country?: string; name?: string };

/** The languages an app notification can be written in: every language of the panel (lib/langs.ts; noticeLangs in internal/server/notify.go). */
export type NoticeLang = Lang;
/** One text in several languages, by language code. */
export type Texts = Partial<Record<NoticeLang, string>>;

/** A notification for the Dunvex app: written by an admin, or an automatic one (rule). */
export interface AppNotice {
  id: number;
  createdAt: number;
  by: string;
  owner?: number;
  channel: "app" | "both";
  rule?: string; // "" = an admin wrote it
  ruleKey?: string;
  audience: BroadcastAudience;
  tag?: string;
  planId?: number;
  days?: number;
  title: Texts;
  body: Texts;
  action?: string; // NoticeAction as JSON
  priority: NoticePriority;
  startAt: number; // 0 = at once
  expireAt: number; // 0 = it stays
  startedAt: number; // 0 = not sent yet
  canceledAt?: number;
  canceledBy?: string;
  telegram?: string; // a "both": {"button":…} until it goes, then {"id":…} or {"error":…}
  total: number;
  delivered: number;
  read: number;
}

export type NoticeRuleName = "expiry" | "data80" | "data100" | "update" | "shutdown" | "server";
/** An automatic notification's settings (a language without its own text keeps the default wording). */
export interface NoticeRule { on: boolean; days?: number; priority?: NoticePriority | ""; title?: Texts; body?: Texts }
export interface NotifySettings {
  rules: Record<NoticeRuleName, NoticeRule>;
  every: number; // minutes between the app's background checks
  defaults: Record<NoticeRuleName, { priority: NoticePriority; days?: number; title: Texts; body: Texts; fields: string[] }>;
  stats: Partial<Record<NoticeRuleName, { total: number; delivered: number; read: number }>>;
  recent: Partial<Record<NoticeRuleName, AppNotice[]>>;
  app: { users: number; platforms: Record<string, number>; versions: Record<string, number>; release: string };
}

/** One person's conversation with support through the Telegram bot. */
export interface SupportThread {
  id: number;
  chat: number; // the Telegram chat
  userId: number;
  name: string; // Telegram first name
  username: string; // Telegram @username, without the @
  open: boolean;
  unread: number; // the person's messages nobody opened yet
  lastAt: number;
  lastText: string;
  lastStaff: boolean; // the newest message is an answer
  createdAt: number;
  closedAt: number;
  closedBy: string;
  messages: number;
  waiting: boolean; // open, the person wrote last
  /** written on the subscription page, not in Telegram (answers show there) */
  web: boolean;
  user: SupportUser | null; // null: no subscription, or it was deleted
}

/** The person's subscription beside the thread. */
export interface SupportUser {
  id: number;
  name: string;
  status: Status;
  online: boolean;
  used: number;
  dataLimit: number;
  expireAt: number;
  daysLeft: number | null;
  devices: number;
  ipLimit: number;
  note: string;
  owner?: string; // the reseller's name (owners and admins only)
}

export interface SupportMessage {
  id: number;
  threadId: number;
  at: number;
  staff: boolean; // an answer
  by?: string; // the admin who answered
  text: string;
  photo?: string;
  seen: boolean;
  answered: boolean;
}

export interface SupportCounts { open: number; waiting: number; unread: number; closed: number }

export interface SupportInfo {
  threads: SupportThread[];
  counts: SupportCounts;
  bot: { configured: boolean; running?: boolean; username?: string };
  on: boolean;
  maxAnswer: number;
}

/** Settings › Telegram › Support. */
export interface SupportSettings {
  on: boolean;
  guests: boolean; // people without a linked subscription may write too
  alert: boolean; // each message goes to the bot's admins
  rate: number; // messages an hour per person (0 = no limit)
  maxLen: number; // characters in one message
  keep: number; // messages kept per conversation (0 = all)
  days: number; // removed after this many days (0 = never)
  note: string; // a line on the person's support screen
}

/** One config's result in the config health check (GET /health). */
export interface HealthResult {
  inboundId: number;
  preset: string;
  name: string; // as in the users' apps
  server?: string; // node name; empty = this server
  via?: "cdn" | "relay" | "domain";
  status: "ok" | "fail" | "skip";
  ms?: number;
  error?: string; // why it failed, or why it was not tested
}

export interface HealthReport {
  at: number; // when the last check finished (0 = never)
  took: number;
  results: HealthResult[];
  running: boolean;
  started?: number;
  hours: number; // the schedule (0 = only when asked)
  next?: number;
  summary: { total: number; ok: number; fail: number; skip: number };
}

/** One config as one relay inside a served country last tried it (GET /signals). */
export interface IranResult {
  relayId: number;
  relay: string; // the relay's name
  country?: string; // the relay's country
  inboundId: number;
  preset: string;
  server?: string; // the node the config runs on; empty = this server
  addr: string; // host:port the apps dial
  sni?: string;
  name: string; // as in the users' apps
  via?: "cdn";
  status: "ok" | "reset" | "timeout" | "refused" | "error" | "skip";
  stage?: "tcp" | "tls" | "after"; // where it failed
  connectMs?: number;
  tlsMs?: number;
  error?: string;
  checkedAt: number;
  since: number; // when it went from getting through to not, or back
  lastOk?: number;
}

/** A relay that runs the check from its country. */
export interface IranRelay {
  id: number;
  name: string;
  country?: string; // where its results are seen from
  online: boolean;
  needsUpdate: boolean; // online but reports no rounds (an older version)
  at: number; // its last round
  running: boolean;
  cut: boolean; // reaches nothing abroad: its own way out is cut
  tested: number;
  ok: number;
  blocked: number;
}

/** How much a server's address has carried since it changed. */
export interface Wear {
  serverId: number; // 0 = this server
  server: string; // empty = this server
  ip: string;
  since: number;
  bytes: number;
  partial: boolean; // counted since Dunvex began keeping it, not since the address came
  alerted: boolean;
  prevIp?: string;
  prevSince?: number;
  prevBytes?: number;
  days: number;
  dataPct: number;
  timePct: number;
  pct: number;
  level: "fresh" | "worn" | "past";
  reality: boolean;
  byCountry?: Record<string, number>; // bytes it carried for users in each country, this fortnight
}

export interface IranView {
  every: number; // minutes between rounds; 0 = off
  configs: number; // configs the relays try
  relays: IranRelay[];
  results: IranResult[];
  wear: Wear[];
  wearGB: number;
  wearDays: number;
  countries?: string[]; // where the relays stand
  ooni?: OoniView;
}

/** One name's counts in one country from OONI's public data (internal/server/ooni.go). */
export interface OoniRow {
  cc: string;
  name: string;
  measured: number;
  ok: number;
  anomaly: number;
  confirmed: number;
  failure: number;
  status: "blocked" | "some" | "ok" | "none";
}

export interface OoniView {
  on: boolean;
  running: boolean;
  at: number;
  since: string;
  rows: OoniRow[];
  error?: string;
}

export interface Inbound {
  id: number;
  preset: string;
  remark: string;
  port: number;
  enabled: boolean;
  params: Record<string, any>;
  up: number;
  down: number;
  createdAt: number;
  name: string;
  engine: string;
  error: string;
  /** 0 = this server, otherwise the node it runs on */
  nodeId: number;
  /** a CDN protocol sharing its port with others, told apart by path */
  shared?: boolean;
}

/** A server's clock, as its clock keeper sees it (internal/clockkeeper). */
export interface ClockState {
  /** where its time comes from: a time daemon (ntp), Dunvex from HTTPS sites, nothing, or the system cannot say */
  source: "ntp" | "dunvex-https" | "unsynced" | "unknown";
  /** clock keeping is off in Settings: Dunvex only watches */
  off?: boolean;
  /** unsynchronized only briefly: NTP gets its chance before Dunvex acts */
  waiting?: boolean;
  /** offset_ms holds a reading */
  known?: boolean;
  /** how far the clock is behind true time, ms (negative: ahead) */
  offset_ms?: number;
  /** ± how sure that is, ms */
  margin_ms?: number;
  /** unix ms of the last reading from HTTPS sites that worked */
  checked_at?: number;
  /** how many sites agreed in it */
  sites?: number;
  /** they were the country's own sites (abroad was out of reach) */
  domestic?: boolean;
  /** unix ms of Dunvex's last correction, its size (ms, positive: forward) and kind */
  adjusted_at?: number;
  adjust_ms?: number;
  stepped?: boolean;
  /** corrections since the server started */
  adjusts?: number;
  /** why Dunvex could not check or correct the clock, and the error behind it */
  problem?: "tls_clock" | "unreachable" | "too_few" | "disagree" | "permission" | "kernel";
  detail?: string;
  /** "": fine (or cannot say); "warn"; "bad": connections fail */
  level?: "" | "warn" | "bad";
}

/** Health a node reports. */
export interface NodeStatus {
  version: string;
  hostname: string;
  publicIp: string;
  certSha256: string;
  cores: { name: string; installed: boolean; running: boolean; version: string; uptime: number; restarts: number; error: string; idle?: boolean }[];
  coreErrors: Record<string, string>;
  inboundErrors: Record<string, string>;
  cpu: number;
  memUsed: number;
  memTotal: number;
  diskUsed: number;
  diskTotal: number;
  uptime: number;
  netUp: number;
  netDown: number;
  users: number;
  inbounds: number;
  forwards?: RelayStat[];
  tunnel?: { port: number; listening: boolean; error?: string; links: number; peer?: string; since?: number } | null;
  tunnelLinks?: { name: string; addr: string; links: number; error?: string; since?: number; streams: number }[];
  bridge?: BridgeStat | null; // a bridge relay's carriers
  bridgeLinks?: BridgeClientStat[]; // this server's Bridge sessions to relays
  net?: NetReport | null; // a bridge relay's network watch and emergency configs
  time: number;
  os?: string;
  arch?: string;
  domain?: string;
  realCert?: boolean; // a Let's Encrypt certificate for its domain
  certExpiry?: number;
  certError?: string;
  certBusy?: boolean;
  /** its clock (nodes before the clock keeper send none) */
  clock?: ClockState;
}

/** One Bridge carrier's live state. */
export interface CarrierStat {
  name: string; // udp, icmp, faketcp, tls-cdn, dns
  up: boolean;
  rttMs: number; // -1 no answer, 0 not measured
  lossPct: number;
  sentB: number;
  recvB: number;
  rateUp: number;
  rateDown: number;
  lastErr?: string;
  lastFail?: number;
  capMBps?: number;
}

/** A bridge relay's side of its Bridge. */
export interface BridgeStat {
  links: number;
  since?: number;
  carriers: CarrierStat[];
}

/** What the CDN made of the Bridge's ECH, as the target's last handshake saw it. */
export interface ECHStatus {
  // new: not tried yet; waiting: no config to dial with yet; accepted: the CDN
  // took it; rotated: the CDN took only the newer config it handed back;
  // rejected: refused with nothing newer (expired, or ECH off); failed: unusable
  state: "new" | "waiting" | "accepted" | "rotated" | "rejected" | "failed";
  publicName?: string; // the only server name a filter sees
  source?: "set" | "dns" | "cdn"; // where the config in use came from
  error?: string;
  at?: number;
}

/** A target's Bridge session to one relay. */
export interface BridgeClientStat {
  id?: number; // the relay's node id
  name: string;
  relayHost: string;
  links: number;
  since?: number;
  error?: string;
  streams: number;
  carriers?: CarrierStat[];
  ech?: ECHStatus; // the CDN carrier's ECH, when it is on
}

/** One carrier's panel-side setting on a bridge relay. */
export interface BridgeCarrierPref {
  kind: string; // udp, icmp, faketcp, tls-cdn, dns
  on: boolean;
  priority?: number;
  capMBps?: number | null; // null: its field is empty, and not saved like that
  port?: number | null;
  serverRequests?: boolean; // icmp
  when?: number; // the least network state it runs in: 0 always … 4 shutdown (NET_STATES)
}

/** A bridge relay's carriers and options. */
export interface BridgeSettings {
  carriers: BridgeCarrierPref[];
  shutdown?: ShutdownSettings;
  tlsDomain?: string;
  dnsZone?: string;
  ech?: "" | "dns" | "set"; // ECH on the CDN carrier: off, the CDN's own from DNS, or pasted
  echConfig?: string; // base64 ECHConfigList, for "set"
}

/** What a bridge relay does before and during a shutdown (docs/BRIDGE.md). */
export interface ShutdownSettings {
  pollCdn?: string; // the polling carrier through a CDN name
  rdnsZone?: string; // the reverse DNS carrier's zone: its NS points at the server abroad
  rdnsResolvers?: string[]; // resolvers inside Iran, host:port
  targetIps?: string[]; // more addresses of the server abroad
  budgetGb?: number | null; // per address abroad, over budgetDays (0: 50 GB in 4 days; null: its field holds no number, and is not saved like that)
  budgetDays?: number | null;
  hop?: number; // a relay inside Iran the Bridge goes through (0: none)
  watch?: string; // "", auto, off, or a network state to hold
  emergencyDomain?: string; // the relay's own name for its emergency configs
  emergencyPort?: number | null; // the HTTPS one's port, chosen once (0: the panel picks)
  emergencyDns?: boolean; // also a DNS tunnel under t.<domain>
  emergencyResolver?: string; // the resolver the DNS one is given (empty: the relay itself)
  emergencyFrom?: number; // the least network state they wake at (0: whitelist)
  emergencyForce?: boolean; // awake whatever the state
}

/** One round of a relay's probes of its own network. */
export interface NetRound {
  at: number;
  foreign: number; // addresses abroad tried
  foreignTcp: number; // of them: TCP connected
  foreignTls: number; // of them: TLS finished
  reset: number; // of them: cut during the handshake
  domesticN: number;
  domestic: number;
  pingN: number;
  ping: number;
  lookupN: number;
  lookup: number;
  bridgeUp: boolean;
  bridgeVia?: string;
}

/** A change of a relay's network state. */
export interface NetChange {
  at: number;
  from: string;
  to: string;
  why: string; // detected, held by the admin, released, watch turned off
}

/** A relay's emergency configs, live. */
export interface EmergencyStat {
  awake: boolean;
  since?: number;
  https?: string; // empty when it serves, else why not
  dns?: string;
  streams: number; // handed to the server abroad since they woke
  certError?: string;
  certExpiry?: number;
}

/** A bridge relay's network as it sees it: normal, filtered, whitelist, ping or shutdown. */
export interface NetReport {
  state: string;
  since: number;
  mode: string; // auto, off, or the state the admin holds
  detected?: string; // what the probes say, held or not
  pending?: string; // a new state waiting out its hold
  last?: NetRound;
  history?: NetChange[]; // newest last
  emergency?: EmergencyStat;
}

/** One port a relay forwards to its target server. */
export interface RelayStat {
  name: string;
  listen: number;
  network: "tcp" | "udp" | "tcp+udp";
  target: string;
  listening: boolean;
  error?: string;
  conns: number;
  up: number;
  down: number;
  rttMs: number; // -1 unreachable, 0 not checked
}

/** Another server this panel runs protocols on. */
export interface NodeView {
  id: number;
  name: string;
  /** its country, from where its address is ("" or absent: not known) */
  cc?: string;
  address: string;
  agentPort: number;
  fingerprint: string;
  enabled: boolean;
  lastSeen: number;
  createdAt: number;
  paired: boolean;
  link?: boolean; // it keeps its own link to the panel (works behind any firewall)
  online: boolean;
  error: string;
  lastTry: number;
  status: NodeStatus | null;
  inbounds: number;
  rateUp: number;
  rateDown: number;
  role: "server" | "relay";
  relayTarget: number; // 0 = this panel's server
  relayOnly: boolean;
  relayShift: number;
  relayMode: "forward" | "reverse" | "bridge";
  relayPort: number; // a reverse relay's tunnel port
  country?: string; // a relay's country as the owner set it ("": from its address)
  region?: string; // a relay's country in effect: the owner's, else from its address when served, else the default
  targetName?: string;
  tunnelLinks: number; // this server's links to a reverse relay in front of it
  tunnelError?: string;
  bridge?: BridgeSettings; // a bridge relay's carriers (for the edit dialog)
  bridgeClient?: BridgeClientStat; // the target's Bridge session to the relay (this server's own, or the target's report)
  // a relay: the target's protocols whose port on the relay is one the relay holds itself
  relayConflicts?: { port: number; name: string; with: string }[];
  domain: string; // the server's own domain ("" = none)
  realCert: boolean;
  names?: NodeName[]; // more names on its address, configs through each
  namesOnly: boolean; // configs only through the names
  nameChecks?: Record<string, NameCheck>; // what each name's DNS says
  // the server runs another version than the panel: via "panel" (its binary)
  // or "github"; "" with a reason (old: no remote updates yet; dev: a dev panel)
  update?: { panel: string; via: "panel" | "github" | ""; newer: boolean; reason?: "old" | "dev" } | null;
}

/** One more name of a server or relay. */
export interface NodeName { name: string; role: "direct" | "cdn"; label?: string; configs: boolean }
/** What a name's DNS says (the Domains page's check). */
export interface NameCheck {
  name: string; points: "here" | "cloudflare" | "elsewhere" | "mixed" | "none"; status: "ok" | "warn" | "bad"; problems: string[]; at: number;
}

export interface Line {
  id: number;
  preset: string;
  name: string;
  group: Group;
  remark: string;
  port: number;
  enabled: boolean;
  error: string;
  up: number;
  down: number;
  rateUp: number;
  rateDown: number;
}

export interface CoreStatus {
  name: string;
  installed: boolean;
  running: boolean;
  version: string;
  uptime: number;
  restarts: number;
  error: string;
  /** nothing to serve, so stopped on purpose */
  idle?: boolean;
  /** part of Dunvex itself: nothing to install or update */
  builtIn?: boolean;
  /** older than the one that belongs to the server's Dunvex: that one did not come yet */
  old?: boolean;
}

export interface SystemInfo {
  hostname: string;
  os: string;
  arch: string;
  cores: number;
  cpu: number;
  load: number[] | null;
  memTotal: number;
  memUsed: number;
  swapTotal: number;
  swapUsed: number;
  diskTotal: number;
  diskUsed: number;
  uptime: number;
  netUp: number;
  netDown: number;
  netSent: number;
  netRecv: number;
  tcp: number;
  udp: number;
  publicIp: string;
}

export interface Overview {
  role?: Role;
  quota?: Quota;
  devices: number;
  lines: Line[];
  users: number;
  online: number;
  statuses: Partial<Record<Status, number>>;
  today: { up: number; down: number };
  month: { up: number; down: number };
  lifetime: number;
  series: { t: number; up: number; down: number }[];
  top: { id: number; name: string; bytes: number }[];
  live: { t: number; up: number; down: number }[];
  system: SystemInfo;
  history: { t: number; cpu: number; mem: number; up: number; down: number }[];
  cores: CoreStatus[];
  coreErrors: Record<string, string>;
  inboundErrs: number;
  inbounds: number;
  inboundsOn: number;
  version: string;
  /** the owner's name for this server (Servers page); empty: its host name */
  serverName?: string;
  /** this server's country, from where its address is */
  serverCC?: string;
  /** this server's clock */
  clock?: ClockState;
}

export interface ConfigEntry {
  inboundId: number;
  preset: string;
  name: string;
  link: string;
  /** set for a config that is a whole file (AmneziaWG .conf) */
  file?: string;
  /** its QR as SVG, sent inline so the private key never goes in a URL */
  qr?: string;
  /** what an app without this link type needs typed in (an open DNS tunnel) */
  note?: string;
  /** only the owner gets it: a line without encryption, never in what users get */
  held?: boolean;
}

/** saves text as a file in the browser */
export function saveText(name: string, text: string) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

export const qrURL = (text: string) => BASE + "tools/qr?text=" + encodeURIComponent(text);

// ---------------------------------------------------------------- billing

export interface Plan {
  id: number;
  name: string;
  note: string;
  /** in the shop's own currency */
  price: number;
  /** in the shop's other currencies (none: not sold in it) */
  prices?: Record<string, number>;
  dataLimit: number;
  days: number;
  ipLimit: number;
  inboundIds: number[];
  startOnFirstUse: boolean;
  enabled: boolean;
  sort: number;
  createdAt: number;
  resellerPrice?: number;
}

export type OrderStatus = "pending" | "review" | "paid" | "rejected" | "cancelled" | "expired";
export type PayMethod = "card" | "zarinpal" | "usdt" | "usdt_ton" | "ton" | "wallet" | "manual";

export interface Order {
  id: number;
  code: string;
  kind: "new" | "renew" | "topup";
  planId: number;
  planName: string;
  userId: number;
  adminId: number;
  amount: number;
  /** the currency of amount ("" for an order from before currencies: the shop's own) */
  currency?: string;
  method: PayMethod;
  status: OrderStatus;
  contact: string;
  tgChat: number;
  receipt: string;
  receiptNote: string;
  payRef: string;
  cryptoAmount: string;
  note: string;
  createdAt: number;
  paidAt: number;
  doneAt: number;
  /** a paid order not delivered yet: why the last try failed, and how many tries so far (retried every 10 minutes) */
  deliverError?: string;
  deliverTries?: number;
  /** what the order bought, frozen when it was made */
  terms?: { name: string; dataLimit: number; days: number; ipLimit: number; inboundIds: number[]; startOnFirstUse: boolean };
  userName: string;
  adminName: string;
  page: string;
}

export interface BankCard { number: string; holder: string; bank: string; currency?: string }

export interface BillingSettings {
  shop: boolean;
  bot: boolean;
  title: string;
  /** an older panel's own name for its money */
  currency: string;
  /** the shop's own currency, the ones buyers can pay in, and the ones the owner added */
  currencyCode: string;
  currencies: string[];
  customCurrencies: Currency[];
  support: string;
  card: boolean;
  cards: BankCard[];
  zarinpal: boolean;
  zarinpalMerchant: string;
  zarinpalSandbox: boolean;
  usdt: boolean;
  usdtAddress: string;
  usdtRate: number;
  tronApiKey: string;
  /** USDT on TON and Toncoin, to one TON address; Toncoin at the owner's price */
  tonUsdt: boolean;
  ton: boolean;
  tonAddress: string;
  tonRate: number;
  wallet: boolean;
  discount: number;
  orderHours: number;
}

export interface BillingSummary {
  settings: BillingSettings;
  shopUrl: string;
  methods: PayMethod[] | null;
  stats: { todayCount: number; todayTotal: number; monthCount: number; monthTotal: number; review: number };
}

/** What the sales filters select, summed on the server (not just the page on screen). */
export interface OrderTotals {
  count: number;
  paid: number;
  /** money that came in: paid orders not paid from a wallet */
  received: number;
  /** paid from reseller wallets: credit already counted when it was topped up */
  fromWallets: number;
  /** paid but not applied yet */
  undelivered: number;
  /** money in the shop's other currencies, never added to received */
  byCurrency?: { currency: string; paid: number; received: number; fromWallets: number }[];
}

export interface WalletTx { id: number; adminId: number; amount: number; balance: number; orderId: number; note: string; at: number }

export interface WalletInfo {
  enabled: boolean;
  balance: number;
  discount: number;
  methods: PayMethod[] | null;
  currency: string;
  currencyCode?: string;
  transactions: WalletTx[];
}

/** 150000 → "150,000" (Latin digits, as on the shop) */
export const money = (v: number) => Math.round(v).toLocaleString("en-US");

/** A place from the server's offline data. */
export interface GeoPlace { city?: string; region?: string; cc: string; lat: number; lon: number }
/** One address a user is connected from, with where it is and what it reached (user detail). */
export interface DeviceInfo {
  ip: string;
  lastSeen: number;
  via: number[]; // 0 is this server, others node ids
  place?: GeoPlace;
  net?: { asn: number; org: string };
  precise?: boolean;
  relay?: number;
  servers: string[];
  protocols?: string[]; // what it used, by the protocols' names
  online: boolean; // seen in the last 90 seconds
}
/** GET /network/users: servers and the places users connect from, never addresses. */
export interface MapServer { id: number; name: string; role: string; target?: number; online: boolean; place?: GeoPlace; network?: string; asn?: number }
export interface MapDevice { user: string; uid: number; via: number[]; relay?: number; last: number; asn?: number; org?: string }
export interface MapPlace extends GeoPlace { precise: boolean; devices: MapDevice[] }
/** GET /network/operators: how each protocol and path did on each operator this week. */
export interface OperatorPath { inbound: number; via: number; name: string; users: number; days: number; bytes: number; perDay: number; class: "good" | "weak" | "" }
export interface OperatorView { asn: number; org: string; cc: string; users: number; paths: OperatorPath[] }
export interface Operators { operators: OperatorView[]; days: number; ordering: boolean }
export interface UserMap { servers: MapServer[]; places: MapPlace[]; devices: number; users: number; relayed: number; unplaced: number; city: boolean; source?: string; window: number }

// ================================================================= analytics

export type ARange = "24h" | "7d" | "30d" | "90d";
export interface ABucket { t: number; up: number; down: number }
export interface ACount { t: number; n: number }
export interface APart { key: string; label?: string; cc?: string; bytes: number; users: number; id?: number; port?: number; group?: Group; remark?: string }
export interface AMoney { t: number; amount: number; count: number }
export interface AMoneyPart { key: string; label?: string; amount: number; count: number }
export interface AProtocol { id: number; preset: string; name: string; group: Group; remark: string; port: number; node: number; nodeName: string; enabled: boolean; bytes: number; users: number; lifetime: number; rateUp: number; rateDown: number }
export interface ACarrier { name: string; up: boolean; rttMs: number; lossPct: number; rateDown?: number; rateUp?: number; lastErr?: string }
export interface AServer { id: number; name: string; kind: "local" | "server" | "relay" | "bridge"; online: boolean; enabled?: boolean; bytes: number; users: number; rateUp: number; rateDown: number; cpu?: number; mem?: number; inbounds: number; target?: number; targetName?: string; carriers?: ACarrier[]; cc?: string }
export interface AKV { key: string; label?: string; cc?: string; n: number }
export interface AHitDay { day: number; kind: string; n: number }
export interface AHost { host: string; kind: string; n: number }
export interface AEventCount { t: number; kind: string; n: number }
export interface AnalyticsData {
  range: ARange; from: number; to: number; step: number; offset: number; ispKeepDays: number; version: string;
  traffic: { series: ABucket[]; total: { up: number; down: number }; prev: { up: number; down: number }; peak: ABucket; week: { dow: number; hour: number; bytes: number }[]; live: ABucket[] };
  users: {
    total: number; statuses: Partial<Record<Status, number>>; online: number; devices: number; multiDevice: number;
    active: ACount[]; activeCount: number; prevActive: number; created: ACount[]; createdCount: number; prevCreated: number;
    expiring: { d1: number; d3: number; d7: number; d30: number }; nearLimit: number; top: { id: number; name: string; up: number; down: number; hours: number }[];
  };
  protocols: AProtocol[];
  servers: AServer[];
  operators: { asn: number; org: string; cc: string; bytes: number; users: number }[];
  countries: APart[];
  ispDays: APart[];
  devicesNow: { total: number; countries: AKV[]; operators: AKV[]; protocols: AKV[]; servers: AKV[] };
  sales: { currency: string; currencyCode?: string; others?: AMoneyPart[]; series: AMoney[]; total: number; count: number; prevTotal: number; prevCount: number; open: number; buyers: number; byPlan: AMoneyPart[]; byMethod: AMoneyPart[]; byKind: AMoneyPart[]; statuses: Record<string, number> };
  security: {
    events: AEventCount[]; failed: AEventCount[]; failedCount: number; prevFailed: number; recentFails: Event[];
    hits: AHitDay[]; hitTotals: Record<string, number>; hosts: AHost[];
    filter: { guard: boolean; guardLists: number; guardDomains: number; strict: boolean; kids: boolean; notice: boolean; blockLists: number; blockDomains: number; blockIPs: number; ended: boolean; ads: boolean; adult: boolean };
  };
  health: { at: number; took: number; running: boolean; hours: number; next?: number; summary: { total: number; ok: number; fail: number; skip: number }; results: { inboundId: number; preset: string; name: string; server?: string; via?: string; status: string; ms?: number; error?: string }[] };
  system: { now: SystemInfo; history: { t: number; cpu: number; mem: number; up: number; down: number }[]; cores: CoreStatus[] };
}
export interface AnalyticsLive { t: number; live: ABucket[]; inbounds: Record<string, { up: number; down: number }>; nodes: Record<string, { up: number; down: number }>; online: number; devices: number; system: SystemInfo }
export interface AnalyticsDrill {
  dim: string; key: string; title?: string; sub?: string; cc?: string; port?: number; relay?: boolean; range: ARange; from: number; step: number;
  days?: APart[]; traffic?: ABucket[]; user?: User;
  parts?: { protocols?: APart[]; operators?: APart[]; countries?: APart[]; users?: APart[]; relays?: APart[] };
  money?: AMoney[]; total?: number; count?: number; methods?: AMoneyPart[]; orders?: Order[]; currency?: string; plan?: Plan;
}
