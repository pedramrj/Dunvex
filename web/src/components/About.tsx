// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
// Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.

// Settings › About. The panel's nameplate, as the instrument would carry it on
// its back: the approved mark on the same brushed metal as the membership plate
// and the rack units (graphite at night, aluminium by day), the version that is running (the server writes it
// into the page, so an update changes it), whether a newer release is out
// (admins), the license, the maker and the source. Under it the colophon says
// in plain words what the license and the copyright mean, and the credits name
// the software and data Dunvex works with, each under its own license.
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { ArrowUpRight, BookText, Boxes } from "lucide-react";
import { api, VERSION, VERSION_LABEL, type Versions } from "../lib/api";
import { useI18n, type Key } from "../lib/i18n";
import { navigate } from "../App";
import { Logo, Wordmark } from "./Logo";
import { GitHubMark, REPO_URL } from "./Signature";
import { Panel } from "./ui";
import { useMotionOK } from "./viz";

export const PROFILE_URL = "https://github.com/pedramrj";
const LICENSE_URL = REPO_URL + "/blob/main/LICENSE";
const NOTICE_URL = REPO_URL + "/blob/main/NOTICE";
const released = /^v?\d+\.\d+\.\d+$/.test(VERSION);
const NOTES_URL = released ? `${REPO_URL}/releases/tag/${VERSION_LABEL}` : `${REPO_URL}/releases`;
const bare = (url: string) => url.replace(/^https:\/\//, "");

type Credit = { name: string; url: string; license: string };
/** What Dunvex runs, reads and draws with (NOTICE has the complete list). */
const CREDITS: { key: Key; items: Credit[] }[] = [
  {
    key: "abCores",
    items: [
      { name: "Xray-core", url: "https://github.com/XTLS/Xray-core", license: "MPL-2.0" },
      { name: "sing-box", url: "https://github.com/SagerNet/sing-box", license: "GPL-3.0-or-later" },
      { name: "mtg", url: "https://github.com/9seconds/mtg", license: "MIT" },
      { name: "TrustTunnel", url: "https://github.com/TrustTunnel/TrustTunnel", license: "Apache-2.0" },
      { name: "Mieru", url: "https://github.com/enfein/mieru", license: "GPL-3.0" },
      { name: "Slipstream", url: "https://github.com/EndPositive/slipstream", license: "Apache-2.0" },
      { name: "amneziawg-go", url: "https://github.com/amnezia-vpn/amneziawg-go", license: "MIT" },
      { name: "dnstt", url: "https://www.bamsoftware.com/software/dnstt/", license: "CC0-1.0" },
      { name: "VayDNS", url: "https://github.com/net2share/vaydns", license: "CC0-1.0" },
    ],
  },
  {
    key: "abData",
    items: [
      { name: "IP Geolocation by DB-IP", url: "https://db-ip.com", license: "CC-BY-4.0" },
      { name: "Natural Earth", url: "https://www.naturalearthdata.com", license: "" },
    ],
  },
  {
    key: "abType",
    items: [
      { name: "Estedad", url: "https://github.com/aminabedi68/Estedad", license: "OFL-1.1" },
      { name: "Vazirmatn", url: "https://github.com/rastikerdar/vazirmatn", license: "OFL-1.1" },
      { name: "Geist", url: "https://github.com/vercel/geist-font", license: "OFL-1.1" },
      { name: "JetBrains Mono", url: "https://github.com/JetBrains/JetBrainsMono", license: "OFL-1.1" },
    ],
  },
  {
    key: "abUi",
    items: [
      { name: "React", url: "https://react.dev", license: "MIT" },
      { name: "Motion", url: "https://motion.dev", license: "MIT" },
      { name: "GSAP", url: "https://gsap.com/standard-license", license: "Standard License" },
      { name: "Lucide", url: "https://lucide.dev", license: "ISC" },
      { name: "flag-icons", url: "https://github.com/lipis/flag-icons", license: "MIT" },
      { name: "Bubble Tea, Lip Gloss", url: "https://github.com/charmbracelet", license: "MIT" },
    ],
  },
];

export function AboutTab({ admin }: { admin: boolean }) {
  return (
    <>
      <Nameplate admin={admin} />
      <Colophon />
      <Credits />
    </>
  );
}

// ---------------------------------------------------------------- the nameplate

function Nameplate({ admin }: { admin: boolean }) {
  const { t } = useI18n();
  const motion = useMotionOK();
  const plate = useRef<HTMLElement>(null);
  const [vers, setVers] = useState<Versions | null>(null);
  // the release check is the Servers page's; this only reads what it last found
  useEffect(() => { if (admin) api<Versions>("versions").then(setVers).catch(() => {}); }, [admin]);
  // light over the metal follows a mouse, as on the membership plate
  useEffect(() => {
    const el = plate.current;
    if (!el || !motion || !matchMedia("(hover: hover) and (pointer: fine)").matches) return;
    let raf = 0, x = 0, y = 0;
    const move = (e: PointerEvent) => {
      x = e.clientX; y = e.clientY;
      if (raf) return;
      raf = requestAnimationFrame(() => {
        raf = 0;
        const r = el.getBoundingClientRect();
        el.style.setProperty("--mx", (((x - r.left) / r.width) * 100).toFixed(1) + "%");
        el.style.setProperty("--my", (((y - r.top) / r.height) * 100).toFixed(1) + "%");
      });
    };
    el.addEventListener("pointermove", move);
    return () => { el.removeEventListener("pointermove", move); cancelAnimationFrame(raf); };
  }, [motion]);

  const self = vers?.servers.find((s) => s.id === 0);
  const state = !vers?.latest || !self ? null : self.behind
    ? (
      <span className="np-state">
        <span className="led am" />
        <bdi>{t("abNewer").replace("{v}", vers.latest)}</bdi>
        <button type="button" className="np-go" onClick={() => navigate("nodes")}>{t("abUpdate")}</button>
      </span>
    )
    : <span className="np-state"><span className="led on" /><bdi>{t("abUpToDate")}</bdi></span>;

  return (
    <section ref={plate} className="np" dir="ltr" translate="no" aria-label={t("about")}
      style={{ "--metal": "url(brand/plate-brushed.jpg)", "--bevel": "url(brand/plate-bevel.png)" } as CSSProperties}>
      <div className="np-head">
        <Logo part="emblem" className="np-em" />
        <div className="np-id">
          <Wordmark height={19} />
          <p className="np-by">Powered by Pedram</p>
        </div>
        <div className="np-ver">
          <span className="ss">Version</span>
          <b className="np-fig">{released && <small>v</small>}{released ? VERSION_LABEL.replace(/^v/, "") : VERSION_LABEL}</b>
          {state}
        </div>
      </div>
      <dl className="np-fields">
        <div><dt className="ss">License</dt><dd>AGPL-3.0-or-later</dd></div>
        <div><dt className="ss">Made by</dt><dd>Pedram</dd></div>
        <div>
          <dt className="ss">Source</dt>
          <dd>
            <a href={REPO_URL} target="_blank" rel="noopener noreferrer" className="np-link">
              <span className="mono">{bare(REPO_URL)}</span><ArrowUpRight aria-hidden />
            </a>
          </dd>
        </div>
      </dl>
      <p className="np-foot">Copyright © 2026 Pedram. All rights reserved where not granted by the license.</p>
    </section>
  );
}

// ---------------------------------------------------------------- the colophon

function Row({ term, children }: { term: Key; children: ReactNode }) {
  const { t } = useI18n();
  return (
    <div className="ab-row">
      <dt>{t(term)}</dt>
      <dd>{children}</dd>
    </div>
  );
}

function Out({ href, children, mono }: { href: string; children: ReactNode; mono?: boolean }) {
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className="ab-link">
      <bdi className={mono ? "mono" : undefined}>{children}</bdi>
      <ArrowUpRight className="size-3.5 shrink-0" aria-hidden />
    </a>
  );
}

function Colophon() {
  const { t } = useI18n();
  return (
    <Panel icon={<BookText className="size-4" />} title={t("abColophon")}>
      <dl className="ab-sheet">
        <Row term="abMaker">
          <p className="ab-lead">{t("abMakerName")}</p>
          <p>{t("abMakerText")}</p>
          <p className="ab-links">
            <a href={PROFILE_URL} target="_blank" rel="noopener noreferrer" className="ab-link">
              <GitHubMark className="size-3.5 shrink-0" />
              <bdi className="mono">{bare(PROFILE_URL)}</bdi>
              <span className="sr-only">{t("abProfile")}</span>
              <ArrowUpRight className="size-3.5 shrink-0" aria-hidden />
            </a>
          </p>
        </Row>
        <Row term="abSource">
          <p>{t("abSourceText")}</p>
          <p className="ab-links">
            <Out href={REPO_URL} mono>{bare(REPO_URL)}</Out>
            <Out href={NOTES_URL}>{released ? t("abNotes").replace("{v}", VERSION_LABEL) : t("abReleases")}</Out>
          </p>
        </Row>
        <Row term="abLicense">
          <p className="ab-lead">
            <span><bdi>GNU Affero General Public License v3.0 or later</bdi></span>
            <span className="ab-tag mono">AGPL-3.0-or-later</span>
          </p>
          <dl className="ab-terms">
            <div><dt>{t("abFree")}</dt><dd>{t("abFreeText")}</dd></div>
            <div><dt>{t("abTerms")}</dt><dd>{t("abTermsText")}</dd></div>
            <div><dt>{t("abWarranty")}</dt><dd>{t("abWarrantyText")}</dd></div>
          </dl>
          <p className="ab-links">
            <Out href={LICENSE_URL}>{t("abLicenseText")}</Out>
            <Out href={NOTICE_URL}>{t("abNotice")}</Out>
          </p>
        </Row>
        <Row term="abCopyright">
          <p className="ab-lead"><bdi>Copyright © 2026 Pedram</bdi></p>
          <p>{t("abCopyrightText")}</p>
        </Row>
        <Row term="abBrand">
          <p>{t("abBrandText")}</p>
        </Row>
      </dl>
    </Panel>
  );
}

// ---------------------------------------------------------------- the credits

function Credits() {
  const { t } = useI18n();
  return (
    <Panel icon={<Boxes className="size-4" />} title={t("abBuilt")} sub={t("abBuiltSub")}>
      <div className="ab-credits">
        {CREDITS.map((g) => (
          <section key={g.key}>
            <h3>{t(g.key)}</h3>
            <ul>
              {g.items.map((c) => (
                <li key={c.name}>
                  <a href={c.url} target="_blank" rel="noopener noreferrer" dir="ltr">{c.name}</a>
                  <span className={c.license ? "ab-tag mono" : "ab-tag"} dir={c.license ? "ltr" : undefined}>{c.license || t("abPublicDomain")}</span>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
      <p className="ab-more">
        {t("abMore")} <Out href={NOTICE_URL} mono>NOTICE</Out>
      </p>
    </Panel>
  );
}
