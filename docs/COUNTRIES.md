# Country profiles: Dunvex wherever the internet is censored

[فارسی در پایین ↓](#پروفایل-کشورها)

Dunvex is for users in any country that filters or cuts the internet. Each such country has a **profile**
(`internal/regions`): how it filters, and what the panel does for users and relays there. Iran is one of them; its
full report is [IRAN-2026.md](IRAN-2026.md).

Research of December 2026, from public sources: measurement projects (OONI, GFW Report, Censored Planet, net4people),
rights groups (Freedom House, Human Rights Watch, Access Now), regulators' statements and the press. Every finding
below carries its date and its source. Most are measurements from a few vantage points or reports of one moment:
treat them as signs, not laws, and look at the date before leaning on one. **The legal notes are for awareness, not
legal advice.**

Profiles: Iran, China, Russia, Turkmenistan, Myanmar, Pakistan, Turkey, the United Arab Emirates, Saudi Arabia, Qatar,
Oman, Egypt, Belarus, Vietnam, Uzbekistan, Kazakhstan, Venezuela, Cuba and Ethiopia.

## What a profile changes

| Part | Follows | What happens |
| --- | --- | --- |
| Config order | the user's country | Configs that carried traffic this week for users on the same operator still come first and the ones that barely move still come last. Among the configs in between, the presets the profile prefers come first and the ones it says are detected there go last. When the panel serves more than one country, the ones through a relay in another country come after the rest of them. Nothing is hidden. Off with Settings › Subscription › *Order subscriptions by the user's operator*. |
| Sites that open directly | the user's country | With *Each user's own country's sites open directly on their devices* on (Routing), sing-box, Clash and Xray subscriptions send the country's own sites and addresses straight from the device, outside the VPN, where the internet provider sees them. sing-box and Xray find their addresses with the device's own DNS, Clash with 1.1.1.1 and 8.8.8.8 over HTTPS, in China with AliDNS and DNSPod ([ROUTING.md](ROUTING.md#who-finds-a-sites-address-on-the-device)). |
| Server routing | the countries served | Routing › *The countries' own sites* (direct, block or WARP) covers the own sites of every country the panel serves. |
| Emergency configs | the user's country | The 🆘 configs in a subscription are those of the relays in the user's country. |
| Emergency pack | the user's country | Names the country and its domain, with its own tips: past shutdowns, whitelists, mobile cuts, a poor CDN, blocked QUIC. |
| A relay's checks | the relay's country | "Seen from *country*"; its network watch tries that country's own sites against foreign ones to tell a normal day from filtering, a whitelist or a shutdown. |
| A server's clock | the server's country | When the time sites abroad do not answer (in a shutdown), a server keeps its clock from its country's own sites ([CLOCK.md](CLOCK.md)). |
| A relay's emergency domain | the relay's country | A name on the country's own domain (`relay.example.ir`, `relay.example.cn`…). In China it needs an ICP filing. |
| Hop relays | the relays' countries | Two relays chained to each other must stand in the same country. |
| The owner's view | | Settings › Countries: what each country's censor does, the CDN rating, the camouflage that works, the legal note, and users and relays per country. |

## A user's country, a relay's country

A user is counted in, first to last:

1. the country the owner set on the user (Users › the user › *User's country*);
2. the country set for one of the user's tags (Settings › Countries › *A country per tag*);
3. the served country the subscription is fetched from right now, from the panel's offline network data (DB-IP
   Lite); the panel's own addresses, private ones and Cloudflare's do not count, and the user's newest device address
   stands in when the request carries none;
4. the served country the subscription was last fetched from (kept, so a fetch through the VPN still knows);
5. the panel's default.

A relay stands in the country the owner set on it (Servers › the relay › *Relay's country*), else the country of its address
when the panel serves that country, else the default. An address placed in a country the panel does not serve is more
likely misplaced than a relay for nobody, so it falls back to the default.

**Settings › Countries** sets the countries served and the default. A panel that never opens it serves Iran alone,
with Iran as the default, and behaves exactly as before. The lookup runs on the panel's server: no address leaves it.
The tab also counts the users seen this week in countries that have a profile but are not served, so the owner sees
when to add one.

## OONI's public data (off by default)

OONI Probe users run tests in most of these countries. With *Use OONI's data* on (Settings › Countries), the panel
asks OONI's aggregation API (`api.ooni.io`), at most every six hours, how the names and addresses its configs use
fared in each served country over the last two weeks, and shows "*x* of *n* measurements show blocking" next to its
own relays' checks. It sends those names and addresses and nothing else. OONI's data is licensed
[CC BY-NC-SA 4.0](https://ooni.org/data/): non-commercial, with credit to OONI. A panel that sells access should ask
OONI before turning it on.

## What works where

"First" and "Last" are what the config order does with the presets the profile names (Reality = VLESS Reality with
Vision, XHTTP or the universal transport). "CDN" rates configs through Cloudflare's CDN there. The camouflage keys:
**self** is Reality that "steals" the server's own name ([IRAN-2026.md](IRAN-2026.md)), **ech** a CDN with ECH on,
**whitelist** names on the country's whitelist through a relay inside it, **fragment** the TLS fragment, **port-hop**
Hysteria2 port hopping, **rotate** moving to a fresh address before one wears out, **relay** a relay inside the
country.

| Country | First | Last | CDN | Camouflage | Shutdowns seen | Newest finding |
| --- | --- | --- | --- | --- | --- | --- |
| Iran | (the operator data) | WireGuard, OpenVPN | good, with ECH | self, ech, rotate, port-hop, relay, fragment | national, whitelist, mobile | 2026-10-01 |
| China | Reality, Hysteria2, AnyTLS, NaiveProxy, Trojan | WireGuard, OpenVPN, Shadowsocks, VMess (WS, mKCP), SOCKS, HTTP | mixed | self, port-hop, fragment | — | 2025-08-20 |
| Russia | Reality, AmneziaWG, Trojan-Reality | WireGuard, OpenVPN, CDN | poor | relay, whitelist, self, rotate | mobile, whitelist | 2026-04-07 |
| Turkmenistan | Reality | WireGuard, OpenVPN, CDN | poor | self, rotate, relay | national | 2025-08-01 |
| Myanmar | Reality, Hysteria2 | WireGuard, OpenVPN | good | self, relay | regional, mobile | 2025-07-30 |
| Pakistan | Reality, Hysteria2 | WireGuard, OpenVPN | good | self, fragment | mobile | 2025-11-13 |
| Turkey | — | — | good | self, ech | throttling | 2025-09-08 |
| UAE | — | WireGuard, OpenVPN | good | self | — | 2025-12-01 |
| Saudi Arabia | — | — | good | self | — | 2017-09-20 |
| Qatar | — | — | good | self | — | 2017-10-01 |
| Oman | — | — | good | self | — | 2024-12-01 |
| Egypt | — | WireGuard, OpenVPN | good | self | — | 2025-02-01 |
| Belarus | Reality | WireGuard, OpenVPN | good | self, rotate | national | 2025-09-04 |
| Vietnam | — | — | good | self | — | 2025-07-10 |
| Uzbekistan | — | — | good | self | regional, mobile | 2025-05-31 |
| Kazakhstan | — | — | good | self | national | 2024-06-01 |
| Venezuela | — | — | good | self | — | 2026-03-04 |
| Cuba | — | — | good | self | national | 2025-05-30 |
| Ethiopia | — | — | good | self | regional, mobile | 2025-06-01 |

WireGuard and OpenVPN go last wherever VPNs are hunted: their handshakes are fixed and easy to spot (Iran, Russia and
Turkmenistan below). Where a profile names nothing, the panel's own order and the operator data decide. A relay's
network watch uses four sites inside the country and four abroad that are normally reachable from it (in China:
GitHub, Cloudflare, Python and Debian, since Google is blocked and Microsoft and Apple serve China from inside it).

## The countries

### Iran (IR)

- **8 Jan 2026**: regional disruptions turned into a total blackout, then into access limited to a whitelist
  ([filter.watch, 28 Jan 2026](https://filter.watch/english/2026/01/28/network-monitoring-january-2026-from-regional-disuptions-to-total-blackout-and-whitelisted-access/)).
- **26–27 May 2026**: access came back after months; NetBlocks put connectivity near 86% of normal, Kentik near 40%
  ([AP via OPB, 28 May 2026](https://www.opb.org/article/2026/05/28/iranians-are-back-online-after-a-monthslong-shutdown/)).
- **May 2026 on**: whitelist mode, a source-address allowlist with SNI resets on top; about 0.07% of Iranian addresses
  reached abroad ([net4people #630](https://github.com/net4people/bbs/issues/630)).
- **June–July 2026**: an address carrying Reality was blocked after about four days or 50 GB; WireGuard was blackholed
  after its handshake while AmneziaWG worked; blocked names were answered with 10.10.34.34
  ([net4people #628](https://github.com/net4people/bbs/issues/628)).
- **October 2026**: on some routes only ping got out; Cloudflare's CDN without ECH was cut right after the handshake,
  with ECH it carried 44–48 MB/s ([net4people #676](https://github.com/net4people/bbs/issues/676)).

**Dunvex there:** WireGuard and OpenVPN last; the CDN counts as good only with ECH (the panel warns when ECH is off);
Reality stealing its own name, ECH, a fresh address before 50 GB, port hopping, the Iran relay and the Bridge
([BRIDGE.md](BRIDGE.md)), the fragment as an option. Iran's sites (`category-ir`, `.ir`, `.ایران`, Iran's addresses)
open directly. Relays compare Aparat, Digikala, Shaparak and IRNA with Google, Microsoft, Apple and Cloudflare.
Everything else: [IRAN-2026.md](IRAN-2026.md).

**Legal:** a Supreme Council of Cyberspace resolution published in February 2024 prohibits using VPNs without a
licence; it names no penalty, and whether it makes using one a crime is disputed
([filter.watch, 4 Mar 2024](https://filter.watch/english/2024/03/04/the-use-of-vpns-is-prohibited-but-not-criminalized/)).

### China (CN)

- **Since Nov 2021**: the Great Firewall blocks fully encrypted traffic (Shadowsocks, VMess, obfs4) passively, by how
  random its first packet looks ([Wu et al., USENIX Security 2023](https://www.usenix.org/conference/usenixsecurity23/presentation/wu-mingshi)).
- **Since Apr 2024**: it decrypts QUIC Initial packets and blocks by the name inside
  ([Zohaib et al., USENIX Security 2025](https://www.usenix.org/conference/usenixsecurity25/presentation/zohaib)).
- **20 Aug 2025**: every connection to port 443 got forged resets for about 74 minutes
  ([GFW Report](https://gfw.report/blog/gfw_unconditional_rst_20250820/en)).
- **Undated**: a passive check resolves each SNI and flags connections whose address is not one of the name's, which
  catches Reality borrowing someone else's site ([net4people #668](https://github.com/net4people/bbs/issues/668)).

**Dunvex there:** Reality first (Vision, XHTTP, universal), then Hysteria2, AnyTLS, NaiveProxy and Trojan; WireGuard,
OpenVPN, both Shadowsocks, VMess over WebSocket and mKCP, SOCKS and HTTP last. The CDN is mixed. Reality stealing the
server's own name passes the SNI-to-DNS check. China's sites (`cn`, `.cn`, `.中国`, `.中國`, Chinese addresses) open
directly. Clash finds their addresses with AliDNS (`223.5.5.5`) and DNSPod (`1.12.12.12`) over HTTPS, which it reaches by
address, so nothing has to be resolved first, and sends Chinese addresses direct without resolving them; sing-box and
Xray ask the device's own DNS. Foreign names are asked through the VPN in all three.

**Emergency configs:** a site served from mainland China needs an ICP filing, so a relay's own domain there needs one
([Cloudflare's docs](https://developers.cloudflare.com/china-network/concepts/icp/)); the relay's form says so.

**Legal:** the MIIT notice of January 2017 requires a licence to provide VPN services
([Global Voices, 23 Jan 2017](https://globalvoices.org/2017/01/23/china-officially-outlaws-unauthorised-vpns/)). It
targets providers ([The Diplomat, Jul 2017](https://thediplomat.com/2017/07/china-clarifies-reports-of-vpn-ban)), but
local rules such as Chongqing's order users who get around the filter to disconnect, with warnings and fines
([JSIS](https://jsis.washington.edu/news/chinas-new-cybersecurity-regulations-analyzing-ban-vpn-services/),
[China Digital Times](https://chinadigitaltimes.net/2017/01/china-reinforces-great-firewall-new-vpn-rules/)).

### Russia (RU)

- **5 Nov 2024 on**: Cloudflare's Encrypted ClientHello is blocked ([heise](https://heise.de/-10012537),
  [net4people #393](https://github.com/net4people/bbs/issues/393),
  [FOCI 2025](https://petsymposium.org/foci/2025/foci-2025-0016.pdf)).
- **2024–2025**: the TSPU boxes every operator must run block WireGuard and OpenVPN by their handshakes; AmneziaWG and
  Reality are what reports say still works ([Amnezia](https://amnezia.org/en/blog/amnezia-vpn-no-connection-what-to-do),
  [TechRadar](https://www.techradar.com/vpn/vpn-privacy-security/detect-block-evade-how-to-survive-russias-vpn-crackdown)).
- **June 2025 on**: connections to foreign hosting (Hetzner, DigitalOcean, OVH, Cloudflare) freeze after about 16 KB
  ([Cloudflare](https://blog.cloudflare.com/russian-internet-users-are-unable-to-access-the-open-internet/),
  [Mediazona, 19 Jun 2025](https://en.zona.media/article/2025/06/19/cloudflare),
  [net4people #490](https://github.com/net4people/bbs/issues/490)).
- **Since Sep 2025**: during mobile shutdowns only a registry of "socially significant" services stays open, 57 sites
  in its first list ([Meduza, 7 Aug 2025](https://meduza.io/en/news/2025/08/07/russia-prepares-white-list-of-essential-services-to-keep-online-during-mobile-internet-blackouts),
  [Global Voices, 7 Oct 2025](https://globalvoices.org/2025/10/07/inside-net-russia-is-dismantling-free-internet-connections/));
  about 2,000 such shutdowns a month ([Carnegie, Dec 2025](https://carnegieendowment.org/russia-eurasia/politika/2025/12/russia-internet-restrictions?lang=ru)).
- **7 Apr 2026**: whitelists in at least 74 regions; 469 VPN services blocked by Roskomnadzor's count; Telegram
  restricted from about 10 Feb 2026 and WhatsApp blocked two days later
  ([Mediazona](https://zona.media/article/2026/04/07/russian_internet_censorship_2026)).

**Dunvex there:** Reality, AmneziaWG and Trojan over Reality first; WireGuard, OpenVPN and every CDN config last (ECH
is blocked and Cloudflare is throttled). Foreign servers wear down, so the profile leads with a relay inside Russia,
names from the whitelist through it (`vk.com`, `ya.ru`, `www.gosuslugi.ru`), Reality stealing its own name and fresh
addresses. Russia's sites (`category-ru`, `.ru`, `.su`, `.рф`) open directly.

**Legal:** advertising VPNs has been banned since 1 Mar 2024
([RSF](https://rsf.org/en/kremlin-steps-online-censorship-order-silence-last-opposition-voices-ahead-presidential-election));
since 1 Sep 2025 searching for material listed as extremist is fined, and using a VPN is an aggravating circumstance in
crimes ([Meduza, 31 Jul 2025](https://meduza.io/en/news/2025/07/31/putin-signs-law-penalizing-online-searches-for-content-deemed-extremist-by-russian-authorities),
[HRW, 24 Jul 2025](https://www.hrw.org/news/2025/07/24/russia-clamps-down-on-online-searches)).

### Turkmenistan (TM)

- **2023**: more than 122,000 domains blocked out of 15.5 million tested, often by DNS and SNI, plus whole address
  ranges of hosting and cloud providers ([Nourin et al., WWW 2023](https://arxiv.org/pdf/2304.04835),
  [Global Voices](https://globalvoices.org/2023/04/12/new-study-finds-internet-censorship-in-turkmenistan-reaches-over-122000-domains/)).
- **2024**: about three billion addresses were unblocked at once in July and blocked again by December; VPNs are
  hunted and sold on a gray market ([Cloudflare](https://blog.cloudflare.com/fresh-insights-from-old-data-corroborating-reports-of-turkmenistan-ip/),
  [Tor Project, Aug 2025](https://blog.torproject.org/Corruption-Control-Turkmenistan-internet-censorship-business)).

**Dunvex there:** Reality first; WireGuard, OpenVPN and CDN configs last (whole CDN ranges are blocked). Reality
stealing its own name, fresh addresses and a relay inside the country. Turkmenistan's sites open directly.

**Legal:** the authorities cut off homes that often use VPNs until their users sign a promise to stop, and search
phones ([HRW World Report 2025](https://www.hrw.org/world-report/2025/country-chapters/turkmenistan)).

### Myanmar (MM)

- **Since May–June 2024**: VPNs blocked, many providers failing at once
  ([TechRadar](https://www.techradar.com/vpn/vpn-privacy-security/myanmar-enforces-new-cybersecurity-law-and-vpn-usage-is-the-main-target),
  [Tom's Guide](https://www.tomsguide.com/computing/vpns/vpns-are-under-attack-in-myanmar-as-new-security-law-is-introduced)).
- **2024**: more than 130 regional blackouts ([RFA, 10 Jan 2025](https://www.rfa.org/english/myanmar/2025/01/10/myanmar-internet-freedom/)).
- **30 Jul 2025**: the Cybersecurity Law took effect (Notification 113/2025)
  ([Tilleke & Gibbins](https://www.tilleke.com/insights/myanmar-cybersecurity-law-takes-effect/10/)).

**Dunvex there:** Reality and Hysteria2 first, WireGuard and OpenVPN last; Reality stealing its own name and a relay
inside the country for the blackouts. Myanmar's sites open directly.

**Legal:** the law punishes providing VPN services without permission with up to six months in prison and a fine
([RFA, 2 Jan 2025](https://rfa.org/english/myanmar/2025/01/02/cybersecurity-law-vpn/)); reports disagree on whether
users are liable.

### Pakistan (PK)

- **17 Feb 2024 – 7 May 2025**: X was blocked, with TLS timeouts right after the ClientHello
  ([OONI](https://explorer.ooni.org/findings/255040833200),
  [ProPakistani, 7 May 2025](https://propakistani.pk/2025/05/07/pta-confirms-x-is-no-longer-banned-in-pakistan/)).
- **10 Nov 2024**: the PTA began blocking unregistered VPNs through its firewall
  ([ProPakistani](https://propakistani.pk/2024/11/10/pta-starts-blocking-vpns-nationwide/),
  [Dawn](https://www.dawn.com/news/1872149/pta-introduces-new-registration-portal-for-vpn-users)).
- **24 Nov 2024**: mobile data partly cut ahead of a protest
  ([AP via ABC News](https://abcnews.go.com/International/wireStory/pakistan-partially-stops-mobile-internet-services-ahead-pro-116174326)).

**Dunvex there:** Reality and Hysteria2 first, WireGuard and OpenVPN last; Reality stealing its own name, the
fragment. Pakistan's sites open directly.

**Legal:** VPNs must be registered with the PTA, which licenses VPN providers; it announced the first licences in
November 2025 ([TechRadar](https://techradar.com/vpn/vpn-privacy-security/pakistans-quest-to-regulate-vpn-usage-is-still-up-and-running)).

### Turkey (TR)

- **19–20 Mar 2025**: X, Facebook, Instagram, WhatsApp, YouTube and TikTok throttled for about 42 hours after the
  Istanbul mayor's arrest, Telegram's web version blocked; the same throttling on **8 Sep 2025**
  ([OONI](https://ooni.org/post/2025-turkiye-throttling-social-media/),
  [HRW, 8 May 2025](https://www.hrw.org/news/2025/05/08/social-media-companies-should-resist-turkish-state-censorship)).
- **2025**: access to 27 VPN providers is restricted ([Tom's Guide](https://www.tomsguide.com/computing/vpns/turkey-sees-huge-vpn-usage-spike-amid-reports-of-social-media-crackdown)).

**Dunvex there:** throttling hits named platforms, not VPNs as such; the profile names no presets. Reality stealing its
own name and a CDN with ECH. Turkey's sites (`.tr`) open directly; a relay's emergency domain goes under `.com.tr`.

**Legal:** besides the 27 providers, the law lets the authorities throttle platforms' bandwidth
([TechRadar](https://www.techradar.com/vpn/vpn-privacy-security/turkey-wants-to-make-it-easier-for-authorities-to-block-social-media-and-messaging-apps)).

### United Arab Emirates (AE)

- WhatsApp, FaceTime and other internet calls are blocked; only licensed operators and approved apps may offer
  them ([Gulf News](https://gulfnews.com/living-in-uae/telephone-internet/is-voip-internet-call-legal-in-the-uae-all-you-need-to-know-1.1574420761289);
  [Cloudwards, a VPN vendor, 2025](https://www.cloudwards.net/whatsapp-ban-in-dubai/)).

**Dunvex there:** WireGuard and OpenVPN last; Reality stealing its own name. The UAE's sites open directly.

**Legal:** using a VPN to reach blocked services may count as an offence under the cybercrime law; fines of AED
500,000 and more are reported by VPN vendors and are unverified.

### Saudi Arabia (SA)

- **20 Sep 2017**: internet calls that meet the regulator's rules were unblocked, and are monitored
  ([Arab News](https://www.arabnews.com/node/1164956)); WhatsApp and Viber calls stayed blocked at first
  ([Global Voices, 22 Sep 2017](https://globalvoices.org/2017/09/22/saudi-arabia-eases-restrictions-on-messaging-apps-but-whatsapp-and-viber-are-still-blocked/)).

**Dunvex there:** Reality stealing its own name; Saudi sites open directly. The newest finding is old: check before
relying on it.

**Legal:** our sources say nothing on VPN use itself; the regulator said it would monitor internet calls.

### Qatar (QA)

- **Oct 2017**: Skype blocked, and WhatsApp, Viber, Duo and FaceTime calls unreachable
  ([Private Internet Access, a VPN vendor](https://www.privateinternetaccess.com/blog/skype-officially-blocked-qatar-whatsapp-viber-duo-facetime-also-inaccessible/));
  residents report calls failing on and off since ([Gulf Times](https://www.gulf-times.com/story/562254/qatar-residents-face-problems-using-voip-calls)).

**Dunvex there:** Reality stealing its own name; Qatar's sites open directly.

**Legal:** no official statement explains the block; our sources say nothing on VPN use.

### Oman (OM)

- **Dec 2024**: WhatsApp calls reported working without a VPN
  ([ARY News](https://arynews.tv/whatsapp-users-in-oman-can-now-make-calls-without-vpn)), with no official change to the
  rules ([Gulf Business, 2025](https://gulfbusiness.com/en/2025/tech/rules-in-oman-tiktok-use-whatsapp-calls-explained/)).

**Dunvex there:** Reality stealing its own name; Oman's sites open directly.

**Legal:** the regulator has not announced a change to its VoIP rules; our sources say nothing on VPN use.

### Egypt (EG)

- **Since 2017**: hundreds of sites blocked, news and VPN providers' sites among them
  ([OONI](https://ooni.org/post/egypt-internet-censorship/),
  [Freedom House 2018](https://freedomhouse.org/country/egypt/freedom-net/2018)).
- **Late 2024 – May 2025**: the regulator announced it would lift the ban on internet calls; by the end of May 2025 it
  had not ([Freedom House 2025](https://freedomhouse.org/country/egypt/freedom-net/2025)).
- **Feb 2025**: the independent outlet Zawia3 was blocked ([ecoi.net](https://www.ecoi.net/en/document/2081791.html)).

**Dunvex there:** WireGuard and OpenVPN last; Reality stealing its own name. Egypt's sites open directly.

**Legal:** rated Not Free, 28/100 (Freedom House 2025); users are arrested over what they post online.

### Belarus (BY)

- **Sep 2024**: the information minister said more than 14,000 web resources were blocked
  ([Freedom House 2025](https://freedomhouse.org/country/belarus/freedom-net/2025)).
- **Jan 2025**: around the presidential election, YouTube, TikTok, Telegram and Discord were blocked and known VPN
  addresses and ports stopped working ([Zerkalo](https://news.zerkalo.io/life/89461.html)).
- **2020**: during the election protests the internet was cut; all traffic abroad passes the state operator's
  gateways ([OONI](https://ooni.org/post/2020-belarus-internet-outages-website-censorship/),
  [NATO StratCom COE](https://stratcomcoe.org/cuploads/pfiles/belarus_protests_web_nato_stratcom_coe.pdf)).

**Dunvex there:** Reality first, WireGuard and OpenVPN last; Reality stealing its own name and fresh addresses.
Belarus's sites (`.by`, `.бел`) open directly.

**Legal:** a resolution of 4 Sep 2025 sets out how sites are blocked during investigations
([Chambers](https://chambers.com/articles/caution-internet-resources-may-be-blocked)); Freedom House 2025 scores
Belarus 20/100.

### Vietnam (VN)

- **21 May 2025**: operators were ordered to block Telegram ([RFA, 23 May 2025](https://rfa.org/english/vietnam/2025/05/23/vietnam-telegram-ban/));
  OONI saw it blocked from 25 May to 10 Jul 2025, unevenly: the web version stayed open on some networks
  ([OONI](https://explorer.ooni.org/findings/382823169800)).

**Dunvex there:** Reality stealing its own name; Vietnam's sites open directly.

**Legal:** Freedom House reports growing penalties for users and journalists
([Freedom House 2025](https://freedomhouse.org/country/vietnam/freedom-net/2025)).

### Uzbekistan (UZ)

- **Jul 2022**: Karakalpakstan's internet was cut during the protests
  ([Access Now](https://www.accessnow.org/uzbekistan-information-vacuum-keepiton/),
  [HRW, 7 Nov 2022](https://www.hrw.org/news/2022/11/07/uzbekistan-police-abuses-autonomous-region-protests)).
- **Jun 2024 – May 2025**: rated Not Free, 29/100; 1,389 online items banned as extremist, the websites among them
  blocked ([Freedom House 2025](https://freedomhouse.org/country/uzbekistan/freedom-net/2025)).

**Dunvex there:** Reality stealing its own name; Uzbekistan's sites open directly.

**Legal:** Freedom House documents site blocking and surveillance; our sources say nothing on VPN use itself.

### Kazakhstan (KZ)

- **2019**: operators intercepted HTTPS with a state root certificate users were told to install
  ([Censored Planet via APNIC](https://blog.apnic.net/2021/02/15/an-analysis-of-a-large-scale-https-interception/)).
- **5–10 Jan 2022**: the internet was shut down nationwide during unrest
  ([Cloudflare](https://blog.cloudflare.com/internet-shut-down-in-kazakhstan-amid-unrest/)).
- **Jun 2023 – Jun 2024**: TLS interception certificates on at least 19 networks; at least 73 circumvention sites and
  17 news sites blocked ([OONI, 19 Sep 2024](https://ooni.org/post/2024-kazakhstan-report/)).

**Dunvex there:** Reality stealing its own name; Reality checks its server's own key, so an interception certificate
cannot stand in for it. Kazakhstan's sites (`.kz`, `.қаз`) open directly.

**Legal:** rated Partly Free (Freedom House 2025). Never ask users to install a state root certificate: on a device
that trusts one, configs that rely on the device's certificates can be read.

### Venezuela (VE)

- **8 Aug 2024 on**: X and Signal blocked; **Jan 2025**: 21 VPN providers' sites, Tor's site and 32 public DNS
  resolvers blocked, mostly by the state operator CANTV; most VPNs still worked
  ([VE sin Filtro](https://vesinfiltro.org/noticias/2025-censorship-report/)).
- **2026**: X is still blocked on the major ISPs, CANTV among them, and Signal, YouTube, TikTok and Telegram are
  restricted on and off ([TechRadar](https://www.techradar.com/vpn/vpn-privacy-security/no-meaningful-changes-venezuelans-still-need-a-vpn-to-access-x),
  [La Patilla, 4 Mar 2026](https://lapatilla.com/2026/03/04/la-arquitectura-del-silencio-digital-en-venezuela/)).

**Dunvex there:** Reality stealing its own name; Venezuela's sites open directly. Apps' DoH matters here (public DNS
resolvers are blocked).

**Legal:** our sources report no prosecutions for VPN use ([Freedom House 2025](https://freedomhouse.org/country/venezuela/freedom-net/2025)).

### Cuba (CU)

- One state operator, ETECSA, blocks independent news sites ([OONI, 2017](https://ooni.org/post/cuba-internet-censorship-2017));
  disruptions follow protests; data got scarcer and dearer from **30 May 2025**
  ([Freedom House 2025](https://freedomhouse.org/country/cuba/freedom-net/2025)).

**Dunvex there:** Reality stealing its own name; Cuba's sites open directly.

**Legal:** rated Not Free; internet users have been imprisoned over what they posted (Freedom House 2025).

### Ethiopia (ET)

- **3 Aug 2023 – Jul 2024**: the internet was cut in most of the Amhara region
  ([Internet Society Pulse](https://pulse.internetsociety.org/en/shutdowns/internet-suspended-in-amhara-ethiopia-3-august-2023/),
  [Access Now](https://www.accessnow.org/keepiton-in-conflict-the-human-impact-of-internet-shutdowns-in-amhara-region-ethiopia/)).
- **Feb–Jun 2023**: Facebook, TikTok and Telegram blocked ([Access Now](https://www.accessnow.org/press-release/shutdowns-ethiopian-government/)).
- **2024–2025**: localized shutdowns in Oromia, and YouTube restricted during a broadcast in June 2025
  ([ecoi.net](https://www.ecoi.net/de/dokument/2133557.html)).

**Dunvex there:** Reality stealing its own name; a relay inside the country for the regional cuts. Ethiopia's sites
open directly.

**Legal:** at least 26 shutdowns since 2016 ([Access Now](https://www.accessnow.org/press-release/amhara-internet-shutdown/));
our sources say nothing on VPN use itself.

## Adding or changing a profile

1. Edit the profile in `internal/regions/regions.go`: its code, names, `Updated` (the newest finding; the 1st when a
   source gives only the month), what the censor was seen doing, the presets to put first and last (preset IDs or
   `group:<group>`), the CDN rating, camouflage advice, whitelist names, the country's geosite lists, domains and
   geoip code, DNS-over-HTTPS resolvers when the usual ones fail there, four sites inside and four abroad for relays to
   try, its domain, whether sites there need a licence, and a note and a legal note in English and Persian. Its name
   in the panel's other languages goes in `internal/regions/names.go` (`TestNames` fails without one).
2. Add or update its section here, every finding with its date and a link to its source.
3. Run `go test ./internal/regions/ ./internal/server/`: the tests refuse unknown presets, techniques and camouflage,
   a preset both first and last, bad sites or resolvers, a whitelist country without the relay advice, and a foreign
   site in China that is blocked there or served from inside it.
4. Rewrite the Dunvex app's copy of the profiles, `internal/regions/regions.json`, with
   `DUNVEX_WRITE_REGIONS=1 go test ./internal/regions -run TestAppFile` (the tests fail until you do), and give the
   app the new file.

A geosite list missing from the server's `geosite.dat` is skipped (a missing list would stop Xray), so a profile may
name lists the server does not have yet.

## Sources and licences

- The country of a user's or relay's address: DB-IP's IP to Country Lite, CC BY 4.0, looked up on the panel's own
  server (see [NOTICE](../NOTICE)).
- OONI's measurements, when turned on: CC BY-NC-SA 4.0 ([ooni.org](https://ooni.org)).
- The findings above: each source's own terms; this page links them and quotes no more than a few words.

---

# پروفایل کشورها

Dunvex برای کاربرانِ هر کشوری است که اینترنت را فیلتر یا قطع می‌کند. هر کدام از این کشورها یک **پروفایل** دارد
(`internal/regions`): چطور فیلتر می‌کند و پنل برای کاربران و رله‌های آن‌جا چه می‌کند. ایران یکی از آن‌هاست و گزارش
کاملش در [IRAN-2026.md](IRAN-2026.md) است.

پژوهش آذر ۱۴۰۵ از منابع عمومی: پروژه‌های اندازه‌گیری (OONI، GFW Report، Censored Planet، net4people)، گروه‌های
حقوق بشری (فریدم هاوس، دیدبان حقوق بشر، اکسس ناو)، بیانیه‌های رگولاتورها و رسانه‌ها. هر یافته تاریخ و منبع دارد.
بیشترشان اندازه‌گیری از چند نقطه یا گزارش یک لحظه‌اند: نشانه‌اند نه قانون، و پیش از تکیه بر هر کدام تاریخش را
ببینید. **نکته‌های حقوقی برای آگاهی است، نه مشاورهٔ حقوقی.**

پروفایل‌ها: ایران، چین، روسیه، ترکمنستان، میانمار، پاکستان، ترکیه، امارات، عربستان سعودی، قطر، عمان، مصر، بلاروس،
ویتنام، ازبکستان، قزاقستان، ونزوئلا، کوبا و اتیوپی.

## پروفایل چه چیزهایی را عوض می‌کند

| بخش | پیرو | چه می‌شود |
| --- | --- | --- |
| ترتیب کانفیگ‌ها | کشور کاربر | کانفیگ‌هایی که این هفته برای کاربرانِ همان اپراتور ترافیک رسانده‌اند هنوز اول می‌آیند و کم‌جان‌ها آخر. در میانهٔ فهرست، پریست‌هایی که پروفایل ترجیح می‌دهد اول و آن‌هایی که می‌گوید آن‌جا شناسایی می‌شوند آخر می‌روند. وقتی پنل به بیش از یک کشور سرویس می‌دهد، آن‌هایی که از رلهٔ کشوری دیگر می‌گذرند بعد از بقیهٔ آن‌ها می‌آیند. چیزی پنهان نمی‌شود. خاموش‌کردن: تنظیمات › اشتراک › *ترتیب اشتراک بر اساس اپراتور کاربر*. |
| سایت‌هایی که مستقیم باز می‌شوند | کشور کاربر | وقتی *سایت‌های کشور هر کاربر روی دستگاه خودش مستقیم باز شوند* (مسیریابی) روشن است، اشتراک sing-box، Clash و Xray سایت‌ها و نشانی‌های خودِ آن کشور را مستقیم از دستگاه و بیرون از VPN می‌فرستد و سرویس‌دهنده اینترنت آن‌ها را می‌بیند. sing-box و Xray نشانی این سایت‌ها را از DNS خود دستگاه می‌پرسند و Clash از 1.1.1.1 و 8.8.8.8 روی HTTPS، در چین از AliDNS و DNSPod ([ROUTING.md](ROUTING.md#who-finds-a-sites-address-on-the-device)). |
| مسیریابی سرور | کشورهای سرویس‌گرفته | مسیریابی › *سایت‌های داخلی کشورها* (مستقیم، مسدود یا WARP) سایت‌های خودِ همهٔ کشورهایی را که پنل سرویس می‌دهد در بر می‌گیرد. |
| کانفیگ‌های اضطراری | کشور کاربر | کانفیگ‌های 🆘 اشتراک مال رله‌های کشور خود کاربرند. |
| بستهٔ اضطراری | کشور کاربر | نام کشور و دامنه‌اش را می‌برد و نکته‌های خودش را دارد: قطعی‌های گذشته، لیست سفید، قطع اینترنت همراه، CDN ضعیف، QUIC بسته. |
| بررسی‌های رله | کشور رله | «از *کشور* دیده‌شده»؛ پایش شبکهٔ رله سایت‌های داخلی همان کشور را با سایت‌های خارجی می‌سنجد تا روز عادی را از فیلتر، لیست سفید یا قطعی جدا کند. |
| ساعت سرور | کشور سرور | وقتی سایت‌های زمانِ خارج جواب ندهند (در قطعی)، سرور ساعتش را از روی سایت‌های خود کشورش نگه می‌دارد ([CLOCK.md](CLOCK.md)). |
| دامنهٔ اضطراری رله | کشور رله | نامی روی دامنهٔ خود کشور (`relay.example.ir`، `relay.example.cn`…). در چین ثبت ICP لازم دارد. |
| رله‌های زنجیره‌ای | کشور رله‌ها | دو رله‌ای که به هم زنجیر می‌شوند باید در یک کشور باشند. |
| نمای مالک | | تنظیمات › کشورها: سانسورگرِ هر کشور چه می‌کند، امتیاز CDN، استتاری که جواب می‌دهد، نکتهٔ حقوقی و شمار کاربران و رله‌های هر کشور. |

## کشور کاربر، کشور رله

کاربر به این ترتیب در کشوری حساب می‌شود:

۱. کشوری که مالک برای خود کاربر تعیین کرده (کاربران › کاربر › *کشور کاربر*)؛
۲. کشوری که برای یکی از برچسب‌های کاربر تعیین شده (تنظیمات › کشورها › *کشور هر برچسب*)؛
۳. کشورِ سرویس‌گرفته‌ای که اشتراک همین حالا از آن گرفته می‌شود، از داده‌های آفلاین شبکهٔ خود پنل (DB-IP Lite)؛
   نشانی‌های خود پنل، نشانی‌های خصوصی و نشانی‌های کلادفلر حساب نمی‌شوند و اگر درخواست نشانی نداشته باشد، تازه‌ترین
   نشانی دستگاه کاربر جایش را می‌گیرد؛
۴. کشورِ سرویس‌گرفته‌ای که اشتراک آخرین بار از آن گرفته شده (نگه داشته می‌شود تا گرفتنِ اشتراک از راه خود VPN هم بداند)؛
۵. کشور پیش‌فرض پنل.

رله در کشوری است که مالک برایش تعیین کرده (سرورها › رله › *کشور رله*)، وگرنه کشورِ نشانی‌اش اگر پنل آن کشور را سرویس
بدهد، وگرنه کشور پیش‌فرض. نشانی‌ای که در کشوری بیرون از فهرست سرویس قرار بگیرد به احتمال زیاد اشتباه جانمایی شده،
نه رله‌ای برای هیچ‌کس؛ پس به پیش‌فرض برمی‌گردد.

**تنظیمات › کشورها** کشورهای سرویس‌گرفته و پیش‌فرض را تعیین می‌کند. پنلی که هرگز بازش نکند فقط ایران را سرویس می‌دهد
و پیش‌فرضش ایران است و درست مثل قبل رفتار می‌کند. جست‌وجوی کشور روی سرور خود پنل انجام می‌شود و هیچ نشانی‌ای از آن
بیرون نمی‌رود. این زبانه کاربرانی را هم که این هفته در کشورهای دارای پروفایل ولی بیرون از فهرست دیده شده‌اند
می‌شمارد تا مالک بداند کی کشوری را اضافه کند.

## داده‌های عمومی OONI (پیش‌فرض خاموش)

کاربران OONI Probe در بیشتر این کشورها آزمون می‌گیرند. با روشن کردن *استفاده از داده‌های OONI* (تنظیمات › کشورها)،
پنل حداکثر هر شش ساعت یک بار از API تجمیعی OONI (`api.ooni.io`) می‌پرسد نام‌ها و نشانی‌هایی که کانفیگ‌هایش به کار
می‌برند در دو هفتهٔ گذشته در هر کشور سرویس‌گرفته چه وضعی داشته‌اند و کنار بررسی‌های رله‌های خودش نشان می‌دهد «*x*
از *n* اندازه‌گیری نشانهٔ فیلتر دارد». فقط همان نام‌ها و نشانی‌ها فرستاده می‌شود و نه چیز دیگری. داده‌های OONI با
مجوز [CC BY-NC-SA 4.0](https://ooni.org/data/) است: غیرتجاری و با ذکر OONI. پنلی که دسترسی می‌فروشد اول از OONI
اجازه بگیرد.

## چه چیزی کجا جواب می‌دهد

«اول» و «آخر» کاری است که ترتیب کانفیگ‌ها با پریست‌های نام‌برده در پروفایل می‌کند (Reality یعنی VLESS Reality با
Vision، XHTTP یا ترابری همه‌کاره). «CDN» امتیاز کانفیگ‌هایی است که از CDN کلادفلر می‌گذرند. کلیدهای استتار:
**self** یعنی Reality که نامِ خودِ سرور را «می‌دزدد» ([IRAN-2026.md](IRAN-2026.md))، **ech** یعنی CDN با ECH روشن،
**whitelist** یعنی نام‌های لیست سفید کشور از راه رله‌ای در خود کشور، **fragment** یعنی تکه‌کردن TLS، **port-hop** یعنی
پرش پورت Hysteria2، **rotate** یعنی رفتن به نشانی تازه پیش از سوختن نشانی قبلی، **relay** یعنی رله‌ای در خود کشور.

| کشور | اول | آخر | CDN | استتار | قطعی‌های دیده‌شده | تازه‌ترین یافته |
| --- | --- | --- | --- | --- | --- | --- |
| ایران | (دادهٔ اپراتورها) | WireGuard، OpenVPN | خوب، با ECH | self، ech، rotate، port-hop، relay، fragment | سراسری، لیست سفید، همراه | ۹ مهر ۱۴۰۵ |
| چین | Reality، Hysteria2، AnyTLS، NaiveProxy، Trojan | WireGuard، OpenVPN، Shadowsocks، VMess (WS، mKCP)، SOCKS، HTTP | متوسط | self، port-hop، fragment | — | ۲۹ مرداد ۱۴۰۴ |
| روسیه | Reality، AmneziaWG، Trojan-Reality | WireGuard، OpenVPN، CDN | ضعیف | relay، whitelist، self، rotate | همراه، لیست سفید | ۱۸ فروردین ۱۴۰۵ |
| ترکمنستان | Reality | WireGuard، OpenVPN، CDN | ضعیف | self، rotate، relay | سراسری | ۱۰ مرداد ۱۴۰۴ |
| میانمار | Reality، Hysteria2 | WireGuard، OpenVPN | خوب | self، relay | منطقه‌ای، همراه | ۸ مرداد ۱۴۰۴ |
| پاکستان | Reality، Hysteria2 | WireGuard، OpenVPN | خوب | self، fragment | همراه | ۲۲ آبان ۱۴۰۴ |
| ترکیه | — | — | خوب | self، ech | کندسازی | ۱۷ شهریور ۱۴۰۴ |
| امارات | — | WireGuard، OpenVPN | خوب | self | — | ۱۰ آذر ۱۴۰۴ |
| عربستان سعودی | — | — | خوب | self | — | ۲۹ شهریور ۱۳۹۶ |
| قطر | — | — | خوب | self | — | ۹ مهر ۱۳۹۶ |
| عمان | — | — | خوب | self | — | ۱۱ آذر ۱۴۰۳ |
| مصر | — | WireGuard، OpenVPN | خوب | self | — | ۱۳ بهمن ۱۴۰۳ |
| بلاروس | Reality | WireGuard، OpenVPN | خوب | self، rotate | سراسری | ۱۳ شهریور ۱۴۰۴ |
| ویتنام | — | — | خوب | self | — | ۱۹ تیر ۱۴۰۴ |
| ازبکستان | — | — | خوب | self | منطقه‌ای، همراه | ۱۰ خرداد ۱۴۰۴ |
| قزاقستان | — | — | خوب | self | سراسری | ۱۲ خرداد ۱۴۰۳ |
| ونزوئلا | — | — | خوب | self | — | ۱۳ اسفند ۱۴۰۴ |
| کوبا | — | — | خوب | self | سراسری | ۹ خرداد ۱۴۰۴ |
| اتیوپی | — | — | خوب | self | منطقه‌ای، همراه | ۱۱ خرداد ۱۴۰۴ |

WireGuard و OpenVPN هر جا که وی‌پی‌ان را تعقیب می‌کنند آخر می‌روند: دست‌دادنشان ثابت است و شناسایی‌اش آسان (ایران،
روسیه و ترکمنستان در پایین). جایی که پروفایل چیزی نام نبرده، ترتیب خود پنل و دادهٔ اپراتورها تصمیم می‌گیرد. پایش
شبکهٔ رله چهار سایت داخل کشور و چهار سایت خارجی را که معمولاً از آن‌جا در دسترس‌اند به کار می‌برد (در چین: GitHub،
کلادفلر، Python و Debian، چون گوگل بسته است و مایکروسافت و اپل چین را از داخل خودش سرویس می‌دهند).

## کشورها

### ایران (IR)

- **۱۸ دی ۱۴۰۴**: اختلال‌های منطقه‌ای به قطع کامل و سپس به دسترسیِ محدود به لیست سفید رسید
  ([filter.watch، ۸ بهمن ۱۴۰۴](https://filter.watch/english/2026/01/28/network-monitoring-january-2026-from-regional-disuptions-to-total-blackout-and-whitelisted-access/)).
- **۵ و ۶ خرداد ۱۴۰۵**: دسترسی پس از ماه‌ها برگشت؛ NetBlocks اتصال را نزدیک ۸۶٪ حالت عادی و Kentik نزدیک ۴۰٪ سنجید
  ([AP در OPB، ۷ خرداد ۱۴۰۵](https://www.opb.org/article/2026/05/28/iranians-are-back-online-after-a-monthslong-shutdown/)).
- **از اردیبهشت ۱۴۰۵**: حالت لیست سفید، یعنی فهرست مجاز نشانی‌های مبدأ و ریست SNI روی آن؛ حدود ۰٫۰۷٪ نشانی‌های
  ایرانی به خارج می‌رسیدند ([net4people #630](https://github.com/net4people/bbs/issues/630)).
- **خرداد تا تیر ۱۴۰۵**: نشانی‌ای که Reality می‌برد بعد از حدود چهار روز یا ۵۰ گیگابایت بسته شد؛ WireGuard بعد از
  دست‌دادن سیاه‌چاله شد ولی AmneziaWG کار کرد؛ نام‌های بسته با 10.10.34.34 جواب گرفتند
  ([net4people #628](https://github.com/net4people/bbs/issues/628)).
- **مهر ۱۴۰۵**: روی برخی مسیرها فقط پینگ بیرون می‌رفت؛ CDN کلادفلر بی ECH درست بعد از دست‌دادن قطع می‌شد و با ECH
  ۴۴ تا ۴۸ مگابایت بر ثانیه می‌برد ([net4people #676](https://github.com/net4people/bbs/issues/676)).

**Dunvex آن‌جا:** WireGuard و OpenVPN آخر؛ CDN فقط با ECH خوب حساب می‌شود (پنل وقتی ECH خاموش است هشدار می‌دهد)؛
Reality که نام خودش را می‌دزدد، ECH، نشانی تازه پیش از ۵۰ گیگ، پرش پورت، رلهٔ ایران و پل
([BRIDGE.md](BRIDGE.md))، و تکه‌کردن TLS به‌عنوان یک گزینه. سایت‌های ایران (`category-ir`، `.ir`، `.ایران`،
نشانی‌های ایران) مستقیم باز می‌شوند. رله‌ها آپارات، دیجی‌کالا، شاپرک و ایرنا را با گوگل، مایکروسافت، اپل و
کلادفلر می‌سنجند. بقیه: [IRAN-2026.md](IRAN-2026.md).

**حقوقی:** مصوبهٔ شورای عالی فضای مجازی که بهمن ۱۴۰۲ منتشر شد استفاده از وی‌پی‌ان بی‌مجوز را ممنوع کرده؛ مجازاتی
تعیین نکرده و جرم بودن استفاده از آن محل بحث است
([filter.watch، ۱۴ اسفند ۱۴۰۲](https://filter.watch/english/2024/03/04/the-use-of-vpns-is-prohibited-but-not-criminalized/)).

### چین (CN)

- **از آبان ۱۴۰۰**: دیوار آتشین ترافیک کاملاً رمزشده (Shadowsocks، VMess، obfs4) را بی‌صدا و از روی تصادفی‌بودن
  بستهٔ اول می‌بندد ([Wu و همکاران، USENIX Security 2023](https://www.usenix.org/conference/usenixsecurity23/presentation/wu-mingshi)).
- **از فروردین ۱۴۰۳**: بسته‌های Initial پروتکل QUIC را رمزگشایی می‌کند و با نامِ درونشان می‌بندد
  ([Zohaib و همکاران، USENIX Security 2025](https://www.usenix.org/conference/usenixsecurity25/presentation/zohaib)).
- **۲۹ مرداد ۱۴۰۴**: همهٔ اتصال‌ها به پورت ۴۴۳ حدود ۷۴ دقیقه ریست جعلی گرفتند
  ([GFW Report](https://gfw.report/blog/gfw_unconditional_rst_20250820/en)).
- **بی‌تاریخ**: یک بررسی بی‌صدا هر SNI را حل می‌کند و اتصالی را که نشانی‌اش جزو نشانی‌های آن نام نیست علامت می‌زند؛
  این Reality را که سایت دیگری را قرض می‌گیرد لو می‌دهد ([net4people #668](https://github.com/net4people/bbs/issues/668)).

**Dunvex آن‌جا:** اول Reality (Vision، XHTTP، همه‌کاره)، بعد Hysteria2، AnyTLS، NaiveProxy و Trojan؛ WireGuard،
OpenVPN، هر دو Shadowsocks، VMess روی WebSocket و mKCP، SOCKS و HTTP آخر. CDN متوسط است. Reality که نام خود سرور را
می‌دزدد از بررسی SNI با DNS رد می‌شود. سایت‌های چین (`cn`، `.cn`، `.中国`، `.中國`، نشانی‌های چین) مستقیم باز
می‌شوند. Clash نشانی آن‌ها را از AliDNS (`223.5.5.5`) و DNSPod (`1.12.12.12`) روی HTTPS می‌پرسد و با آی‌پی به این دو وصل
می‌شود تا چیزی از پیش حل نشود، و نشانی‌های چین را هم بی حل‌کردن مستقیم می‌فرستد؛ sing-box و Xray از DNS خود دستگاه
می‌پرسند. نام سایت‌های خارجی در هر سه از داخل VPN پرسیده می‌شود.

**کانفیگ‌های اضطراری:** سایتی که از خاک اصلی چین سرویس می‌گیرد ثبت ICP لازم دارد، پس دامنهٔ رله در آن‌جا هم
([مستندات کلادفلر](https://developers.cloudflare.com/china-network/concepts/icp/))؛ فرم رله این را می‌گوید.

**حقوقی:** بخشنامهٔ بهمن ۱۳۹۵ وزارت صنعت و فناوری اطلاعات ارائهٔ خدمات وی‌پی‌ان را مجوزدار کرد
([Global Voices، ۴ بهمن ۱۳۹۵](https://globalvoices.org/2017/01/23/china-officially-outlaws-unauthorised-vpns/)).
هدفش ارائه‌دهنده‌هاست ([The Diplomat، تیر ۱۳۹۶](https://thediplomat.com/2017/07/china-clarifies-reports-of-vpn-ban))،
ولی قواعد محلی مثل قواعد چونگ‌چینگ کاربری را که فیلتر را دور می‌زند به قطع اتصال، اخطار و جریمه می‌کشانند
([JSIS](https://jsis.washington.edu/news/chinas-new-cybersecurity-regulations-analyzing-ban-vpn-services/)،
[China Digital Times](https://chinadigitaltimes.net/2017/01/china-reinforces-great-firewall-new-vpn-rules/)).

### روسیه (RU)

- **از ۱۵ آبان ۱۴۰۳**: Encrypted ClientHello کلادفلر بسته است ([heise](https://heise.de/-10012537)،
  [net4people #393](https://github.com/net4people/bbs/issues/393)،
  [FOCI 2025](https://petsymposium.org/foci/2025/foci-2025-0016.pdf)).
- **۱۴۰۳ تا ۱۴۰۴**: جعبه‌های TSPU که هر اپراتوری باید داشته باشد WireGuard و OpenVPN را از روی دست‌دادنشان می‌بندند؛
  به گزارش‌ها AmneziaWG و Reality هنوز کار می‌کنند ([Amnezia](https://amnezia.org/en/blog/amnezia-vpn-no-connection-what-to-do)،
  [TechRadar](https://www.techradar.com/vpn/vpn-privacy-security/detect-block-evade-how-to-survive-russias-vpn-crackdown)).
- **از خرداد ۱۴۰۴**: اتصال به هاستینگ خارجی (Hetzner، DigitalOcean، OVH، کلادفلر) بعد از حدود ۱۶ کیلوبایت متوقف
  می‌شود ([کلادفلر](https://blog.cloudflare.com/russian-internet-users-are-unable-to-access-the-open-internet/)،
  [Mediazona، ۲۹ خرداد ۱۴۰۴](https://en.zona.media/article/2025/06/19/cloudflare)،
  [net4people #490](https://github.com/net4people/bbs/issues/490)).
- **از شهریور ۱۴۰۴**: در قطعی اینترنت همراه فقط فهرستی از سرویس‌های «مهم اجتماعی» باز می‌ماند، ۵۷ سایت در فهرست اول
  ([Meduza، ۱۶ مرداد ۱۴۰۴](https://meduza.io/en/news/2025/08/07/russia-prepares-white-list-of-essential-services-to-keep-online-during-mobile-internet-blackouts)،
  [Global Voices، ۱۵ مهر ۱۴۰۴](https://globalvoices.org/2025/10/07/inside-net-russia-is-dismantling-free-internet-connections/))؛
  حدود ۲۰۰۰ قطعی از این دست در ماه ([کارنگی، آذر ۱۴۰۴](https://carnegieendowment.org/russia-eurasia/politika/2025/12/russia-internet-restrictions?lang=ru)).
- **۱۸ فروردین ۱۴۰۵**: لیست سفید دست‌کم در ۷۴ منطقه؛ ۴۶۹ سرویس وی‌پی‌ان به شمارش روسکومنادزور بسته؛ تلگرام از حدود
  ۲۱ بهمن ۱۴۰۴ محدود و واتس‌اپ دو روز بعد بسته شد ([Mediazona](https://zona.media/article/2026/04/07/russian_internet_censorship_2026)).

**Dunvex آن‌جا:** Reality، AmneziaWG و Trojan روی Reality اول؛ WireGuard، OpenVPN و همهٔ کانفیگ‌های CDN آخر (ECH بسته
است و کلادفلر کند می‌شود). سرورهای خارجی می‌سوزند، پس پروفایل با رله‌ای در خود روسیه شروع می‌کند، نام‌های لیست سفید
از راه آن (`vk.com`، `ya.ru`، `www.gosuslugi.ru`)، Reality که نام خودش را می‌دزدد و نشانی تازه. سایت‌های روسیه
(`category-ru`، `.ru`، `.su`، `.рф`) مستقیم باز می‌شوند.

**حقوقی:** تبلیغ وی‌پی‌ان از ۱۱ اسفند ۱۴۰۲ ممنوع است
([RSF](https://rsf.org/en/kremlin-steps-online-censorship-order-silence-last-opposition-voices-ahead-presidential-election))؛
از ۱۰ شهریور ۱۴۰۴ جست‌وجوی محتوایی که «افراطی» شناخته شده جریمه دارد و استفاده از وی‌پی‌ان در جرایم عامل تشدید است
([Meduza، ۹ مرداد ۱۴۰۴](https://meduza.io/en/news/2025/07/31/putin-signs-law-penalizing-online-searches-for-content-deemed-extremist-by-russian-authorities)،
[دیدبان حقوق بشر، ۲ مرداد ۱۴۰۴](https://www.hrw.org/news/2025/07/24/russia-clamps-down-on-online-searches)).

### ترکمنستان (TM)

- **۱۴۰۲**: بیش از ۱۲۲ هزار دامنه از ۱۵٫۵ میلیون دامنهٔ آزموده بسته بود، بیشتر با DNS و SNI، به‌علاوهٔ بازه‌های کامل
  نشانی شرکت‌های هاستینگ و ابری ([Nourin و همکاران، WWW 2023](https://arxiv.org/pdf/2304.04835)،
  [Global Voices](https://globalvoices.org/2023/04/12/new-study-finds-internet-censorship-in-turkmenistan-reaches-over-122000-domains/)).
- **۱۴۰۳**: حدود سه میلیارد نشانی تیر ماه یکجا باز و تا آذر دوباره بسته شد؛ وی‌پی‌ان را تعقیب می‌کنند و در بازار
  سیاه می‌فروشند ([کلادفلر](https://blog.cloudflare.com/fresh-insights-from-old-data-corroborating-reports-of-turkmenistan-ip/)،
  [پروژهٔ Tor، مرداد ۱۴۰۴](https://blog.torproject.org/Corruption-Control-Turkmenistan-internet-censorship-business)).

**Dunvex آن‌جا:** Reality اول؛ WireGuard، OpenVPN و کانفیگ‌های CDN آخر (بازه‌های کامل CDN بسته‌اند). Reality که نام
خودش را می‌دزدد، نشانی تازه و رله‌ای در خود کشور. سایت‌های ترکمنستان مستقیم باز می‌شوند.

**حقوقی:** حکومت اینترنت خانه‌هایی را که زیاد وی‌پی‌ان به کار می‌برند قطع می‌کند تا کاربرانش تعهد بدهند دیگر به کار
نبرند، و گوشی‌ها را می‌گردد ([گزارش جهانی دیدبان حقوق بشر ۲۰۲۵](https://www.hrw.org/world-report/2025/country-chapters/turkmenistan)).

### میانمار (MM)

- **از اردیبهشت و خرداد ۱۴۰۳**: وی‌پی‌ان بسته است و بسیاری از ارائه‌دهنده‌ها یکجا از کار افتادند
  ([TechRadar](https://www.techradar.com/vpn/vpn-privacy-security/myanmar-enforces-new-cybersecurity-law-and-vpn-usage-is-the-main-target)،
  [Tom's Guide](https://www.tomsguide.com/computing/vpns/vpns-are-under-attack-in-myanmar-as-new-security-law-is-introduced)).
- **۱۴۰۳**: بیش از ۱۳۰ قطعی منطقه‌ای ([RFA، ۲۱ دی ۱۴۰۳](https://www.rfa.org/english/myanmar/2025/01/10/myanmar-internet-freedom/)).
- **۸ مرداد ۱۴۰۴**: قانون امنیت سایبری اجرایی شد (اعلامیهٔ ۱۱۳/۲۰۲۵)
  ([Tilleke & Gibbins](https://www.tilleke.com/insights/myanmar-cybersecurity-law-takes-effect/10/)).

**Dunvex آن‌جا:** Reality و Hysteria2 اول، WireGuard و OpenVPN آخر؛ Reality که نام خودش را می‌دزدد و رله‌ای در خود
کشور برای قطعی‌ها. سایت‌های میانمار مستقیم باز می‌شوند.

**حقوقی:** این قانون ارائهٔ وی‌پی‌ان بی‌مجوز را تا شش ماه زندان و جریمه مجازات می‌کند
([RFA، ۱۳ دی ۱۴۰۳](https://rfa.org/english/myanmar/2025/01/02/cybersecurity-law-vpn/))؛ گزارش‌ها دربارهٔ مسئولیت
کاربر یکی نیستند.

### پاکستان (PK)

- **۲۸ بهمن ۱۴۰۲ تا ۱۷ اردیبهشت ۱۴۰۴**: ایکس بسته بود، با تایم‌اوت TLS درست بعد از ClientHello
  ([OONI](https://explorer.ooni.org/findings/255040833200)،
  [ProPakistani، ۱۷ اردیبهشت ۱۴۰۴](https://propakistani.pk/2025/05/07/pta-confirms-x-is-no-longer-banned-in-pakistan/)).
- **۲۰ آبان ۱۴۰۳**: سازمان مخابرات پاکستان (PTA) بستن وی‌پی‌ان‌های ثبت‌نشده را با دیوار آتش خود آغاز کرد
  ([ProPakistani](https://propakistani.pk/2024/11/10/pta-starts-blocking-vpns-nationwide/)،
  [Dawn](https://www.dawn.com/news/1872149/pta-introduces-new-registration-portal-for-vpn-users)).
- **۴ آذر ۱۴۰۳**: اینترنت همراه پیش از یک تظاهرات بخشی قطع شد
  ([AP در ABC News](https://abcnews.go.com/International/wireStory/pakistan-partially-stops-mobile-internet-services-ahead-pro-116174326)).

**Dunvex آن‌جا:** Reality و Hysteria2 اول، WireGuard و OpenVPN آخر؛ Reality که نام خودش را می‌دزدد و تکه‌کردن TLS.
سایت‌های پاکستان مستقیم باز می‌شوند.

**حقوقی:** وی‌پی‌ان باید نزد PTA ثبت شود و PTA به ارائه‌دهنده‌ها مجوز می‌دهد؛ اولین مجوزها آبان ۱۴۰۴ اعلام شد
([TechRadar](https://techradar.com/vpn/vpn-privacy-security/pakistans-quest-to-regulate-vpn-usage-is-still-up-and-running)).

### ترکیه (TR)

- **۲۹ و ۳۰ اسفند ۱۴۰۳**: ایکس، فیس‌بوک، اینستاگرام، واتس‌اپ، یوتیوب و تیک‌تاک پس از بازداشت شهردار استانبول حدود ۴۲
  ساعت کند شدند و نسخهٔ وب تلگرام بسته شد؛ همین کندسازی **۱۷ شهریور ۱۴۰۴** هم دیده شد
  ([OONI](https://ooni.org/post/2025-turkiye-throttling-social-media/)،
  [دیدبان حقوق بشر، ۱۸ اردیبهشت ۱۴۰۴](https://www.hrw.org/news/2025/05/08/social-media-companies-should-resist-turkish-state-censorship)).
- **۱۴۰۴**: دسترسی به ۲۷ ارائه‌دهندهٔ وی‌پی‌ان محدود است ([Tom's Guide](https://www.tomsguide.com/computing/vpns/turkey-sees-huge-vpn-usage-spike-amid-reports-of-social-media-crackdown)).

**Dunvex آن‌جا:** کندسازی سکوهای مشخص را می‌زند، نه خود وی‌پی‌ان را؛ پروفایل پریستی نام نمی‌برد. Reality که نام خودش
را می‌دزدد و CDN با ECH. سایت‌های ترکیه (`.tr`) مستقیم باز می‌شوند؛ دامنهٔ اضطراری رله زیر `.com.tr` می‌رود.

**حقوقی:** جز آن ۲۷ ارائه‌دهنده، قانون اجازهٔ کند کردن پهنای باند سکوها را می‌دهد
([TechRadar](https://www.techradar.com/vpn/vpn-privacy-security/turkey-wants-to-make-it-easier-for-authorities-to-block-social-media-and-messaging-apps)).

### امارات (AE)

- تماس واتس‌اپ، فیس‌تایم و دیگر تماس‌های اینترنتی بسته است و فقط اپراتورهای مجاز و اپ‌های تأییدشده می‌توانند ارائه‌اش
  کنند ([Gulf News](https://gulfnews.com/living-in-uae/telephone-internet/is-voip-internet-call-legal-in-the-uae-all-you-need-to-know-1.1574420761289)؛
  [Cloudwards، فروشندهٔ وی‌پی‌ان، ۱۴۰۴](https://www.cloudwards.net/whatsapp-ban-in-dubai/)).

**Dunvex آن‌جا:** WireGuard و OpenVPN آخر؛ Reality که نام خودش را می‌دزدد. سایت‌های امارات مستقیم باز می‌شوند.

**حقوقی:** استفاده از وی‌پی‌ان برای رسیدن به سرویس‌های بسته ممکن است طبق قانون جرایم سایبری جرم باشد؛ جریمه‌های ۵۰۰
هزار درهم و بیشتر را فروشندگان وی‌پی‌ان گزارش کرده‌اند و تأیید نشده است.

### عربستان سعودی (SA)

- **۲۹ شهریور ۱۳۹۶**: تماس‌های اینترنتیِ مطابق قواعد رگولاتور باز شد و پایش می‌شود
  ([Arab News](https://www.arabnews.com/node/1164956))؛ تماس واتس‌اپ و وایبر اول بسته ماند
  ([Global Voices، ۳۱ شهریور ۱۳۹۶](https://globalvoices.org/2017/09/22/saudi-arabia-eases-restrictions-on-messaging-apps-but-whatsapp-and-viber-are-still-blocked/)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ سایت‌های عربستان مستقیم باز می‌شوند. تازه‌ترین یافته قدیمی است:
پیش از تکیه بررسی کنید.

**حقوقی:** منابع ما دربارهٔ خودِ استفاده از وی‌پی‌ان چیزی نمی‌گویند؛ رگولاتور گفته تماس‌های اینترنتی را پایش می‌کند.

### قطر (QA)

- **مهر ۱۳۹۶**: اسکایپ بسته شد و تماس واتس‌اپ، وایبر، Duo و فیس‌تایم در دسترس نبود
  ([Private Internet Access، فروشندهٔ وی‌پی‌ان](https://www.privateinternetaccess.com/blog/skype-officially-blocked-qatar-whatsapp-viber-duo-facetime-also-inaccessible/))؛
  ساکنان از آن پس از قطع‌ووصل تماس‌ها گزارش داده‌اند ([Gulf Times](https://www.gulf-times.com/story/562254/qatar-residents-face-problems-using-voip-calls)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ سایت‌های قطر مستقیم باز می‌شوند.

**حقوقی:** هیچ بیانیهٔ رسمی بستن تماس‌ها را توضیح نداده؛ منابع ما دربارهٔ وی‌پی‌ان چیزی نمی‌گویند.

### عمان (OM)

- **آذر ۱۴۰۳**: گزارش شد تماس واتس‌اپ بی وی‌پی‌ان کار می‌کند
  ([ARY News](https://arynews.tv/whatsapp-users-in-oman-can-now-make-calls-without-vpn))، بی هیچ تغییر رسمی در قواعد
  ([Gulf Business، ۱۴۰۴](https://gulfbusiness.com/en/2025/tech/rules-in-oman-tiktok-use-whatsapp-calls-explained/)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ سایت‌های عمان مستقیم باز می‌شوند.

**حقوقی:** رگولاتور تغییری در قواعد تماس اینترنتی اعلام نکرده؛ منابع ما دربارهٔ وی‌پی‌ان چیزی نمی‌گویند.

### مصر (EG)

- **از ۱۳۹۶**: صدها سایت بسته است، از جمله سایت‌های خبری و سایت ارائه‌دهنده‌های وی‌پی‌ان
  ([OONI](https://ooni.org/post/egypt-internet-censorship/)،
  [فریدم هاوس ۲۰۱۸](https://freedomhouse.org/country/egypt/freedom-net/2018)).
- **پاییز ۱۴۰۳ تا خرداد ۱۴۰۴**: رگولاتور اعلام کرد ممنوعیت تماس اینترنتی را برمی‌دارد؛ تا ۱۰ خرداد ۱۴۰۴، پایان دورهٔ
  گزارش، برنداشته بود ([فریدم هاوس ۲۰۲۵](https://freedomhouse.org/country/egypt/freedom-net/2025)).
- **بهمن ۱۴۰۳**: رسانهٔ مستقل Zawia3 بسته شد ([ecoi.net](https://www.ecoi.net/en/document/2081791.html)).

**Dunvex آن‌جا:** WireGuard و OpenVPN آخر؛ Reality که نام خودش را می‌دزدد. سایت‌های مصر مستقیم باز می‌شوند.

**حقوقی:** «نه‌آزاد»، ۲۸ از ۱۰۰ (فریدم هاوس ۲۰۲۵)؛ کاربران برای نوشته‌های آنلاینشان بازداشت می‌شوند.

### بلاروس (BY)

- **شهریور ۱۴۰۳**: وزیر اطلاع‌رسانی گفت بیش از ۱۴ هزار منبع وب بسته است
  ([فریدم هاوس ۲۰۲۵](https://freedomhouse.org/country/belarus/freedom-net/2025)).
- **بهمن ۱۴۰۳**: دور انتخابات ریاست‌جمهوری یوتیوب، تیک‌تاک، تلگرام و دیسکورد بسته شد و نشانی‌ها و پورت‌های
  وی‌پی‌ان‌های شناخته‌شده از کار افتاد ([Zerkalo](https://news.zerkalo.io/life/89461.html)).
- **۱۳۹۹**: در اعتراض‌های انتخاباتی اینترنت قطع شد؛ همهٔ ترافیک خارج از دروازه‌های اپراتور دولتی می‌گذرد
  ([OONI](https://ooni.org/post/2020-belarus-internet-outages-website-censorship/)،
  [NATO StratCom COE](https://stratcomcoe.org/cuploads/pfiles/belarus_protests_web_nato_stratcom_coe.pdf)).

**Dunvex آن‌جا:** Reality اول، WireGuard و OpenVPN آخر؛ Reality که نام خودش را می‌دزدد و نشانی تازه. سایت‌های
بلاروس (`.by`، `.бел`) مستقیم باز می‌شوند.

**حقوقی:** مصوبهٔ ۱۳ شهریور ۱۴۰۴ روال بستن سایت‌ها در جریان تحقیقات را تعیین کرده
([Chambers](https://chambers.com/articles/caution-internet-resources-may-be-blocked))؛ امتیاز بلاروس در فریدم هاوس
۲۰۲۵: ۲۰ از ۱۰۰.

### ویتنام (VN)

- **۳۱ اردیبهشت ۱۴۰۴**: به اپراتورها دستور بستن تلگرام داده شد ([RFA، ۲ خرداد ۱۴۰۴](https://rfa.org/english/vietnam/2025/05/23/vietnam-telegram-ban/))؛
  OONI آن را از ۴ خرداد تا ۱۹ تیر ۱۴۰۴ بسته دید، نامنظم: نسخهٔ وبش روی برخی شبکه‌ها باز ماند
  ([OONI](https://explorer.ooni.org/findings/382823169800)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ سایت‌های ویتنام مستقیم باز می‌شوند.

**حقوقی:** فریدم هاوس از مجازات‌های فزاینده برای کاربران و روزنامه‌نگاران خبر می‌دهد
([فریدم هاوس ۲۰۲۵](https://freedomhouse.org/country/vietnam/freedom-net/2025)).

### ازبکستان (UZ)

- **تیر ۱۴۰۱**: اینترنت قره‌قالپاقستان در اعتراض‌ها قطع شد
  ([اکسس ناو](https://www.accessnow.org/uzbekistan-information-vacuum-keepiton/)،
  [دیدبان حقوق بشر، ۱۶ آبان ۱۴۰۱](https://www.hrw.org/news/2022/11/07/uzbekistan-police-abuses-autonomous-region-protests)).
- **خرداد ۱۴۰۳ تا خرداد ۱۴۰۴**: «نه‌آزاد»، ۲۹ از ۱۰۰؛ ۱۳۸۹ مورد آنلاین «افراطی» ممنوع شده و سایت‌هایشان بسته است
  ([فریدم هاوس ۲۰۲۵](https://freedomhouse.org/country/uzbekistan/freedom-net/2025)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ سایت‌های ازبکستان مستقیم باز می‌شوند.

**حقوقی:** فریدم هاوس از بستن سایت‌ها و نظارت می‌گوید؛ منابع ما دربارهٔ خودِ استفاده از وی‌پی‌ان چیزی نمی‌گویند.

### قزاقستان (KZ)

- **۱۳۹۸**: اپراتورها HTTPS را با گواهی ریشهٔ دولتی‌ای که از کاربران خواسته شد نصب کنند شنود کردند
  ([Censored Planet در APNIC](https://blog.apnic.net/2021/02/15/an-analysis-of-a-large-scale-https-interception/)).
- **۱۵ تا ۲۰ دی ۱۴۰۰**: اینترنت در ناآرامی‌ها سراسری قطع شد
  ([کلادفلر](https://blog.cloudflare.com/internet-shut-down-in-kazakhstan-amid-unrest/)).
- **خرداد ۱۴۰۲ تا خرداد ۱۴۰۳**: گواهی‌های شنود TLS روی دست‌کم ۱۹ شبکه؛ دست‌کم ۷۳ سایت دورزدن فیلتر و ۱۷ سایت خبری
  بسته ([OONI، ۲۹ شهریور ۱۴۰۳](https://ooni.org/post/2024-kazakhstan-report/)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ Reality کلید خود سرور را می‌سنجد، پس گواهی شنود نمی‌تواند جایش
بنشیند. سایت‌های قزاقستان (`.kz`، `.қаз`) مستقیم باز می‌شوند.

**حقوقی:** «نیمه‌آزاد» (فریدم هاوس ۲۰۲۵). هرگز از کاربران نخواهید گواهی ریشهٔ دولتی نصب کنند: روی دستگاهی که به آن
اعتماد کند، کانفیگ‌هایی که به گواهی‌های دستگاه تکیه دارند خوانده می‌شوند.

### ونزوئلا (VE)

- **از ۱۸ مرداد ۱۴۰۳**: ایکس و سیگنال بسته‌اند؛ **دی ۱۴۰۳**: ۲۱ سایت ارائه‌دهندهٔ وی‌پی‌ان، سایت Tor و ۳۲ سرور DNS
  عمومی بسته شد، بیشتر از سوی اپراتور دولتی CANTV؛ بیشتر وی‌پی‌ان‌ها کار می‌کردند
  ([VE sin Filtro](https://vesinfiltro.org/noticias/2025-censorship-report/)).
- **۱۴۰۴**: ایکس هنوز روی اپراتورهای بزرگ، از جمله CANTV، بسته است و سیگنال، یوتیوب، تیک‌تاک و تلگرام گاه‌وبی‌گاه
  محدود می‌شوند ([TechRadar](https://www.techradar.com/vpn/vpn-privacy-security/no-meaningful-changes-venezuelans-still-need-a-vpn-to-access-x)،
  [La Patilla، ۱۳ اسفند ۱۴۰۴](https://lapatilla.com/2026/03/04/la-arquitectura-del-silencio-digital-en-venezuela/)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ سایت‌های ونزوئلا مستقیم باز می‌شوند. DoH برنامه‌ها این‌جا مهم است
(سرورهای DNS عمومی بسته‌اند).

**حقوقی:** منابع ما از پیگرد برای استفاده از وی‌پی‌ان خبری نمی‌دهند ([فریدم هاوس ۲۰۲۵](https://freedomhouse.org/country/venezuela/freedom-net/2025)).

### کوبا (CU)

- یک اپراتور دولتی، ETECSA، سایت‌های خبری مستقل را می‌بندد ([OONI، ۱۳۹۶](https://ooni.org/post/cuba-internet-censorship-2017))؛
  پس از اعتراض‌ها اختلال پیش می‌آید؛ از **۹ خرداد ۱۴۰۴** اینترنت کم‌حجم‌تر و گران‌تر شد
  ([فریدم هاوس ۲۰۲۵](https://freedomhouse.org/country/cuba/freedom-net/2025)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ سایت‌های کوبا مستقیم باز می‌شوند.

**حقوقی:** «نه‌آزاد»؛ کاربرانی برای نوشته‌هایشان زندانی شده‌اند (فریدم هاوس ۲۰۲۵).

### اتیوپی (ET)

- **۱۲ مرداد ۱۴۰۲ تا تیر ۱۴۰۳**: اینترنت در بیشتر منطقهٔ امهره قطع بود
  ([Internet Society Pulse](https://pulse.internetsociety.org/en/shutdowns/internet-suspended-in-amhara-ethiopia-3-august-2023/)،
  [اکسس ناو](https://www.accessnow.org/keepiton-in-conflict-the-human-impact-of-internet-shutdowns-in-amhara-region-ethiopia/)).
- **بهمن ۱۴۰۱ تا خرداد ۱۴۰۲**: فیس‌بوک، تیک‌تاک و تلگرام بسته بودند ([اکسس ناو](https://www.accessnow.org/press-release/shutdowns-ethiopian-government/)).
- **۱۴۰۳ تا ۱۴۰۴**: قطعی‌های محلی در اورومیه و محدودیت یوتیوب در یک پخش زنده در خرداد ۱۴۰۴
  ([ecoi.net](https://www.ecoi.net/de/dokument/2133557.html)).

**Dunvex آن‌جا:** Reality که نام خودش را می‌دزدد؛ رله‌ای در خود کشور برای قطعی‌های منطقه‌ای. سایت‌های اتیوپی مستقیم
باز می‌شوند.

**حقوقی:** دست‌کم ۲۶ قطعی از ۱۳۹۵ ([اکسس ناو](https://www.accessnow.org/press-release/amhara-internet-shutdown/))؛
منابع ما دربارهٔ خودِ استفاده از وی‌پی‌ان چیزی نمی‌گویند.

## افزودن یا تغییر یک پروفایل

۱. پروفایل را در `internal/regions/regions.go` ویرایش کنید: کد و نام‌ها، `Updated` (تازه‌ترین یافته؛ روز اول ماه وقتی
   منبع فقط ماه را می‌گوید)، کارهایی که از سانسورگر دیده شده، پریست‌هایی که اول و آخر می‌روند (شناسهٔ پریست یا
   `group:<group>`)، امتیاز CDN، توصیهٔ استتار، نام‌های لیست سفید، فهرست‌های geosite و دامنه‌ها و کد geoip کشور،
   حل‌کننده‌های DNS روی HTTPS وقتی حل‌کننده‌های معمول آن‌جا کار نمی‌کنند، چهار سایت داخلی و چهار سایت خارجی برای
   رله‌ها، دامنهٔ کشور، این‌که سایت‌های آن‌جا مجوز می‌خواهند یا نه، و یک یادداشت و یک نکتهٔ حقوقی به انگلیسی و فارسی.
   نام کشور در زبان‌های دیگر پنل در `internal/regions/names.go` می‌آید (بدون آن `TestNames` رد می‌شود).
۲. بخش آن را این‌جا اضافه یا به‌روز کنید، هر یافته با تاریخ و پیوند منبعش.
۳. `go test ./internal/regions/ ./internal/server/` را اجرا کنید: آزمون‌ها پریست، شیوهٔ فیلتر و استتار ناشناخته،
   پریستی که هم اول و هم آخر باشد، سایت یا حل‌کنندهٔ نادرست، کشور دارای لیست سفید بی توصیهٔ رلهٔ داخلی، و سایت
   خارجی‌ای در چین که آن‌جا بسته است یا از داخل خودش سرویس می‌گیرد را رد می‌کنند.
۴. نسخهٔ پروفایل‌ها در برنامهٔ Dunvex، یعنی `internal/regions/regions.json`، را با
   `DUNVEX_WRITE_REGIONS=1 go test ./internal/regions -run TestAppFile` از نو بنویسید (تا این کار را نکنید آزمون‌ها
   رد می‌شوند) و فایل تازه را به برنامه بدهید.

فهرست geosite‌ای که در `geosite.dat` سرور نباشد کنار گذاشته می‌شود (فهرست غایب Xray را از کار می‌اندازد)، پس
پروفایل می‌تواند فهرست‌هایی را نام ببرد که سرور هنوز ندارد.

## منابع و مجوزها

- کشورِ نشانیِ کاربر یا رله: IP to Country Lite از DB-IP، با مجوز CC BY 4.0، که روی سرور خود پنل جست‌وجو می‌شود
  ([NOTICE](../NOTICE) را ببینید).
- اندازه‌گیری‌های OONI، وقتی روشن باشد: CC BY-NC-SA 4.0 ([ooni.org](https://ooni.org)).
- یافته‌های بالا: شرایط هر منبع؛ این صفحه به آن‌ها پیوند می‌دهد و بیش از چند کلمه نقل نمی‌کند.
