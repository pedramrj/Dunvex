# Other servers (nodes)

One panel runs protocols on several servers. Under **Servers › Add server**, name the server and press **Make the
install command**; run that one command on the new server:

```bash
bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh) node dvxjoin1.…
```

The server installs and adds itself: the dialog sees it arrive. Each protocol then runs on the server you pick; users
get one subscription with every server, and their usage, devices and limits are counted in one place. A node can also
be a relay in front of another server: see [RELAY.md](RELAY.md).

## Through any firewall: the node's link (v1.44)

The panel used to reach each node on its agent port (62050), so a data centre whose firewall let only web ports in
(many do, and Iranian ones from abroad as a rule) left the panel waiting until "pairing failed ... context deadline
exceeded". Now every node keeps a **link** open to the panel: it dials out, to the address admins open the panel at
(and the panel server's own IP first, past a CDN), and the panel sends all its calls through that connection. Outgoing
connections are what every data centre lets through, so no port has to be open on a node, and a node behind NAT works
too. The agent port still answers when it can be reached; the link is used while it is up.

The link only carries bytes. Inside it every call is the same mutual TLS as before, both certificates pinned: the node
answers only its panel's certificate, the panel accepts only the node's. A join code is good once, for 24 hours (closing
the dialog takes it back); the panel keeps only its hash, and a joining server shows its code only inside a stream the
panel's pinned certificate opened, so someone in the middle of the link learns nothing. The panel logs every server that
joins, with where it came from. A server card shows **Linked** while its link is up.

Servers added the old way (`… install.sh node`, then the token under *Add with a token*) learn the panel's address with
the panel's next push and open their link too, once they run v1.44.

## A domain and a real certificate (v1.18)

Without a domain a node serves its TLS protocols (Hysteria2, TUIC, TrustTunnel…) with a self-signed certificate
that the links pin. With a domain it gets a real one, made for the same key
([what goes on and what needs an update](DOMAINS.md#when-the-certificate-changes)):

1. Point an `A` record of the domain (for example `de.example.com`) to the node's IP. In Cloudflare keep it
   **DNS only** (grey cloud).
2. Keep port 80 free on the node: Let's Encrypt checks the domain there.
3. On the **Servers** page press the globe on the node's card (or fill **Domain** when adding it) and save.

The node asks Let's Encrypt for the certificate (with the email from **Settings**), uses it for its protocols and
renews it a month before it expires. Its card shows the certificate and its expiry, or why there is none yet; a
failed attempt is tried again an hour later (Let's Encrypt limits failed checks).

With the domain set:

- **NaiveProxy and the CDN protocols** (XHTTP, WebSocket, HTTPUpgrade and gRPC over TLS, Trojan and VMess over
  WebSocket) can run on the node.
- Its TLS protocols use the domain as their server name, and once the certificate is there links stop pinning a
  certificate: apps check it like any website's. A changed domain moves the protocols that used the old one.

The panel's own Let's Encrypt certificate (**Settings › Certificate**) is renewed the same way now, and the panel and
its protocols pick up the new one without a restart.

### More names for a server (v1.41)

The same dialog takes more names on the node's address, each with configs on or off and an optional label:

- **Direct**: a copy of every protocol of the node at that name (TLS protocols keep the node's own domain as their
  server name, so its certificate still matches).
- **CDN**: the node's CDN protocols through the name, which Cloudflare proxies (orange cloud, SSL on Full). Until
  now the CDN configs worked only on the panel's own server; this brings them to every node. Through the CDN the
  links check Cloudflare's certificate, never the node's.

**Configs only through the names** leaves out the configs with the node's bare address. Every name shows its DNS state;
**Add in Cloudflare** makes its record (proxied for a CDN name). `PUT /nodes/{id}/names` saves the names
(`{"names":[{"name":"…","role":"direct|cdn","label":"…","configs":true}],"namesOnly":false}`), `POST /nodes/{id}/point`
makes one record (`{"name":"…","replace":false}`).

## Updates, every night or in one click (v1.18)

Every night at 4 the panel brings itself and all its servers to the newest release ([UPDATES.md](UPDATES.md)). To have
it at once, press **Update** on a node's card, or **Update now** above the cards for all of them. The panel sends its
own binary over the pinned link when the node runs on the same system (so nodes that cannot reach GitHub, like relays
in Iran, update too); otherwise the node downloads the panel's release from GitHub, or gets it from the panel where
that fails. Either way the signed list of the release has to vouch for it.

The node runs the new binary once to check that it works on that server and is the version asked for, swaps it in,
and restarts (a few seconds). Where its configs do not answer again, the version before it comes back. A node newer
than the panel is never downgraded.

Nodes older than v1.18 cannot take updates from the panel yet: update them once on the server itself
(`dunvex update`, then `systemctl restart dunvex`).

### Not up to date, and everything at once (v1.40.1)

The panel looks up the newest Dunvex release every few hours (**Check for updates** looks now). The Servers page
says above the cards how many servers are behind, every server (this one included) carries **Not up to date** or
**Up to date** beside its version, and the Servers item in the menu shows the count.

**Update now** brings everything to the newest release: when this server is behind it updates first (a
backup, the new binary, a restart), and once it works and the other servers answer again it brings each of them to
its new version by itself (one line in the events says how it went). When this server is already current it updates the
others at once. A node that runs the panel's version while a newer release exists waits for the panel, and its card says so.

## The clock

Each node keeps its own clock right where NTP is blocked, from the time well-known HTTPS sites give, and reports it to
the panel: the Servers page shows how far off it is and where its time comes from, and warns from two seconds off. See
[CLOCK.md](CLOCK.md).

## API

`POST /nodes` and `PUT /nodes/{id}` take `"domain"` (`""` removes it). `POST /nodes/{id}/update` updates one node,
`POST /nodes/update` every node that is behind. A node's view has `domain`, `realCert` and `update` (`via`:
`panel` or `github`; `newer`; `reason` when it cannot be updated from the panel); its status has `domain`,
`realCert`, `certExpiry`, `certError`, `os`, `arch` and `clock` ([CLOCK.md](CLOCK.md)).
