# Routing and Cloudflare WARP (v1.14)

**Routing** in the panel (owner only) decides what the server blocks, how Iranian sites open, and which traffic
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

## Iranian sites

On the server, Iranian sites (the `category-ir` list, every `.ir` name and Iran's IP ranges) can be:

| Choice | What happens |
|---|---|
| Direct | They open from the server's address (the usual way). |
| Blocked | They do not open through the VPN, and Iranian sites never see the server's address. |
| Through WARP | They open with a Cloudflare address; the server's address stays hidden. |

**On users' devices** (on by default): the sing-box and Clash subscriptions send Iranian sites and addresses
straight from the phone, outside the VPN, and resolve Iranian names with the phone's own DNS. Banks and sites that
refuse foreign addresses work, and that traffic does not use the server. Apps that only take links (v2rayNG,
Hiddify, Streisand…) have their own "bypass Iran" setting.

## Cloudflare WARP

**Turn WARP on** registers a free, anonymous WARP device with Cloudflare (no email or password) and keeps its
WireGuard keys on the server. Then choose what goes through it:

- **Chosen sites**: AI (ChatGPT, Gemini, Claude, Copilot), Google, YouTube, Netflix, Disney+, Spotify, Instagram /
  Facebook / WhatsApp, X and Grok, plus your own domains. Useful for sites that refuse data-centre addresses or keep
  showing captchas.
- **Everything**: all traffic leaves with a Cloudflare address. Domains in "never through WARP" and Iranian sites set
  to Direct still use the server's address.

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
domains. A server whose own setting is off sends Iranian sites that would go through WARP straight instead; the
other servers keep theirs. **Remove WARP** turns WARP off on this server only and deletes its device.

From SSH: `dunvex warp` shows the device, `dunvex warp on` registers it, `dunvex warp check` shows the address seen
through WARP, `dunvex warp license <key>` adds a WARP+ key and `dunvex warp off` removes it.

## Where the lists come from

The site and country lists are Xray's own `geosite.dat` and `geoip.dat`, installed and updated with Xray. sing-box
gets the same lists as rule-set files that Dunvex writes from them, so both cores always agree.

## API

| Method | Path | Role | What it does |
|---|---|---|---|
| GET | `/routing` | O | The rules, this server's WARP device (without its keys), every server's WARP state and own choice (`servers`), and the site groups |
| PUT | `/routing` | O | Save: `{"blockTorrent":true,"settings":{"blockAds":true,"iran":"block","clientIran":true,"warp":"sites","warpGroups":["ai"],"warpDomains":["grok.com"],"blockDomains":[],"directDomains":[]},"servers":{"0":{"warp":"off"},"2":{"warp":"all","directDomains":["mybank.com"]}}}`. `servers` lists the servers with a choice of their own (`0` is this one); the others follow `settings`. Leave it out to keep the choices as they are |
| POST | `/routing/warp` | O | Register this server's WARP device |
| DELETE | `/routing/warp` | O | Turn WARP off on this server and remove its device; the other servers keep theirs |
| POST | `/routing/warp/license` | O | Add a WARP+ key: `{"license":"…"}` |
| POST | `/routing/warp/check` | O | The address seen through WARP and directly |
