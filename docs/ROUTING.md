# Routing and Cloudflare WARP (v1.14)

**Routing** in the panel (owner only) decides what the server blocks, how the served countries' own sites open, and which traffic
leaves through Cloudflare WARP instead of the server's own address.

The rules run in Xray and sing-box. Mieru and TrustTunnel send their traffic through a local Xray port whenever a
rule is on, so they follow the same rules; OpenVPN runs inside sing-box and follows them too. AmneziaWG (a network
interface) and the Telegram proxy are not covered.
Other servers (nodes) get the same rules from the panel.

## Blocking

- **BitTorrent**: on by default.
- Site lists, domains and addresses blocked for everyone, the kids' VPN, the plan-ended page and the security
  warning are on the **Filtering & safety** page: see [FILTERING.md](FILTERING.md).

Private and local addresses are always blocked, so nobody can reach the server's own services (Xray's API, WARP's
local proxy, the panel) through the VPN. That holds for a name that leads to one too (`localtest.me` is 127.0.0.1):
Xray checks every address its direct way out connects to, for TCP and UDP, and sing-box looks each name up before
routing it. Without the site lists Dunvex uses its own list (loopback, private, link-local, CGNAT, multicast).

## The countries' own sites

**The countries' own sites** are the sites of every country the panel serves (Settings › Countries,
[COUNTRIES.md](COUNTRIES.md)): its geosite lists, its own domains and its IP ranges. For Iran that is the
`category-ir` list, every `.ir` and `.ایران` name and Iran's IP ranges; for China the `cn` list, `.cn`, `.中国`
and China's ranges; and so on. A panel that serves Iran alone covers Iran's sites, as before. On the server they can
be:

| Choice | What happens |
|---|---|
| Direct | They open from the server's address (the usual way). |
| Blocked | They do not open through the VPN, and those sites never see the server's address. |
| Through WARP | They open with a Cloudflare address; the server's address stays hidden. |

**On users' devices** (on by default, *Each user's own country's sites open directly on their devices*): the
sing-box, Clash and Xray JSON subscriptions send the sites and addresses of the user's own country (as the panel counts it,
[COUNTRIES.md](COUNTRIES.md)) straight from the phone, outside the VPN. Banks and sites that refuse foreign addresses
work, and that traffic does not use the server. The internet provider sees these sites, as it does without a VPN;
turn the switch off when nothing may go outside. Apps that only take links (v2rayNG, Hiddify, Streisand…) have their
own per-country bypass setting (Hiddify's region, for example).

### Who finds a site's address on the device

| Names of | sing-box and Xray JSON | Clash |
|---|---|---|
| foreign sites | 1.1.1.1 over HTTPS, through the VPN (Xray also 8.8.8.8) | 1.1.1.1 and 8.8.8.8 over HTTPS, through the VPN |
| the country's own sites, while they open directly | the phone's own DNS | 1.1.1.1 and 8.8.8.8 over HTTPS, outside the VPN (Stash: through it); in China AliDNS and DNSPod over HTTPS |
| the VPN server | the phone's own DNS | the same as the country's own sites |

- **Port 53 is caught** in the sing-box and Xray JSON profiles: a program that asks another resolver, the home router's
  for example, is answered by the profile, through the VPN.
- **Clash apps from before spring 2025**, and Stash before 3.6 (iPhone) or 4.3 (Mac), cannot send their questions
  through the VPN and still find the server. They ask 1.1.1.1 and 8.8.8.8 over HTTPS outside it: the internet provider
  sees no names, only that these two are asked.
- **The server's own name** has to be found before there is a VPN, so the phone's own DNS sees it. With the server's IP
  as its address (Settings › Server) there is no name to look up. An `.ovpn` file always tries the IP first.
- **Apps that only take links** use the DNS set in the app itself.

## Cloudflare WARP

**Turn WARP on** registers a free, anonymous WARP device with Cloudflare (no email or password) and keeps its
WireGuard keys on the server. Then choose what goes through it:

- **Chosen sites**: AI (ChatGPT, Gemini, Claude, Copilot), Google, YouTube, Netflix, Disney+, Spotify, Instagram /
  Facebook / WhatsApp, X and Grok, plus your own domains. Useful for sites that refuse data-centre addresses or keep
  showing captchas.
- **Everything**: all traffic leaves with a Cloudflare address. Domains in "never through WARP" and the countries' own
  sites set to Direct still use the server's address.

**Check the connection** loads Cloudflare's trace page through WARP and shows the address the internet sees.
A **WARP+ key** from the 1.1.1.1 app can be added. **Remove WARP** turns its rules off and deletes the device at
Cloudflare.

WARP runs over **MASQUE** (HTTP/3 on UDP 443), the transport of Cloudflare's current apps: since 2026 Cloudflare no
longer answers WARP's WireGuard from many networks, data centres among them. The tunnel is carried by
[usque](https://github.com/Diniboy1123/usque) (MIT), downloaded from its GitHub release and checked against the
published SHA-256 when WARP is turned on. It runs as a local SOCKS proxy that only the server can reach; Xray and
sing-box send WARP traffic to it, so both share one connection. It creates no network interface or routing table.
A device made by v1.14.0 or v1.14.1 (WireGuard) is moved to MASQUE with **Move to MASQUE** in the panel or
`dunvex warp on`.

Each node registers its own WARP device the first time the panel's rules need it (one device cannot be used from
two servers at once).

### Per server (v1.44.2)

With nodes, each server can have WARP of its own. **All servers** holds the shared choice, and every server without
a choice of its own follows it. Picking a server shows its WARP device, or why it has none (offline, an older
Dunvex, a registration that failed), and **Its own setting** gives it off, chosen sites or everything, with its own
domains. A server whose own setting is off sends the countries' own sites that would go through WARP straight instead; the
other servers keep theirs. **Remove WARP** turns WARP off on this server only and deletes its device.

From SSH: `dunvex warp` shows the device, `dunvex warp on` registers it, `dunvex warp check` shows the address seen
through WARP, `dunvex warp license <key>` adds a WARP+ key and `dunvex warp off` removes it.

## How the server looks names up

The server opens the sites for its users, so it has to find their addresses. Xray and sing-box ask a small resolver
inside Dunvex, on loopback, and it asks 1.1.1.1 and 8.8.8.8 over HTTPS. The company the server is rented from then sees
no names in its own DNS. It still sees which addresses the server connects to.

- **A DNS that you may have chosen on purpose stays in use.** By itself the server asks over HTTPS only where its DNS is
  an ordinary one: handed out by the data centre's network, at a private or link-local address inside that network, or on
  Dunvex's list of open resolvers and hosting companies ([internal/resolver/ordinary.go](../internal/resolver/ordinary.go)).
  A resolver on the server itself (AdGuard Home for example), in a container on it or at the other end of a tunnel, a DNS
  that opens sites closed to your country, one that leaves sites out, and every other address stay.
- **The switch** *Look up site names with encryption* on the Routing page goes for every server at once and works in
  every case: on, names are asked over HTTPS, off, the server's own DNS is asked. Until you touch it, each server
  decides by itself, and the page names the ones that keep their own DNS, with its addresses.
- **`DUNVEX_DNS=system`** in the service's environment keeps the system's resolver on that server whatever the switch
  says (`systemctl edit dunvex`, then `[Service]` and `Environment=DUNVEX_DNS=system`).
- **Where 1.1.1.1 and 8.8.8.8 cannot be reached** (a server inside a filtered country) the system's own resolver
  answers, without encryption, as before. That starts after three failures at least two seconds apart, so one short
  break does not count. The service's log says so once, and HTTPS is tried again every five minutes.
- **A name that HTTPS answers with an error** (a site whose own DNS servers fail or whose DNSSEC is broken) is asked
  from the system's resolver too, so a site that opened before still opens.
- **A server that gets IPv6 later**: Xray looks only once, when it starts, which of IPv4 and IPv6 the server has. Restart
  it after adding IPv6, so that sites with an IPv6 address only open too.
- **Names of the server itself** (those in `/etc/hosts`, a name without a dot, `.local`, `.lan`, `.internal`) always
  go to the system.

Not covered: Mieru and TrustTunnel while no routing rule is on, and the questions that a user's own device sends to
1.1.1.1 or another resolver through the VPN on port 53 (AmneziaWG, OpenVPN and many apps that only take links). Those
are hidden from the user's internet provider, and leave the server in the clear.

**The cores' logs name no visited site.** Lines that only say that a name was looked up are not kept, and an error
stands there without the name. The logs are the last 400 lines, in memory only.

## Where the lists come from

The site and country lists are Xray's own `geosite.dat` and `geoip.dat`, installed and updated with Xray. sing-box
gets the same lists as rule-set files that Dunvex writes from them, so both cores always agree.

## API

| Method | Path | Role | What it does |
|---|---|---|---|
| GET | `/routing` | O | The rules, this server's WARP device (without its keys), every server's WARP state, own choice and way of looking names up (`servers`; `names` there is `{"secure":true}`, or `{"secure":false,"own":["203.0.113.53"]}` where a DNS stays that may have been chosen, `"held":true` where `DUNVEX_DNS=system` is set, and `null` from an older server), and the site groups |
| PUT | `/routing` | O | Save: `{"blockTorrent":true,"settings":{"blockAds":true,"domestic":"block","clientDomestic":true,"warp":"sites","warpGroups":["ai"],"warpDomains":["grok.com"],"blockDomains":[],"directDomains":[]},"servers":{"0":{"warp":"off"},"2":{"warp":"all","directDomains":["mybank.com"]}}}`. `servers` lists the servers with a choice of their own (`0` is this one); the others follow `settings`. `domestic` is the choice for the countries' own sites (`direct`, `block`, `warp`) and `clientDomestic` the device setting; GET also returns them under their older names `iran` and `clientIran`, and a PUT that has only the older names is still read, for agents and scripts written before. `names` is how every server looks site names up: `""` by itself, `"https"` or `"system"`; without it the choice stays as it is. Leave `servers` out to keep those choices as they are |
| POST | `/routing/warp` | O | Register this server's WARP device |
| DELETE | `/routing/warp` | O | Turn WARP off on this server and remove its device; the other servers keep theirs |
| POST | `/routing/warp/license` | O | Add a WARP+ key: `{"license":"…"}` |
| POST | `/routing/warp/check` | O | The address seen through WARP and directly |
