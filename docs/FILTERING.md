# Filtering and safety (v1.40)

**Filtering & safety** in the panel (owner only, next to Routing) gathers everything that decides what users may
open: site lists and addresses blocked for everyone, a stricter set for children, the page users see when their plan
runs out, and the security engine that warns before dangerous sites open.

The rules run in Xray and sing-box, on this server and on every node (each node gets the same settings from the
panel). AmneziaWG (a network interface) and the Telegram proxy don't pass through them.

## Blocked for everyone

- **Site lists**: adult, ads, social networks, TikTok, games, crypto, VPNs and other proxies, the browsers' own
  encrypted DNS (which would skip the lists), torrent trackers. They come from the `geosite.dat` installed with Xray;
  without it the tiles are greyed out.
- **Domains**: one per line, subdomains included.
- **Addresses and networks**: IPs or CIDR ranges, at most 500.
- **The "not available" page**: instead of an error, a blocked web page shows a page with your panel's name and
  logo, in the browser's language (Persian or English).

The older "block ads" and "block adult sites" switches of Routing are the first two tiles now; an old setting keeps
working and moves into the tiles the next time the page saves.

### How the pages reach users

A VPN server can only show a page over plain HTTP: an HTTPS site expects its own certificate. So web traffic (port 80)
to a blocked site goes to a small page server on the server's loopback, and every other connection to it (HTTPS,
QUIC) is cut at once. A browser that tries HTTPS first and is cut falls back to HTTP and lands on the page; a link
that starts with `https://` shows the browser's own connection error instead.

## Kids' VPN

Users who carry the children's tag (`kids` by default; set it on the Users page, one by one or in bulk) get stricter
rules: the lists and domains chosen for children, on top of everything blocked for everyone. Their blocked web pages
show the same "not available" page.

Children get only the Xray and sing-box protocols that take rules per user (in the subscription and in the servers'
configs), so a child can't skip the rules on AmneziaWG, Mieru or OpenVPN (sing-box's OpenVPN server does not say
which user a connection belongs to, so it is left out like the others). Blocking the browsers' encrypted DNS and the other
VPNs is on by default for children for the same reason.

## Plan ended

With this on, a user whose time or data ran out keeps connecting for a few days (3 by default; a user out of data
until the next recharge), but:

- every web page shows **your plan has ended** with a **Renew & recharge** button (the panel's shop, when plans are on
  sale) and the support link from Settings;
- the panel's own names and address, the shop's and support's, and the domains you list still open;
- everything else is cut.

Their subscription keeps the reason at the top and the Xray and sing-box configs (OpenVPN aside, for the same reason as
for children), so the app stays connected and shows the page. After the days are over the user is off as before.

## Security engine

Sites on threat lists (phishing pages that steal passwords and bank details, malware, scams, fake shops) first show
a **security warning** with the reason. The site opens only if the user chooses to go on:

1. The page names the site and why it is flagged, and offers **Back to safety**.
2. Going on needs a tick on "I understand the risk" and a short wait (5 seconds); the choice is signed, so a page
   can't make it for the user.
3. After it, that browser reaches the site over HTTP through the server, and HTTPS to that site opens for everyone for
   the chosen minutes (30 by default) — an encrypted connection carries no identity, so it can only be opened per site.
4. **Don't allow going on** turns the warning into a plain block.

Two looks: **Fear** (the default: the page goes red, an alarm light sweeps it, hazard tape and a heartbeat pulse) and
**Calm** (amber, still). Both keep the glitch style of the other pages and respect "reduce motion".

The lists:

| List | Source | Size |
|---|---|---|
| Threats: phishing, malware, scams | HaGeZi Threat Intelligence Feeds (mini) | about 170,000 domains |
| Fake shops and scam sites | HaGeZi Fake | about 11,000 domains |

Each server downloads them itself once a day (and when the engine is turned on, or with **Update lists**), keeps
the last good copy when a download fails, and turns them into `dunvex-guard.dat` next to Xray's site lists. You can
add your own flagged domains, and trusted domains that are never warned about.

The page server reaches the flagged sites only on public addresses: a flagged name pointed at the server itself or a
private network opens nothing.

## Previews

Every part has a **Preview** button: the page as users see it, in Persian or English, and for the warning in both
looks. `GET /api/notice/preview?kind=blocked|ended|warning&lang=fa|en&mode=fear|calm` returns the same page.
