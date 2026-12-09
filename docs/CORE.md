# Dunvex Core

Dunvex Core is Dunvex's own family of transport engines, shipped as one program
(`dunvex-core`, the way Xray-core is one program) and embedded in the relay and
the node agent. It has three members:

- **Dunvex Nox** ("night") — the border tunnel for the worst days. It keeps a
  link alive across the narrowest path still open (ping, DNS, Cloudflare ports, a
  whitelisted server) and is the next generation of the Bridge.
- **Dunvex Velox** ("swift") — the engine for normal days: several paths and
  several foreign IPs at once, loss recovery for lossy Iranian links, a real
  website for anyone who probes it, and per-IP volume budgets so no foreign IP is
  worn out before its time.
- **Dunvex Lynx** ("keen-eyed") — the brain. It reads what the engines and the
  relay measure, decides which tier of censorship the border is in, and moves the
  traffic between Velox and Nox, and back again.

Phases 1 and 2 are server to server. Users keep connecting to the relay inside
Iran with the protocols their apps already know (VLESS, REALITY, Hysteria2, SSH and
the rest); Dunvex Core only carries those bytes across the border, between two
servers we own. A new protocol spoken by phones needs a Dunvex app (phase 3), which
is sketched at the end and not built.

Dunvex Core, Dunvex Nox, Dunvex Velox and Dunvex Lynx are names belonging to
Pedram and are not licensed under the AGPL; the code is AGPL-3.0-or-later like the
rest of Dunvex (see `NOTICE`).

## The threat model, tier by tier

What the filter does changes from week to week, so the engines are designed per
*tier*. Each tier is a set of things that still cross the border; the evidence is
ours (the December 2026 border test, the relay's "seen from Iran" prober) or
public (OONI, IODA, net4people, papers listed below).

| Tier | What the filter does | What still crosses | Engine |
|---|---|---|---|
| **Normal** | SNI and DNS blacklists, protocol fingerprints (plain WireGuard and OpenVPN die), QUIC trouble on some networks | Iran→abroad TCP and UDP to most ports (27–33 MB/s TCP, lossless UDP in our test) | Velox, Nox on standby |
| **Volume** | Foreign IPs that carry a lot are blocked: a REALITY IP after ~4 days / ~50 GB, recovering after a day or more of rest (net4people #628); throttling of long flows | Same as normal, but every foreign IP has a budget | Velox with budgets and rotation |
| **Whitelist** | Only allowlisted destinations and ports pass. In June 2025 only UDP/53, TCP/80 and TCP/443 got out; in January 2026 about a dozen services (search, mail, app stores, GitHub) were reachable. Abroad→Iran passes only to Cloudflare's ports, 53, 8000, and UDP 443/2053/3478/8443 | TLS to allowed names (CDN with ECH reached 44–48 MB/s, without ECH it is cut after the handshake), DNS, sometimes ICMP | Nox (TLS-CDN, DNS, ICMP, UDP on allowed ports) |
| **Ping only** | Everything but ICMP is dropped. One-way echo blocks exist, so the server abroad sends the requests | ICMP echo, capped at ~50–55k packets/s; above ~30 MB/s for a few seconds traffic is rerouted for minutes and collapses (#676) | Nox ICMP carrier, shaped below the trigger |
| **DNS only** | Only resolution through Iranian resolvers works; plain UDP queries to foreign resolvers are dropped or forged; DoQ, DoT and DoH work with some resolvers (FOCI 2026, #581) | Queries for our zone, recursed by domestic resolvers | Nox DNS carrier through many resolvers |
| **Cut** | The international gateway stops forwarding (8 January and 28 February 2026: under 4% of normal traffic) | Nothing, or almost nothing | Nox keeps dialling, slowly |

### The physical limit

No software can create a path that does not exist. In January 2026 Iran's routes
stayed announced (about 98% of IPv4 prefixes) while traffic fell to almost nothing:
that is filtering at the gateway, and filtering always leaves *something* — a
whitelisted service, DNS recursion, ping — which is what Nox is built to use. But
when the gateway really forwards nothing, Dunvex Core cannot get a byte out. Lynx
will say so honestly ("cut") instead of pretending, keep a cheap, slow redial going,
and switch back the moment a path returns. Satellite links, domestic-only services
and printed configs are outside this program.

## What each core teaches

Every project below was read from its source (shallow clones, read only) or, where
the code is closed, from its public documentation. Nothing was built or run.

| Core | Mechanism | How it is caught or limited | What Dunvex takes |
|---|---|---|---|
| **Xray REALITY** | Authenticates inside the TLS ClientHello: the session ID is AES-GCM sealed with a key from ECDH(client key share, server key); unauthenticated connections are spliced to a real site; now requires an X25519MLKEM768 share and learns the real site's post-handshake record sizes | The server's IP does not belong to the site it imitates; volume per IP gets the IP blocked (#628) | Authenticate in a field that is random anyway; give probers the real site; replay cache; post-quantum key share |
| **XTLS Vision** | Pads the inner TLS handshake (short records padded up to ~900–1400 bytes), then stops double encryption | Only helps when the inner traffic is TLS | Pad the first records of each flow so inner handshakes leave no size signature |
| **XHTTP** | Splits a tunnel over many HTTP requests so it fits CDNs | CDN without ECH is cut after the handshake in Iran | CDN carriers stay one carrier among many |
| **Xray finalmask** | Stackable masks on any transport: Salamander, port hopping (udphop), DNS (xdns), ICMP (xicmp), noise packets, NAT punching (realm), Minecraft imitation (xmc), and *sudoku*, which encodes each byte as four printable bytes | Encodings that look printable cost 4× bandwidth | Masks per carrier; port hopping; printable encodings only where nothing else passes |
| **Hysteria2** | QUIC; HTTP/3 authentication (status 233), anything else gets a real web server; Brutal congestion control sends at a fixed rate ÷ ack rate (never below 0.8); Salamander XORs every packet with BLAKE2b(key‖salt); Gecko also chops the QUIC handshake into random 512–1200 byte pieces | QUIC SNI can be read by the filter (USENIX Security 2025) unless obfuscated; Salamander output is fully random UDP | Loss-tolerant pacing that does not back off on random loss; hide the handshake's size; a masquerade site |
| **TUIC v5, Juicity** | QUIC with an authentication token from the TLS exporter | QUIC itself is throttled on some Iranian networks | Do not depend on QUIC alone |
| **NaiveProxy** | Chrome's real network stack, HTTP/2 CONNECT through Caddy, padding in the first frames | Needs a domain; the TLS fingerprint is perfect because it *is* Chrome | Fingerprints are best when borrowed whole |
| **ShadowTLS v3** | A real handshake with a real server; the session ID carries an HMAC; records carry chained 4-byte HMACs so hijacking and splicing are detected | TLS-in-TLS still visible in sizes | Chained record MACs against cut-and-splice |
| **AnyTLS** | A per-server packet-size schedule for the first eight packets, which the server can push and replace | A known default schedule is itself a fingerprint until it is replaced | Per-server, replaceable size schedules |
| **Trojan, Shadowsocks 2022** | Password hash in the first line / BLAKE3 keys with a timestamp header and replay filter | Fully random first packets match the "fully encrypted" rules | Time windows and replay filters |
| **Mieru** | No handshake; keys from the password and the current minute | Fully random from the first byte | (what not to do) |
| **Psiphon** | Obfuscated SSH with prefixes, meek, Conjure (phantom addresses inside ISPs), in-proxy/Conduit volunteers over WebRTC, and *replay*: reuse the dial parameters that worked on this network | Large and server-centric | Remember what worked per network and try it first |
| **Tor obfs4** | Elligator2 keys, a per-bridge random length distribution and optional timing distribution, a random close delay for failed handshakes | Fully encrypted traffic rules (Wu et al. 2023) | Per-install size and timing shapes; no timing oracles |
| **Snowflake** | Turbo Tunnel: an 8-byte client ID keeps one KCP+smux session alive across many short-lived WebRTC proxies | Broker reachability | The session must outlive every carrier — the Bridge already does this |
| **WebTunnel, meek** | A real site with a secret path / HTTP polling through a CDN | Needs a domain or a fronting CDN | CDN polling as a last resort |
| **Geph5** | sosistab3 obfuscation with timestamped, padded handshakes bound to the request; a connection test before use; blind-signature tokens | — | Test a path before trusting it |
| **Lantern** | Volunteer WebRTC proxies (unbounded) and many transports | — | — |
| **Outline** | Shadowsocks with a disguising prefix; a "smart dialer" that tries DNS and TLS strategies (split, TLS fragmentation, fronting), caches the winner and keeps a fallback | — | Lynx's measured choice with a cache |
| **AmneziaWG 2.0** | WireGuard plus junk packets, random padding on every message, header values drawn from ranges, and scripted "special junk" packets that can imitate other protocols | Works in Iran where WireGuard dies after the handshake (#628) | No fixed header value anywhere; imitation preambles |
| **dnstt, Slipstream, VayDNS, MasterDnsVPN** | DNS tunnels: KCP+Noise (dnstt, VayDNS with forged-answer filtering and many record types), QUIC multipath over many resolvers (Slipstream), custom ARQ with many resolvers, duplication, health checks and MTU discovery (MasterDnsVPN) | Die when the censor stops recursing to foreign servers | Many resolvers at once, per-resolver rate, duplication, accept only authenticated answers |
| **MASQUE (usque), TrustTunnel** | Tunnels as ordinary HTTP/2 and HTTP/3 streams | Ordinary HTTPS rules apply | — |
| **Our Bridge** | smux over kcp over a multi-carrier transport (ICMP, fake TCP, UDP, TLS-CDN, DNS), PSK + X25519 handshake, header protection, padding buckets | Six fixed padding sizes and an exact 1-second probe for every install; one carrier at a time unless a cap overflows; no forward secrecy; kcp fast-resend fires on cross-carrier reordering; the ICMP poll runs at ~250 packets/s while idle | Everything below |

### Detection research

- **Fully encrypted traffic** (Wu et al., USENIX Security 2023). A connection is
  *exempt* from blocking if its first packet has an average popcount per byte of at
  most 3.4 or at least 4.6, if its first six bytes are printable, if more than half
  of it is printable, if it has more than 20 printable bytes in a row, or if it
  matches TLS or HTTP. Everything else is blocked with some probability. Dunvex's
  stream carriers therefore look like TLS; datagram carriers are random by design
  and rely on the fact that these rules were measured for TCP.
- **TLS-in-TLS** (Xue et al., USENIX Security 2024). An encapsulated TLS
  handshake leaves a recognisable sequence of record sizes and round trips in the
  first packets of a tunnel. Countermeasures that work: multiplexing many streams
  over one tunnel and padding the first records to sizes unrelated to their
  content. Dunvex does both (smux, per-server size schedules).
- **QUIC SNI** (USENIX Security 2025). The filter can decrypt the QUIC Initial
  and read the SNI; splitting the ClientHello over several packets evades it. Velox
  does not use QUIC's handshake on the wire at all.
- **Active probing** (Frolov et al., NDSS 2020; the Shadowsocks study, IMC 2020).
  Servers give themselves away by how and when they close a connection after
  unexpected data, and by answering replayed first packets. Dunvex answers
  unauthenticated or replayed data either with silence (datagram carriers) or with a
  real website (TLS carrier) — never with a close of its own.
- **Iran's protocol whitelister** (Bock et al., FOCI 2020; arXiv 2507.14183).
  In whitelist periods only DNS, HTTP and HTTPS on their ports get out, the first
  packets of a flow are matched, and DNS answers for censored names are forged to
  10.10.34.0/24. Whatever passes in that tier has to *be* DNS or TLS.

### Design rules

1. No cleartext structure: every byte on the wire is random, masked, or a faithful
   copy of a real protocol.
2. No fixed parameters: sizes, timings, IDs and ports are derived per install.
3. Unauthenticated or replayed input gets silence or a real website, never a tell.
4. Authenticate in the first packet, inside a field that is random anyway.
5. The session belongs to no carrier; carriers come and go under it.
6. Spend volume per foreign IP on purpose, and rest IPs before they are burnt.
7. Shape each carrier below the thresholds that have been measured.
8. Decide from evidence, with hysteresis; never flap.
9. Forward secrecy: a stolen server key must not decrypt yesterday's traffic.
10. Say what cannot be done.

## The shared session layer (`core/dvx`)

Nox and Velox are two profiles of one session layer, `dvx` (wire version 2). It
runs under kcp and smux exactly like the Bridge, so the relay code that opens
streams does not change. What changes is everything between kcp and the carriers.

**Handshake (forward secret, nothing in clear).** The initiator makes an ephemeral
X25519 key, computes `es` with the responder's static key, and sends
`nonce(16) ‖ e ⊕ mask ‖ AEAD(k1, version, time, session id, padding)`, where the
mask and `k1` come from HKDF over the pre-shared key, `es` and the nonce. The mask
hides the ephemeral key's always-zero top bit, so the whole Init is uniform. The
responder checks the time (±120 s) and a replay cache of ephemeral keys (replays
get silence), makes its own ephemeral key and answers in the same shape. Session
keys come from `psk ‖ es ‖ ee` over the transcript: the PSK authenticates the
initiator, `es` the responder, and `ee` gives forward secrecy, which the Bridge
lacked.

**Records.** `header(16, protected) ‖ ChaCha20-Poly1305 ciphertext`. The header
(session id and sequence) is masked from a sample of the ciphertext, as in QUIC.
Inside are typed frames: data (with the carrier it was sent on and a data sequence
number), probe/pong, parity (FEC), report (per-carrier receive counters), control
(fCtl — ACKs and standby, carried unordered so the reorder buffer never holds them)
and cover. Frame sizes come from a per-install set of padding sizes derived from the
PSK, not the Bridge's six fixed buckets; full-size frames are never padded.

**Scheduler: earliest delivery first.** Each carrier has a pacer and a running
estimate of what it really delivers (the peer reports what arrived on each carrier
every ~200 ms, randomised). Each frame goes to the carrier on which it is expected
to *arrive* first: the one with tokens now and the shortest one-way delay. A fast
carrier is preferred; when it is full, slower carriers carry the overflow, so
carriers are bonded instead of used one at a time. Pacing per carrier follows the
measured delivery rate (a light version of BBR: probe up by 25%, settle, repeat),
which ignores random loss and backs off only when the carrier stops delivering
more. Hard caps (bytes/s and packets/s) stay on top for thresholds that must never
be crossed.

**Reordering.** Bonding carriers with different delays reorders frames, and kcp's
fast resend treats reordering as loss. The receiver holds out-of-order frames for a
short, adaptive time (a few milliseconds to ~100 ms, learned from how long gaps take
to fill) and hands kcp an ordered stream, so kcp retransmits only real losses.

**Adaptive FEC.** Data frames are grouped (default 10) and Reed–Solomon parity is
added only when the peer reports loss: none below 0.5%, then about twice the loss
rate, at most four parity frames per group. A frame lost on one carrier is rebuilt
from parity that travelled on another, without waiting a round trip.

**Probes and standby.** Probes go out at random intervals (mean 1 s while active),
not on an exact one-second clock. In standby the session stays up with a probe
every ~5–60 s (random), so switching to it is instant: no new handshake, no 25 s
dial. Standby suppresses the receive-report so an idle link is near-silent.

**kcp underneath.** Both ends derive the kcp conversation id from the session id,
so neither has to carry it on the wire. The responder (the side that only listens
and opens streams) injects a synthetic kcp window packet the moment the session is
confirmed, so its kcp listener accepts the conversation before the initiator sends
its first byte — without it the border side could never be reached first. dvx also
steers kcp's send window so that kcp keeps little in flight and hands dvx a steady
trickle: the earliest-delivery scheduler, not kcp, decides how bytes spread across
carriers, and kcp's fast-resend is shielded from the cross-carrier reordering that
used to make the Bridge retransmit for no reason.

## Dunvex Nox — the border tunnel

Orientation is the Bridge's: the relay inside Iran listens, the server abroad
dials it (the server abroad sends the ICMP echo requests, since echoes *from*
abroad are dropped). Nox uses the Bridge's carriers unchanged — they implement the
same six-method contract — so ICMP, fake TCP, UDP, TLS-CDN with ECH and DNS all
work under Nox, and so will the carriers shutdown-relays adds.

| Carrier | Nox shaping default | Why |
|---|---|---|
| ICMP | ≤ 45,000 packets/s and ≤ 27 MB/s averaged per second, short bursts only | Under the ~50–55k packets/s cap and the ~30 MB/s reroute trigger (#676) |
| UDP (3478, 443, 2053, 8443) | measured | Allowed ports abroad→Iran |
| fake TCP (8443) | measured | Raw TCP outside conntrack |
| TLS-CDN (2083, ECH) | measured | Fast where ECH passes |
| DNS | per-resolver rate | Resolvers rate-limit and drop |

What Nox adds to the Bridge: bonding instead of one carrier at a time; per-carrier
pacing from measured delivery; reorder buffer; adaptive FEC; forward secrecy;
per-install padding and random probe timing; packets/s caps as well as bytes/s;
hot standby. The relay chooses `bridge` (v1, for older nodes) or `nox` (v2) per
link, so both ends can be upgraded at different times.

Planned with shutdown-relays (their carriers, not built here): an adaptive ICMP
poll that follows the backlog instead of polling every 4 ms when idle, and realistic
TCP options (timestamps, window scale) on the fake-TCP carrier. The WebRTC
data-channel carrier (for Bale Meet, beta) is also theirs; Nox carries over it when
it has a signaler rather than writing its own.

Looked at and **not added**: a relay through a Google product (an Apps Script web
app or similar). Google ended domain fronting in 2018, and using a Google service as
a traffic proxy breaks its terms and gets the account closed, so Nox does not use
one.

## Dunvex Velox — the normal-day engine

Orientation is the other way: the relay inside Iran dials, the server abroad
listens, because Iran→abroad is open in normal and volume tiers. A Velox link is a
set of **endpoints** (foreign IPs, often several servers) and on each endpoint two
carriers:

- **`vudp`** — datagrams to a port that changes every 20–60 s (random) within a
  per-server set, from a fresh source port each time, so no single 5-tuple carries a
  long flow. The server binds the whole set and follows whichever source
  authenticates.
- **`vtls`** — TCP that looks like TLS 1.3 to everyone. The relay sends a
  Chrome-like ClientHello (GREASE, shuffled extensions, a real X25519MLKEM768 key
  share, ECH GREASE). The session ID is sealed with a key from ECDH(the hello's
  X25519 share, the server's key) and carries a time and a short ID, as in REALITY.
  A connection that does not authenticate — a prober, a scanner, a replay of a
  recorded hello — is spliced byte for byte to a real website (`dest`), so it sees
  that site's real certificate. An authenticated one gets a ServerHello with a
  well-formed hybrid key share, a ChangeCipherSpec and an encrypted-handshake-sized
  record, and then carries dvx frames inside TLS application-data records whose
  first sizes follow a per-server schedule. The record length prefixes inside are
  masked. No real TLS is run inside, so there is no TLS-in-TLS handshake to see.

**Several IPs at once.** All carriers of all endpoints are bonded by the scheduler,
so traffic is spread across IPs and every IP carries only its share; with four IPs
each one lasts about four times longer under a volume rule. TCP takes over
automatically when UDP is throttled: the scheduler simply sees UDP deliver less.

**Budgets and rotation.** Each foreign IP has a budget (default 40 GB per 96 hours,
under the ~50 GB per four days that burnt REALITY IPs). The scheduler prefers the
least-worn IPs; an IP that reaches its budget rests (probes only) until its window
slides. The budget type has the same methods as the relay's own budgets, so the
relay's accounting can be passed in.

**No fixed fingerprint.** Ports, padding sizes, record-size schedules, the short ID
set, the probe timing and the hop interval are all derived from the server's keys,
so two Velox servers do not look alike.

## Dunvex Lynx — states and switching

Lynx does not probe the network itself: the relay already has a shutdown detector
(shutdown-relays' work) and the engines already measure every carrier. Lynx fuses
the two and decides. Its inputs are carrier reports from the engines (kind, up or
down, delivered rate, loss, budget) and, through a small adapter, the relay
detector's state.

| Evidence (sustained) | Tier |
|---|---|
| Velox endpoints deliver | Normal |
| Velox delivers but endpoints are being burnt or rested quickly | Volume |
| Velox down; Nox TLS-CDN or UDP on allowed ports delivers | Whitelist |
| Only ICMP delivers | Ping only |
| Only DNS delivers | DNS only |
| Nothing delivers | Cut |

Moving to a worse tier needs two consecutive confirmations (about 10 s); moving to
a better tier needs a full minute of good evidence; any switch is followed by at
least 30 s without another. An engine that failed is retried with exponential
back-off up to five minutes. Normal and volume tiers run Velox with Nox in standby;
whitelist, ping-only and DNS-only run Nox with the carriers that deliver; cut keeps
Nox redialling.

The relay asks Lynx's **router** for streams. The router opens on the chosen
engine and, if that fails, on any other engine that is up, so a stream never waits
for the next decision.

## Phase 3: a Dunvex app (sketch only)

Phones could speak Velox directly (vtls over TCP and vudp over UDP to the relay)
and Nox's DNS and CDN carriers. This needs a Dunvex client app on Android and iOS;
the protocol is ready for it, the app is not built, and the decision is the user's.

## Velox and Nox user inbounds (phase 3)

Phase 3 lets a phone's Dunvex app speak Velox (and, later, Nox) straight to a node
or relay, instead of Dunvex Core only carrying bytes between two servers we own.
This section is the contract the three sessions build to.

Three sides, three owners:

- **Server side (this work).** A Velox or Nox *user inbound*: a `core/velox` or
  `core/nox` server a user's app dials directly. It is one more inbound in the
  existing node/relay inbound model (`internal/node`, `internal/relay`,
  `store.Inbound`) — its own traffic counters, listed in a user's `InboundIDs`
  like any protocol — plus panel admin management (the inbound type, key
  generation, ports) and a server-side function that returns, for one user, the
  entry data the emitter needs.
- **Panel emitter** — the app-ui session (`docs/APP.md`): emits the entry in the
  app's own subscription format.
- **Client parser** — the app-core session (`clients/core/API.md`): reads the
  entry and opens the session.

### Per-user credential

Today a Velox entry carries only the server's shared `psk` and `serverPub`, so
every user would share one key: the panel could not revoke a single user, enforce
that user's limits, or attribute traffic. The `psk` stays as the endpoint's shared
obfuscation key — it makes the endpoint uniform and is not a user secret. We add a
per-user credential:

- **`userKey`** — a per-user secret (base64), issued and stored by the panel per
  user (as a VLESS `uuid` or a Trojan password is today), carried in the Velox
  (and later Nox) entry. The app presents it *inside* the established, encrypted
  dvx session (on its first stream, the way Trojan sends its password); the server
  validates it against the user store, attributes the session to that user,
  enforces that user's data/device/expiry limits, and revokes by disabling the
  user or rotating the key. The key is opaque to the app, which only carries and
  presents it. One `userKey` per user covers all that user's Velox/Nox inbounds.

Rejection happens at two separate layers. *Before* the dvx handshake, a probe that
fails the PSK path never becomes a session: vtls splices it to the decoy site,
exactly as it does today. *After* the handshake the session is already dvx and can
no longer be spliced, so a missing, malformed, revoked or over-limit `userKey` is
answered by closing the session after a short random delay, saying nothing — a
prober cannot tell a wrong key from a dead port.

One threat `userKey` does not close: every subscriber of a server holds that
server's `psk` and `serverPub`, so a subscriber who turns hostile can confirm the
endpoint speaks Dunvex — the same exposure as Reality's public key. `userKey` fixes
revocation, per-user limits and attribution, not this. The mitigations (rotating
the `psk`, or a per-group `psk` so a leak scopes to one group) are later work, not
phase 3.

The entry shape (Velox), one field added to the app-core shape:

    {"key":"…","name":"Velox","velox":{"psk":"…","serverPub":"…",
     "serverName":"…","userKey":"…","endpoints":[{"ip":"…","udpLo":0,
     "udpHi":0,"udpPorts":0,"tlsPort":0}]}}

The server-side entry-data function is called once per (inbound, user). The emitter
already loops over a user's inbounds and their relay variants; for a Velox inbound
it calls this function for `{psk, serverPub, serverName, userKey, endpoints[]}` and
fills the common fields (`key`, `group`, `family`, `country`, `emergency`) as it
does for the other kinds — the Velox inbound is one more entry in the user's
`InboundIDs`. The exact Go signature is agreed with the app-ui session.

### Order and the pairing rule

- **Velox user inbound first** — the app already has a Velox client.
- The **Nox server inbound** is built now (it is not a user preset, so the
  app-has-no-Nox-client rule does not block it), but **no Nox user preset** ships
  until app-core's Nox client lands — the two go out in one batch.

### Emergency pack

A Nox carrier over DNS or ICMP is a shutdown path, so any phase-3 config meant for
a shutdown updates the emergency pack (`internal/server/emergency*.go`,
`docs/EMERGENCY.md`, English and Persian) in the same change.

### Country profiles

Not defined here; the regions work owns them (`docs/COUNTRIES.md`). Once these
inbounds exist, its "what works where" table should list them.

## The program

```
dunvex-core version
dunvex-core keygen
dunvex-core nox   server|client  [flags]
dunvex-core velox server|client  [flags]
dunvex-core selftest
```

Clients expose a local SOCKS5 port or fixed TCP forwards; servers dial targets.
The relay and the node agent embed the same packages (`core/nox`, `core/velox`,
`core/lynx`) instead of running the binary.

## Testing

- Go tests for every package: the handshake (forward secrecy, replay, wrong key,
  clock skew), records, the scheduler (bonding, caps, failover), the reorder buffer,
  FEC recovery, budgets, the vtls carrier (authenticated path, probes and replays
  spliced to a real site), and every Lynx transition.
- `core/selftest` runs the published detection rules against our own traffic:
  fully-encrypted-traffic exemptions, entropy and popcount, early record sizes for
  TLS-in-TLS, and probe responses compared with the real site.
- A WSL network-namespace lab with `tc netem` and nftables rules over a real `veth`
  pair, pushing a fixed payload through a Nox forward under several border
  conditions (results below).
- Third-party cores are not built or run without the user's approval, and nothing
  touches the production servers without it.

## Lab results

Two kinds of test, both honest about what they prove. None of these touched a
production server or a real carrier; they measure the `dvx` layer and Nox, not the
border itself.

**In-memory lab (Go, loopback pipes with injected delay/loss/caps).** This isolates
the scheduler and FEC from any real NIC. Two *independent* 1.5 MB/s links bonded to
2.0–2.36 MB/s — the point of bonding, visible only when the links are genuinely
separate. At 5% loss the pair still carried ~1.7 MB/s where a single ordered stream
would collapse. A hard per-carrier cap held at 0.96 MB/s. When the active carrier
was killed mid-flow, a standby carrier took the stream over in ~3.2 s.

**WSL netns lab (real `veth`, `tc netem`, nftables).** A relay (Nox responder) in
one namespace and a server-abroad (Nox initiator) in another, a fixed payload pulled
through the forward and timed:

| Scenario | Carriers | netem | Throughput |
|---|---|---|---|
| Baseline | 1 × UDP | 20 ms | 7.69 MB/s |
| Bonded | 2 × UDP | 20 ms | 7.65 MB/s |
| Lossy | 2 × UDP | 30 ms + 5% loss | 0.63 MB/s |
| Mixed | UDP + ICMP | 20 ms | 6.79 MB/s |
| Ping-only | ICMP only | 20 ms | 4.53 MB/s |

Two honest notes. The two veth namespaces share *one* physical link, so the two
bonded carriers ride the same wire — the baseline and bonded numbers match because
there is no second path to win on; bonding's throughput gain is the independent-link
number from the in-memory lab, and its value here is failover and spreading, not
speed. And the lossy row (0.63 MB/s over a single shared wire at 30 ms + 5% loss)
still beats a lone TCP stream's ~0.13–0.2 MB/s under the same loss by the Mathis
formula — FEC and the reorder buffer earning their place. ICMP-only carrying
4.53 MB/s confirms the shaped ICMP carrier works end to end.

What is **not** yet tested: real carriers against a real border, the full relay/node
wiring (Lynx driven by the live shutdown detector, per-link engine choice), and
long-run IP-budget behaviour. Those need the live tests listed for the user.

## Countries other than Iran (to build)

Velox, Nox and Lynx were tuned on Iran's border: Nox's default caps come from field reports there, Velox's address
budgets from Reality addresses that wore out there, and the app's Lynx probes Iranian sites. The panel now serves any
country with a profile ([COUNTRIES.md](COUNTRIES.md)), and every relay knows its country. Below is what each core
should take from the profiles. **None of it is built yet**; it is the Core work's list.

**Pass the country down.** The panel would send the relay's country (its `region`) with each link it sets up, and
the app's subscription would carry the user's; Velox and Nox pick a per-country profile from it, and a country with
no profile keeps today's (Iran's) defaults.

| Country | Velox | Nox | Lynx |
|---|---|---|---|
| Iran | today's defaults: `dest` on the server's own domain, 40 GB per 96 h per address, vudp and vtls | today's caps: ICMP at most 27 MB/s and 45,000 packets/s; TLS-CDN only with ECH | the profile's sites |
| China | vtls only until measured: fully encrypted first packets are what the GFW blocks passively, and how it treats random UDP is unmeasured; `dest` on the server's own domain (it checks SNIs against DNS); ports beyond 443 in the set (all of 443 was reset for 74 minutes on 20 Aug 2025) | no shutdowns seen: not needed | GitHub, Cloudflare, Python and Debian abroad; Baidu, QQ, Taobao and gov.cn inside |
| Russia | TCP to foreign hosting freezes after about 16 KB: keep vtls connections under that and spread them, or dial a relay inside Russia; drop the ECH GREASE extension (ECH is blocked there since Nov 2024; whether GREASE is caught is unmeasured); whitelist names (`vk.com`, `ya.ru`, `www.gosuslugi.ru`) as `dest` only from a relay inside Russia | whitelist shutdowns: carry through what stays whitelisted (a relay inside Russia, DNS through Russian resolvers) | the profile's sites |
| Turkmenistan | many endpoints and fast rotation (whole provider ranges and CDNs are blocked) | — | the profile's sites |
| Belarus | rotation (known VPN addresses and ports were blocked around the 2025 election) | the shutdown carriers, as in Iran | the profile's sites |
| Kazakhstan | `dest` never a name OONI saw intercepted; a fallback answered with a certificate that is not `dest`'s means an interception box: count the carrier dead at once | — | the profile's sites |
| UAE, Saudi Arabia, Qatar, Oman, Egypt | vtls first: their internet-call blocks look at UDP flows, and how they treat vudp is unmeasured | — | the profile's sites |
| Pakistan, Turkey, Vietnam, Venezuela | `dest` never a blocked platform's name (X, Telegram…) | Venezuela: DNS carriers through the operators' resolvers, not public ones (32 were blocked in Jan 2025) | the profile's sites |
| Myanmar, Uzbekistan, Cuba, Ethiopia | defaults | regional and national shutdowns: the shutdown carriers, with caps measured there first (none are known) | the profile's sites |

Lynx's probes reach the app through its subscription (`lynx.probes` in the app's native subscription format), so the panel only
has to fill them from the user's country (`regions.Profile.Probes()`); Lynx itself does not change.

## Limits

- Imitation is only as good as its template: the Chrome-like ClientHello follows
  Chrome's structure but is not Chrome's code, and a fingerprint database could tell
  them apart. A domain of our own with a real certificate as `dest` makes the
  fallback look most natural.
- Datagram carriers are random bytes by design. That is fine where random UDP
  passes and useless where it does not; Lynx moves traffic away when it stops.
- A server's IP is still an IP that carries traffic; budgets slow burning down, they
  do not prevent it.
- Nothing here works in a true cut.

---

# هستهٔ Dunvex (Dunvex Core)

Dunvex Core خانوادهٔ موتورهای انتقال خود Dunvex است: یک برنامهٔ مستقل
(`dunvex-core`، همان‌طور که Xray-core یک برنامه است) که داخل رله و ایجنت نود هم
جاسازی می‌شود. سه عضو دارد:

- **Dunvex Nox** («شب») — تونل مرزی برای بدترین روزها. ارتباط را از باریک‌ترین
  راهی که هنوز باز است زنده نگه می‌دارد (پینگ، DNS، پورت‌های Cloudflare، سرور
  سفیدفهرست) و نسل بعدی پل (Bridge) است.
- **Dunvex Velox** («تیزرو») — موتور روزهای عادی: چند مسیر و چند IP خارجی هم‌زمان،
  جبران افت بسته در لینک‌های پرافت ایران، یک سایت واقعی برای هر کسی که آن را
  پروب کند، و بودجهٔ حجم برای هر IP تا هیچ IP خارجی زودتر از موعد نسوزد.
- **Dunvex Lynx** («تیزبین») — مغز. آنچه موتورها و رله اندازه می‌گیرند را می‌خواند،
  تشخیص می‌دهد مرز در کدام سطح فیلترینگ است، و ترافیک را بین Velox و Nox جابه‌جا
  می‌کند و دوباره برمی‌گرداند.

فاز ۱ و ۲ سرور‌به‌سرور است: کاربران مثل قبل با پروتکل‌هایی که اپشان می‌شناسد
(VLESS، REALITY، Hysteria2، SSH و…) به رلهٔ داخل ایران وصل می‌شوند و Dunvex Core
فقط همان بایت‌ها را بین دو سرور خودمان از مرز عبور می‌دهد. پروتکل تازه برای گوشی
به اپ Dunvex نیاز دارد (فاز ۳) که فقط طرحش در انتهای این سند آمده و ساخته نشده است.

نام‌های Dunvex Core، Dunvex Nox، Dunvex Velox و Dunvex Lynx متعلق به Pedram است و
مشمول مجوز AGPL نیست؛ خود کد مثل بقیهٔ Dunvex تحت AGPL-3.0-or-later است (فایل `NOTICE`).

## مدل تهدید، سطح به سطح

| سطح | فیلتر چه می‌کند | چه چیزی هنوز رد می‌شود | موتور |
|---|---|---|---|
| **عادی** | فهرست سیاه SNI و DNS، اثرانگشت پروتکل (WireGuard و OpenVPN ساده می‌میرند)، اختلال QUIC در برخی شبکه‌ها | TCP و UDP از ایران به خارج روی بیشتر پورت‌ها (در آزمون ما ۲۷ تا ۳۳ مگابایت بر ثانیه TCP و UDP بدون افت) | Velox، و Nox در حالت آماده‌باش |
| **حجمی** | IPهای خارجی پرترافیک بسته می‌شوند: IP ریلیتی بعد از حدود ۴ روز / ۵۰ گیگ (net4people #628) و بعد از یک روز یا بیشتر استراحت برمی‌گردد | مثل حالت عادی، ولی هر IP بودجه دارد | Velox با بودجه و چرخش IP |
| **سفیدفهرست** | فقط مقصدها و پورت‌های مجاز. خرداد ۱۴۰۴ فقط UDP/53 و TCP/80 و TCP/443؛ دی ۱۴۰۴ حدود ده سرویس. از خارج به ایران فقط پورت‌های Cloudflare، ۵۳، ۸۰۰۰ و UDP روی 443/2053/3478/8443 | TLS به نام‌های مجاز (CDN با ECH تا ۴۴ تا ۴۸ مگابایت؛ بدون ECH بعد از هندشیک قطع می‌شود)، DNS، گاهی ICMP | Nox (TLS-CDN، DNS، ICMP، UDP روی پورت مجاز) |
| **فقط پینگ** | همه‌چیز جز ICMP دور ریخته می‌شود؛ پس سرور خارج درخواست اکو می‌فرستد | ICMP با سقف حدود ۵۰ تا ۵۵ هزار بسته بر ثانیه؛ بالای حدود ۳۰ مگابایت بر ثانیه برای چند ثانیه، مسیر برای چند دقیقه عوض و خراب می‌شود (#676) | حامل ICMP در Nox، زیر آستانه شکل‌دهی‌شده |
| **فقط DNS** | فقط resolve از طریق resolverهای داخلی؛ پرس‌وجوی UDP ساده به resolver خارجی حذف یا جعل می‌شود؛ DoQ و DoT و DoH با بعضی resolverها کار می‌کند (FOCI 2026) | پرس‌وجو برای زون ما که resolverهای داخلی بازگشتی می‌پرسند | حامل DNS در Nox از طریق چندین resolver |
| **قطع کامل** | دروازهٔ بین‌الملل چیزی عبور نمی‌دهد (۱۸ دی و ۹ اسفند ۱۴۰۴: کمتر از ۴٪ ترافیک عادی) | هیچ یا تقریباً هیچ | Nox آهسته دوباره تلاش می‌کند |

### محدودیت فیزیکی

هیچ نرم‌افزاری راهی را که وجود ندارد نمی‌سازد. در دی ۱۴۰۴ مسیرهای ایران اعلام
شده باقی ماندند (حدود ۹۸٪ پیشوندهای IPv4) و ترافیک تقریباً صفر شد؛ یعنی فیلتر در
دروازه، و فیلتر همیشه چیزی باقی می‌گذارد — یک سرویس سفیدفهرست، بازگشت DNS، پینگ —
و Nox برای همین ساخته شده است. اما وقتی دروازه واقعاً هیچ چیز را عبور نمی‌دهد،
Dunvex Core هم نمی‌تواند یک بایت بیرون ببرد. Lynx این را صادقانه «قطع» اعلام
می‌کند، تلاش ارزان و آهسته را ادامه می‌دهد و به محض باز شدن راه برمی‌گردد.

## از هر هسته چه آموختیم

کد هر پروژه (کلون سطحی، فقط خواندن) یا مستندات عمومی‌اش خوانده شد؛ هیچ چیز
ساخته یا اجرا نشد. خلاصه:

- **REALITY**: احراز هویت داخل ClientHello (session ID مهرشده با کلید ECDH)، اتصال
  احراز‌نشده به سایت واقعی وصل می‌شود؛ ضعف: IP سرور مال آن سایت نیست و حجم زیاد IP
  را می‌سوزاند. ← احراز در فیلدی که به‌هرحال تصادفی است، سایت واقعی برای پروبر، کش
  بازپخش، key share پساکوانتومی.
- **Vision و AnyTLS**: پد کردن رکوردهای اول تا اندازهٔ هندشیک داخلی دیده نشود؛
  AnyTLS جدول اندازهٔ هر سرور را قابل تعویض کرده. ← جدول اندازهٔ مخصوص هر سرور.
- **finalmask در Xray**: ماسک‌های لایه‌ای روی هر ترنسپورت (Salamander، پرش پورت،
  DNS، ICMP، نویز، سوراخ‌کردن NAT، تقلید Minecraft، و sudoku که هر بایت را چهار بایت
  قابل‌چاپ می‌کند و پهنای باند را چهار برابر می‌کند).
- **Hysteria2**: احراز با HTTP/3 و سایت جعلی برای بقیه؛ Brutal با نرخ ثابت تقسیم بر
  نرخ تأیید (حداقل ۰٫۸)؛ Salamander و Gecko برای پنهان کردن اندازهٔ هندشیک QUIC.
  ← کنترل نرخی که با افت تصادفی عقب نمی‌کشد.
- **ShadowTLS v3**: هندشیک واقعی با سرور واقعی و MAC زنجیره‌ای روی رکوردها.
- **obfs4**: کلید Elligator2، توزیع طول و زمان مخصوص هر بریج، تأخیر تصادفی در بستن
  اتصال ناموفق. ← هیچ پارامتر ثابتی بین نصب‌ها مشترک نباشد.
- **Snowflake**: شناسهٔ ۸ بایتی جلسه را روی پراکسی‌های گذرا زنده نگه می‌دارد. ←
  جلسه مال هیچ حاملی نیست.
- **Psiphon**: OSSH با پیشوند، meek، Conjure، Conduit، و تکرار پارامترهای موفق هر
  شبکه. **Outline**: dialer هوشمند که راهبردها را می‌آزماید و برنده را نگه می‌دارد.
  ← انتخاب اندازه‌گیری‌شده در Lynx.
- **AmneziaWG 2.0**: بستهٔ آشغال، پد روی همهٔ پیام‌ها، مقدار هدر از یک بازه، و
  بسته‌های تقلیدی؛ در ایران کار می‌کند در حالی که WireGuard بعد از هندشیک می‌میرد.
- **تونل‌های DNS** (dnstt، Slipstream، VayDNS، MasterDnsVPN): چند resolver هم‌زمان،
  نرخ جدا برای هر resolver، تکثیر بسته، فقط پاسخ احراز‌شده.
- **پل خودمان**: شش اندازهٔ ثابت پد و پروب دقیقاً هر یک ثانیه در همهٔ نصب‌ها؛ هر بار
  فقط یک حامل مگر سقف پر شود؛ بدون رازداری پیشرو؛ fast-resend در kcp با جابه‌جایی
  ترتیب بین حامل‌ها بی‌دلیل فعال می‌شود؛ پول ICMP در حالت بیکار حدود ۲۵۰ بسته بر ثانیه.

### پژوهش‌های تشخیص

- **ترافیک کاملاً رمزشده** (Wu و همکاران، ۲۰۲۳): اتصالی معاف است که میانگین بیت‌های
  یک بایتش ≤۳٫۴ یا ≥۴٫۶ باشد، شش بایت اولش قابل چاپ باشد، بیش از نیمش قابل چاپ باشد،
  بیش از ۲۰ بایت قابل چاپ پشت‌سرهم داشته باشد، یا شبیه TLS یا HTTP باشد.
- **TLS درون TLS** (Xue و همکاران، ۲۰۲۴): اندازهٔ رکوردهای هندشیک داخلی لو می‌دهد؛
  چندگانه‌سازی و پد کردن رکوردهای اول جواب می‌دهد.
- **SNI در QUIC** (۲۰۲۵): فیلتر Initial را باز می‌کند؛ Velox هندشیک QUIC روی سیم ندارد.
- **پروب فعال**: سرورها با نحوه و زمان بستن اتصال و پاسخ به بستهٔ بازپخش لو می‌روند؛
  Dunvex یا ساکت است یا سایت واقعی نشان می‌دهد.
- **سفیدفهرست پروتکل ایران**: در دوره‌های سفیدفهرست فقط DNS و HTTP و HTTPS روی
  پورت خودشان؛ پاسخ DNS نام‌های سانسورشده به 10.10.34.0/24 جعل می‌شود.

### قواعد طراحی

۱. هیچ ساختار آشکاری روی سیم نیست. ۲. هیچ پارامتر ثابتی نیست؛ همه از کلید هر نصب
مشتق می‌شود. ۳. ورودی احراز‌نشده یا بازپخش‌شده سکوت یا سایت واقعی می‌گیرد. ۴. احراز در
اولین بسته، داخل فیلدی که به‌هرحال تصادفی است. ۵. جلسه مستقل از حامل. ۶. حجم هر IP
آگاهانه خرج می‌شود و IP قبل از سوختن استراحت می‌کند. ۷. هر حامل زیر آستانه‌های
اندازه‌گیری‌شده. ۸. تصمیم بر اساس شواهد و با پسماند (hysteresis). ۹. رازداری پیشرو.
۱۰. گفتن آنچه شدنی نیست.

## لایهٔ مشترک جلسه (`core/dvx`)

Nox و Velox دو پروفایل از یک لایهٔ جلسه‌اند (نسخهٔ ۲ سیم). مثل پل زیر kcp و smux
اجرا می‌شود، پس کد رله که استریم باز می‌کند تغییری نمی‌کند.

- **هندشیک**: کلید موقت X25519 آغازگر با یک ماسک مشتق از PSK پوشانده می‌شود تا کل
  Init یکنواخت تصادفی باشد؛ زمان (±۱۲۰ ثانیه) و کش بازپخش بررسی می‌شود (بازپخش =
  سکوت)؛ پاسخ‌دهنده هم کلید موقت می‌سازد. کلیدهای جلسه از `psk ‖ es ‖ ee`؛ `ee`
  رازداری پیشرو می‌دهد که پل نداشت.
- **رکورد**: هدر ۱۶ بایتی محافظت‌شده + ChaCha20-Poly1305. فریم‌ها: داده (با شمارهٔ حامل
  و شمارهٔ ترتیب داده)، پروب، parity، گزارش دریافت هر حامل، کنترل (fCtl — تأیید و
  آماده‌باش، بی‌ترتیب تا بافر ترتیب نگه‌شان ندارد)، پوشش. اندازه‌های پد برای هر نصب
  جداگانه از PSK ساخته می‌شود.
- **زمان‌بند «زودترین رسیدن»**: هر فریم به حاملی می‌رود که زودتر *می‌رسد*؛ حامل سریع
  اول، و سرریز روی بقیه — یعنی ترکیب (bonding) حامل‌ها. نرخ هر حامل از نرخ تحویل
  واقعی‌اش (گزارش طرف مقابل هر حدود ۲۰۰ میلی‌ثانیه) تنظیم می‌شود و با افت تصادفی عقب
  نمی‌کشد؛ سقف‌های سخت (بایت و بسته بر ثانیه) بالای آن می‌ماند.
- **بافر ترتیب**: گیرنده فریم‌های جابه‌جا را مدت کوتاه و تطبیقی نگه می‌دارد تا kcp فقط
  افت واقعی را دوباره بفرستد.
- **FEC تطبیقی**: Reed–Solomon فقط وقتی افت گزارش شود (زیر ۰٫۵٪ هیچ؛ بعد حدود دو برابر
  نرخ افت؛ حداکثر ۴ فریم parity برای هر ۱۰ فریم).
- **آماده‌باش**: پروب با فاصلهٔ تصادفی؛ در آماده‌باش هر ۵ تا ۶۰ ثانیه یک پروب، تا جابه‌جایی
  بدون هندشیک تازه و فوری باشد. در آماده‌باش گزارش دریافت هم خاموش می‌شود تا لینک بیکار
  تقریباً ساکت بماند.
- **kcp زیر دست**: هر دو سر شناسهٔ conversation مربوط به kcp را از شناسهٔ جلسه می‌سازند،
  پس روی سیم حمل نمی‌شود. پاسخ‌دهنده (طرفی که فقط گوش می‌دهد و استریم باز می‌کند) به‌محض
  تأیید جلسه یک بستهٔ پنجرهٔ ساختگی kcp تزریق می‌کند تا listener او conversation را پیش
  از اولین بایت آغازگر بپذیرد — بدون آن، طرف مرز هرگز اول قابل‌دسترسی نمی‌شد. dvx پنجرهٔ
  ارسال kcp را هم هدایت می‌کند تا kcp کم در پرواز نگه دارد و زمان‌بند «زودترین رسیدن»
  (نه kcp) پخش بایت‌ها روی حامل‌ها را تعیین کند، و fast-resend از جابه‌جایی ترتیب بین
  حامل‌ها مصون بماند که پیش‌تر پل را بی‌دلیل به ارسال دوباره وامی‌داشت.

## Dunvex Nox — تونل مرزی

جهت همان پل است: رلهٔ داخل گوش می‌دهد و سرور خارج وصل می‌شود. حامل‌های پل بدون تغییر
زیر Nox کار می‌کنند (همان قرارداد شش‌متدی) و حامل‌های تازهٔ shutdown-relays هم کار
خواهند کرد. پیش‌فرض ICMP: حداکثر ۴۵ هزار بسته و ۲۷ مگابایت در ثانیه. افزوده‌ها نسبت به
پل: ترکیب حامل‌ها، نرخ‌دهی از تحویل واقعی، بافر ترتیب، FEC تطبیقی، رازداری پیشرو، پد
و زمان‌بندی تصادفی هر نصب، سقف بسته بر ثانیه، آماده‌باش داغ. رله برای هر لینک بین
`bridge` (نسخهٔ ۱) و `nox` (نسخهٔ ۲) انتخاب می‌کند تا دو سر جدا ارتقا یابند.

حامل WebRTC (کانال داده، برای Bale Meet، بتا) هم مالِ shutdown-relays است؛ Nox وقتی
signaler داشته باشد روی همان سوار می‌شود، نه حاملِ خودش. **افزوده نشد**: رله از طریق
یک محصول Google (وب‌اپ Apps Script یا مشابه)؛ Google از ۲۰۱۸ domain fronting را بست و
استفاده از سرویس Google به‌عنوان پراکسی ترافیک خلاف قوانینش است و حساب را می‌بندد، پس
Nox از آن استفاده نمی‌کند.

## Dunvex Velox — موتور روزهای عادی

جهت برعکس است: رلهٔ داخل وصل می‌شود و سرور خارج گوش می‌دهد. هر لینک Velox چند
**endpoint** (IP خارجی) دارد و روی هرکدام دو حامل:

- **`vudp`**: دیتاگرام به پورتی که هر ۲۰ تا ۶۰ ثانیه در مجموعهٔ پورت‌های همان سرور
  عوض می‌شود، از پورت مبدأ تازه.
- **`vtls`**: TCP که برای همه شبیه TLS 1.3 است: ClientHello شبیه Chrome (GREASE، ترتیب
  تصادفی افزونه‌ها، key share واقعی X25519MLKEM768، ECH GREASE) که session IDاش با کلید
  ECDH مهر شده است. اتصال احراز‌نشده — پروبر، اسکنر، بازپخش — بایت‌به‌بایت به یک سایت
  واقعی (`dest`) وصل می‌شود و گواهی واقعی همان سایت را می‌بیند. اتصال احراز‌شده
  ServerHello و رکوردهای application-data می‌گیرد که اندازهٔ اولشان از جدول هر سرور
  می‌آید. داخلش TLS واقعی اجرا نمی‌شود، پس هندشیک TLS درون TLS وجود ندارد.

همهٔ حامل‌های همهٔ IPها با هم ترکیب می‌شوند، پس هر IP فقط سهم خودش را می‌برد. هر IP
بودجه دارد (پیش‌فرض ۴۰ گیگ در ۹۶ ساعت، زیر حدود ۵۰ گیگ در چهار روز که IPهای ریلیتی را
سوزاند)؛ IP کم‌مصرف‌تر ترجیح دارد و IPی که بودجه‌اش تمام شود استراحت می‌کند. وقتی UDP
محدود شود TCP خودکار جای آن را می‌گیرد. پورت‌ها، اندازه‌ها، جدول رکوردها، short ID و
زمان پروب از کلید هر سرور ساخته می‌شود.

## Dunvex Lynx — وضعیت‌ها و جابه‌جایی

Lynx خودش شبکه را پروب نمی‌کند: رله آشکارساز قطعی دارد (کار shutdown-relays) و
موتورها هر حامل را اندازه می‌گیرند؛ Lynx این دو را ترکیب و تصمیم می‌گیرد. رفتن به سطح
بدتر با دو تأیید پشت‌سرهم (حدود ۱۰ ثانیه)، برگشت به سطح بهتر با یک دقیقه شواهد خوب،
و بعد از هر جابه‌جایی دست‌کم ۳۰ ثانیه ثبات. موتور ناموفق با فاصلهٔ نمایی تا ۵ دقیقه
دوباره آزموده می‌شود. عادی و حجمی: Velox و Nox در آماده‌باش؛ سفیدفهرست، فقط‌پینگ و
فقط‌DNS: Nox با حامل‌هایی که کار می‌کنند؛ قطع: Nox تلاش را ادامه می‌دهد. رله استریم را
از **router** در Lynx می‌خواهد که اگر موتور انتخابی شکست بخورد فوراً سراغ موتور سالم
دیگر می‌رود.

## فاز ۳: اپ Dunvex (فقط طرح)

گوشی می‌تواند مستقیماً Velox (vtls و vudp تا رله) و حامل‌های DNS و CDN در Nox را صحبت
کند. این به اپ Dunvex برای اندروید و iOS نیاز دارد؛ پروتکل آماده است، اپ ساخته نشده و
تصمیمش با کاربر است.

## ورودی‌های کاربری Velox و Nox (فاز ۳)

فاز ۳ به اپ Dunvex روی گوشی اجازه می‌دهد مستقیماً با یک نود یا رله Velox (و بعدها
Nox) صحبت کند، به‌جای اینکه Dunvex Core فقط بایت‌ها را میان دو سروری که خودمان داریم
جابه‌جا کند. این بخش قراردادی است که سه نشست بر اساسش می‌سازند.

سه سمت، سه مالک:

- **سمت سرور (این کار).** یک *ورودی کاربری* Velox یا Nox: سروری در `core/velox` یا
  `core/nox` که اپِ کاربر مستقیم با آن تماس می‌گیرد. این یک ورودی دیگر در همان مدل
  ورودیِ نود/رلهٔ موجود است (`internal/node`، `internal/relay`، `store.Inbound`) —
  شمارنده‌های ترافیک خودش، فهرست‌شده در `InboundIDs` کاربر مثل هر پروتکل دیگر — به‌علاوهٔ
  مدیریت ادمین در پنل (نوع ورودی، ساخت کلید، پورت‌ها) و تابعی سمت سرور که برای یک
  کاربر دادهٔ ورودیِ موردنیاز امیتر را برمی‌گرداند.
- **امیتر پنل (emitter)** — نشست app-ui (`docs/APP.md`): ورودی را در قالب اشتراکِ خودِ
  اپ منتشر می‌کند.
- **تجزیه‌گر کلاینت** — نشست app-core (`clients/core/API.md`): ورودی را می‌خواند و جلسه
  را باز می‌کند.

### اعتبارنامهٔ هر کاربر

امروز ورودی Velox فقط `psk` و `serverPub` مشترکِ سرور را حمل می‌کند، پس همهٔ کاربران
یک کلید مشترک دارند: پنل نمی‌تواند یک کاربر را باطل کند، محدودیت‌هایش را اعمال کند یا
ترافیکش را نسبت دهد. `psk` همچنان کلید پوششِ مشترکِ نقطهٔ پایانی می‌ماند — نقطهٔ پایانی
را یکدست می‌کند و رازِ کاربر نیست. یک اعتبارنامهٔ هر کاربر اضافه می‌کنیم:

- **`userKey`** — رازی برای هر کاربر (base64) که پنل برای هر کاربر صادر و ذخیره می‌کند
  (همان‌طور که امروز `uuid` در VLESS یا گذرواژه در Trojan)، و در ورودی Velox (و بعدها
  Nox) حمل می‌شود. اپ آن را **درونِ** جلسهٔ dvxِ برقرار و رمزشده ارائه می‌دهد (روی اولین
  استریم، همان‌طور که Trojan گذرواژه‌اش را می‌فرستد)؛ سرور آن را با مخزن کاربران بررسی
  می‌کند، جلسه را به آن کاربر نسبت می‌دهد، محدودیت‌های حجم/دستگاه/انقضای آن کاربر را
  اعمال می‌کند، و با غیرفعال‌کردن کاربر یا چرخاندن کلید باطلش می‌کند. کلید برای اپ مات
  است؛ اپ تنها آن را حمل و ارائه می‌کند. یک `userKey` برای هر کاربر همهٔ ورودی‌های
  Velox/Nox آن کاربر را پوشش می‌دهد.

رد کردن در دو لایهٔ جداگانه رخ می‌دهد. **پیش از** هندشیک dvx، پروبی که مسیر PSK را رد
نکند هرگز جلسه نمی‌شود و سایت واقعی (decoy) می‌گیرد — همان کاری که vtls امروز می‌کند.
**پس از** هندشیک، جلسه دیگر dvx است و دیگر نمی‌توان سایت واقعی به آن داد، پس یک
`userKey` که غایب، بدشکل، باطل یا فراتر از حد باشد با بستن جلسه پس از یک تأخیر کوتاه و
تصادفی و بی‌هیچ پاسخی رد می‌شود — پروب‌کننده نمی‌تواند کلید اشتباه را از پورت مرده
تشخیص دهد.

یک تهدید هست که `userKey` نمی‌بنددش: هر مشترکِ یک سرور `psk` و `serverPub` آن را دارد،
پس مشترکی که خصمانه شود می‌تواند تأیید کند آن نقطهٔ پایانی Dunvex صحبت می‌کند — همان
افشایی که کلید عمومی Reality دارد. `userKey` ابطال، محدودیت هر کاربر و نسبت‌دادن را حل
می‌کند، نه این را. راه‌کارهای کاهش (چرخاندن `psk`، یا `psk` برای هر گروه تا نشت به یک
گروه محدود شود) کار بعدی‌اند، نه فاز ۳.

قالب ورودی (Velox)، یک فیلد به قالب app-core اضافه می‌شود:

    {"key":"…","name":"Velox","velox":{"psk":"…","serverPub":"…",
     "serverName":"…","userKey":"…","endpoints":[{"ip":"…","udpLo":0,
     "udpHi":0,"udpPorts":0,"tlsPort":0}]}}

تابع دادهٔ ورودیِ سمت سرور یک بار برای هر (ورودی، کاربر) صدا زده می‌شود. امیتر همین
حالا روی ورودی‌های یک کاربر و گونه‌های رله‌شان حلقه می‌زند؛ برای یک ورودی Velox این
تابع را برای `{psk, serverPub, serverName, userKey, endpoints[]}` صدا می‌زند و
فیلدهای مشترک (`key`، `group`، `family`، `country`، `emergency`) را مثل بقیهٔ انواع پر
می‌کند — ورودی Velox یک مدخل دیگر در `InboundIDs` کاربر است. امضای دقیق Go با نشست
app-ui توافق می‌شود.

### ترتیب و قاعدهٔ جفت‌شدن

- **اول ورودی کاربری Velox** — اپ همین حالا کلاینت Velox دارد.
- **ورودی سروری Nox** همین حالا ساخته می‌شود (پریست کاربری نیست، پس قاعدهٔ «اپ کلاینت
  Nox ندارد» آن را مسدود نمی‌کند)، اما **هیچ پریست کاربری Nox** تا وقتی کلاینت Nox
  نشست app-core برسد منتشر نمی‌شود — این دو در یک بسته با هم بیرون می‌آیند.

### بستهٔ اضطراری

حامل Nox روی DNS یا ICMP یک مسیر زمان قطعی است، پس هر پیکربندی فاز ۳ که برای قطعی در
نظر گرفته شده بستهٔ اضطراری را (`internal/server/emergency*.go`، `docs/EMERGENCY.md`،
انگلیسی و فارسی) در همان تغییر به‌روز می‌کند.

### پروفایل‌های کشور

اینجا تعریف نمی‌شوند؛ کار regions مالکشان است (`docs/COUNTRIES.md`). به‌محض اینکه این
ورودی‌ها وجود داشته باشند، جدولِ «چه چیزی کجا کار می‌کند»ِ آن باید فهرستشان کند.

## آزمون‌ها

آزمون Go برای هر بسته (هندشیک، رکورد، زمان‌بند، بافر ترتیب، FEC، بودجه، حامل vtls و
هر گذار Lynx)، خودآزمایی تشخیص (`core/selftest`)، و آزمایشگاه namespace در WSL روی یک
جفت `veth` واقعی با `tc netem` و قواعد nftables که حجم ثابتی را از یک forwardِ Nox زیر
چند شرط مرزی عبور می‌دهد. هیچ کد شخص ثالثی بدون اجازهٔ کاربر ساخته یا اجرا نشد و هیچ
چیز به سرورهای تولید دست نزد.

## نتایج آزمایشگاه

دو نوع آزمون، هر دو صادق دربارهٔ آنچه ثابت می‌کنند. هیچ‌کدام به سرور تولید یا حامل
واقعی دست نزدند؛ لایهٔ `dvx` و Nox را می‌سنجند، نه خود مرز را.

**آزمایشگاه درون‌حافظه (Go، لولهٔ loopback با تأخیر/افت/سقف تزریقی).** زمان‌بند و FEC را
از هر NIC واقعی جدا می‌کند. دو لینک *مستقل* ۱٫۵ مگابایت/ثانیه با ترکیب به ۲٫۰ تا ۲٫۳۶
رسیدند — سودِ ترکیب، که فقط وقتی لینک‌ها واقعاً جدا باشند دیده می‌شود. با ۵٪ افت، جفت
باز هم حدود ۱٫۷ مگابایت/ثانیه برد، جایی که یک جریان مرتب تنها فرومی‌پاشد. سقف سخت هر
حامل روی ۰٫۹۶ نگه داشت. با کشتن حامل فعال وسط جریان، حامل آماده‌باش در حدود ۳٫۲ ثانیه
استریم را گرفت.

**آزمایشگاه netns در WSL (`veth` واقعی، `tc netem`، nftables).** یک رله (پاسخ‌دهندهٔ
Nox) در یک namespace و سرور خارج (آغازگر Nox) در دیگری، حجم ثابتی از forward کشیده و
زمان گرفته شد:

| سناریو | حامل‌ها | netem | گذردهی |
|---|---|---|---|
| پایه | ۱ × UDP | ۲۰ms | ۷٫۶۹ مگابایت/ث |
| ترکیب | ۲ × UDP | ۲۰ms | ۷٫۶۵ مگابایت/ث |
| پرافت | ۲ × UDP | ۳۰ms + ۵٪ افت | ۰٫۶۳ مگابایت/ث |
| ترکیبی | UDP + ICMP | ۲۰ms | ۶٫۷۹ مگابایت/ث |
| فقط پینگ | فقط ICMP | ۲۰ms | ۴٫۵۳ مگابایت/ث |

دو نکتهٔ صادقانه. دو namespace یک لینک فیزیکی *واحد* دارند، پس دو حامل ترکیب‌شده روی
یک سیم سوارند — عدد پایه و ترکیب برابرند چون راه دومی برای بردن نیست؛ سود گذردهیِ ترکیب
همان عدد لینک‌مستقلِ آزمایشگاه درون‌حافظه است، و ارزشش اینجا failover و پخش بار است نه
سرعت. و ردیف پرافت (۰٫۶۳ روی یک سیم مشترک با ۳۰ms و ۵٪ افت) باز هم از یک جریان TCP تنها
(حدود ۰٫۱۳ تا ۰٫۲ با همان افت، طبق فرمول Mathis) بهتر است — FEC و بافر ترتیب جای خود
را ثابت می‌کنند. ICMP تنها با ۴٫۵۳ مگابایت/ثانیه نشان می‌دهد حامل ICMP شکل‌دهی‌شده سر
تا سر کار می‌کند.

آنچه هنوز آزموده **نشده**: حامل واقعی روبه‌روی مرز واقعی، اتصال کامل رله/نود (Lynx با
آشکارساز قطعی زنده، انتخاب موتور هر لینک)، و رفتار بلندمدت بودجهٔ IP. اینها به آزمون
زندهٔ فهرست‌شده برای کاربر نیاز دارند.

## کشورهای دیگر جز ایران (برای ساختن)

Velox، Nox و Lynx روی مرز ایران تنظیم شده‌اند: سقف‌های پیش‌فرض Nox از گزارش‌های میدانی آن‌جاست، سهمیهٔ نشانی‌های
Velox از نشانی‌های Reality که آن‌جا سوختند، و Lynx اپ سایت‌های ایرانی را می‌سنجد. پنل حالا هر کشوری را که پروفایل
دارد سرویس می‌دهد ([COUNTRIES.md](COUNTRIES.md)) و هر رله کشورش را می‌داند. در پایین آمده که هر هسته از پروفایل‌ها
چه باید بگیرد. **هیچ‌کدام هنوز ساخته نشده**؛ این فهرست کار هسته است.

**کشور را پایین بفرستید.** پنل کشور رله (`region` آن) را با هر پیوندی که برپا می‌کند می‌فرستد و اشتراک اپ کشور کاربر
را؛ Velox و Nox پروفایل هر کشور را از آن برمی‌دارند و کشوری که پروفایل ندارد پیش‌فرض‌های امروز (ایران) را نگه می‌دارد.

| کشور | Velox | Nox | Lynx |
|---|---|---|---|
| ایران | پیش‌فرض‌های امروز: `dest` روی دامنهٔ خود سرور، ۴۰ گیگ در ۹۶ ساعت برای هر نشانی، vudp و vtls | سقف‌های امروز: ICMP حداکثر ۲۷ مگابایت و ۴۵ هزار بسته در ثانیه؛ TLS-CDN فقط با ECH | سایت‌های پروفایل |
| چین | فقط vtls تا وقتی اندازه گرفته شود: دیوار آتشین بستهٔ اولِ کاملاً رمزشده را بی‌صدا می‌بندد و رفتارش با UDP تصادفی سنجیده نشده؛ `dest` روی دامنهٔ خود سرور (SNI را با DNS می‌سنجد)؛ پورت‌هایی جز ۴۴۳ در مجموعه (کل ۴۴۳ در ۲۹ مرداد ۱۴۰۴، ۷۴ دقیقه ریست شد) | قطعی‌ای دیده نشده: لازم نیست | GitHub، کلادفلر، Python و Debian در خارج؛ Baidu، QQ، Taobao و gov.cn در داخل |
| روسیه | TCP به هاستینگ خارجی بعد از حدود ۱۶ کیلوبایت متوقف می‌شود: اتصال‌های vtls را زیر آن نگه دارید و پخش کنید، یا به رله‌ای در خود روسیه وصل شوید؛ افزونهٔ ECH GREASE را بردارید (ECH آن‌جا از آبان ۱۴۰۳ بسته است و این‌که GREASE هم گیر می‌افتد سنجیده نشده)؛ نام‌های لیست سفید (`vk.com`، `ya.ru`، `www.gosuslugi.ru`) فقط از رله‌ای در خود روسیه `dest` شوند | قطعی با لیست سفید: از راه آن‌چه در لیست سفید می‌ماند (رله‌ای در خود روسیه، DNS از حل‌کننده‌های روسی) | سایت‌های پروفایل |
| ترکمنستان | نقطه‌های پایانی زیاد و چرخش سریع (بازه‌های کامل شرکت‌ها و CDN‌ها بسته‌اند) | — | سایت‌های پروفایل |
| بلاروس | چرخش (نشانی‌ها و پورت‌های وی‌پی‌ان‌های شناخته‌شده دور انتخابات ۱۴۰۳ بسته شد) | حامل‌های قطعی، مثل ایران | سایت‌های پروفایل |
| قزاقستان | `dest` هرگز نامی نباشد که OONI شنودش را دیده؛ اگر fallback با گواهی‌ای جز گواهی `dest` جواب داد، جعبهٔ شنود در کار است: حامل را همان دم مرده حساب کنید | — | سایت‌های پروفایل |
| امارات، عربستان، قطر، عمان، مصر | اول vtls: بستن تماس اینترنتی در این کشورها به جریان‌های UDP نگاه می‌کند و رفتارش با vudp سنجیده نشده | — | سایت‌های پروفایل |
| پاکستان، ترکیه، ویتنام، ونزوئلا | `dest` هرگز نام سکویی بسته (ایکس، تلگرام…) نباشد | ونزوئلا: حامل‌های DNS از حل‌کننده‌های اپراتورها، نه حل‌کننده‌های عمومی (۳۲ تایشان دی ۱۴۰۳ بسته شد) | سایت‌های پروفایل |
| میانمار، ازبکستان، کوبا، اتیوپی | پیش‌فرض‌ها | قطعی‌های منطقه‌ای و سراسری: حامل‌های قطعی، با سقف‌هایی که اول آن‌جا اندازه گرفته شود (هیچ‌کدام معلوم نیست) | سایت‌های پروفایل |

نشانی‌های Lynx از راه اشتراک به اپ می‌رسد (`lynx.probes` در قالب اشتراک خود اپ)، پس پنل فقط باید آن‌ها را از کشور
کاربر پر کند (`regions.Profile.Probes()`)؛ خود Lynx عوض نمی‌شود.

## محدودیت‌ها

تقلید ClientHello فقط به خوبی الگوی آن است؛ حامل‌های دیتاگرام عمداً تصادفی‌اند؛ بودجه
سوختن IP را کند می‌کند نه غیرممکن؛ و در قطع کامل هیچ چیز کار نمی‌کند.
