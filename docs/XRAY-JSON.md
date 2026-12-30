# Xray JSON subscription and TLS fragment

## Xray JSON subscription

Next to the plain link list, the Clash profile and the sing-box profile, every user has an **Xray JSON
subscription**: their subscription address with `/xray` at the end (or `?format=xray`). It is a JSON array with one
whole Xray config per config of the user, the form v2rayNG, v2rayN and Streisand import as a subscription.

Each config has:

- the proxy, built from the user's own share link, so it matches the link exactly. Its server stands flat in `settings`
  (`address`, `port`, `id` or `password`), which Xray reads from 25.10.15 on, and from 26.12.22 on as the only form.
  v2rayNG before 1.10.24 and v2rayN before 7.15.4 carry an older Xray and get the older form (`vnext`, `servers`);
- SOCKS on `127.0.0.1:10808` and HTTP on `127.0.0.1:10809`, where those apps send the device's traffic;
- routing: local networks direct, and, when **Routing → Each user's own country's sites open directly on their
  devices** is on, the sites and addresses of the user's country direct too (Iran's: `domain:ir` and its address
  ranges), resolved by the device's own DNS and seen by the internet provider. Rules are spelled out, so no geo file is
  needed on the device;
- DNS over HTTPS (1.1.1.1 and 8.8.8.8) through the proxy, for every other question on port 53, whichever resolver the
  device sends it to. Names only the home network knows (one without a dot, `.lan`, `.local`) go to the device's own DNS,
  and so does the server's own name, which has to be found before there is a proxy; with an IP as the server's address
  there is none;
- the **TLS fragment** (below) on every TCP config with TLS or Reality, VMess included;
- **Mux.Cool** when multiplexing is on ([ANTI-CENSORSHIP.md](ANTI-CENSORSHIP.md)): for VLESS
  and VMess, as `mux` and as `settings.multiplex`, since Xray from 26.12.22 on skips the first. Trojan and Shadowsocks
  connect without it: a server with that Xray no longer takes it there;
- the config's name in `remarks`, as in the other formats, with the usage line first when **Show data and days in the
  config list** is on. A user who is over the limit, expired or disabled gets one config that says so.

Configs Xray cannot open are left out: TUIC, AnyTLS, ShadowTLS, NaiveProxy, Mieru, TrustTunnel, AmneziaWG, the DNS
tunnels for SlipNet and the Telegram proxy. They stay in the user's other formats. The line that a CDN cannot read
([CDN.md](CDN.md#what-the-cdn-itself-can-read)) and the emergency config with 🔒 are in it only for apps known to open
them, as in the list of links.

Where to find it: the **Users** sheet of each user (under the subscription link), and the user page, where
**v2rayNG · Xray JSON** adds it to v2rayNG in one tap. In v2rayN, add it as a subscription address.

## TLS fragment

**Settings → Subscription → TLS fragment**. With it on, Xray apps send the start of each connection (the TLS
ClientHello, which carries the site's name) in small pieces with short pauses, so filters that read the name from
one packet miss it. It is the client's doing: the server needs no change.

| Setting | Default | |
| --- | --- | --- |
| What is split | The ClientHello only (`tlshello`) | or the first packet (`1-1`), or the first three (`1-3`) |
| Piece size | `100-200` bytes | a number or a range, 1 to 4000 |
| Pause between pieces | `10-20` ms | a number or a range, 0 to 1000 |

It uses Xray's current form, a TCP finalmask: `streamSettings.finalmask.tcp: [{"type": "fragment", ...}]`. The old
`fragment` of the freedom outbound is deprecated since Xray 26. Where it goes:

- **Links** of TLS and Reality configs over TCP (VLESS and Trojan; raw, XHTTP, gRPC, WebSocket and HTTPUpgrade) carry
  it as `fm`, which v2rayNG, v2rayN and other Xray apps read, and as `fragment` (size, pause, `tlshello`), which
  Hiddify reads. VMess links have no place for `fm`, so VMess gets Xray's form only in the Xray JSON subscription.
- **The Xray JSON subscription** has it on every such config.
- **sing-box profiles** get `tls.fragment` and `tls.record_fragment` on their TLS configs over TCP (sing-box takes no
  sizes or pauses, and its Reality ignores both).
- **Reality configs** get the ClientHello split into TCP pieces (`1-1`, same sizes and pauses) instead of TLS records:
  Xray's Reality server fails a ClientHello that arrives as many TLS records sent apart, so with `tlshello` every Xray
  Reality config on its own port stopped working.
- UDP and QUIC protocols (Hysteria2, TUIC, WireGuard, mKCP, XDNS, xICMP) and plain configs are left alone. Clash
  profiles do not change (Clash Meta has no fragment).

More options next to it (ECH, Mux with TCP Brutal, WireGuard noise, XHTTP with separate upload and download):
[ANTI-CENSORSHIP.md](ANTI-CENSORSHIP.md).

Apps whose Xray is older than March 2026 (the first with TCP finalmask) ignore it and connect as before.

When the setting changes, the panel runs a [config check](CONFIG-HEALTH.md) at once. The check reads the same links,
so it tests every config with the fragment as the users get it.

### On port 443 next to the panel

A fragmented ClientHello arrives in many small TLS records. The router on the panel's port, which sends Reality,
TrustTunnel and the Telegram proxy their connections by server name, joins those records until the ClientHello is
whole before it reads the name (v1.25), and passes them on together. Before that, only the first protocol on 443
worked with the fragment.

### Tested

Ubuntu 24.04 with real Xray 26.11 and sing-box 1.14, the fragment on (ClientHello, 100-200 bytes, 10-20 ms): the
config check passed for all 15 testable configs, among them every Reality preset on 443 by name and on its own port
(sing-box's universal Reality too) and every TLS transport. Each config of a user's Xray JSON subscription ran in real
Xray and loaded a page; xICMP did so once the machine allowed unprivileged ping sockets, as phones do.
