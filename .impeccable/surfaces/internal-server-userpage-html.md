---
version: 1
slug: "internal-server-userpage-html"
primary_target: "internal/server/userpage.html"
related_targets: ["internal/server/sub.go","internal/server/userpage_data.go"]
---

# Subscription page (the customer's own page)

Scope: internal/server/userpage.html and its data (sub.go subPage, userpage_data.go, userpage_lang.go, the per-subscription live feed). Visitor mode: Operate, with the brand at full finish (the owner asked for "فوق لاکچری و زیبا").

Audience: the end user of a subscription, usually on a phone in Iran, sometimes on a desktop; Persian first, English by switch. Job: know how much data and time is left, connect (add to an app), pick a working line, see their own connections and use, renew, ask support. Constraints: one HTML template served by the Go binary, no CDN, no framework; only this subscription's own data on the page; reduced motion honoured; works on slow networks.

Approved by the owner (Codex design review, 2 Dec 2026): multi-column desktop with a membership card, a config gallery, a live personal map with "my connections", a rich usage view and a more cinematic connect guide.

## Direction contract

THESIS: A private line, not a settings page. The page is one personal instrument: a machined membership plate that owns the numbers, beside a live map of the visitor's own routes; everything else racks below it as quieter modules. It refuses the narrow column of identical cards and the 32-row config list.

OWN-WORLD: Signal Console as DESIGN.md defines it: anodized graphite ground, machined panels with the platinum top light, one action blue (the owner's accent), LEDs that always carry a word, 20-cell segment meters, printed mono capitals for Latin labels only, Persian digits. The plate is brushed graphite with a platinum bevel, the DV emblem engraved, a pointer-following sheen. Protocol families keep their line colours (Reality red, CDN blue, UDP amber, classic green) as a thin rail on each line card.

STORY: In one glance the visitor knows data left, days left and whether they are online and from where. They act: add the subscription to the recommended app or copy it. Then they choose a line from cards that say protocol, server and country, path and why it is recommended for their network; they see their week and month of use and when data would run out; they renew or write to support on the same page.

FIRST VIEWPORT: Desktop (1100px and wider, content up to 1240px): a slim top bar (emblem, title, language). Row one: the membership plate at the start side, about 40% wide, with status LED and word, remaining data as the largest figure (Estedad, ~56px), days on a time arc, the 20-cell meter, plan and member-since, and under it the primary action "Add to <app>" with copy and QR; at the end side the live map, about 60% wide and ~400px tall, the visitor's places, their servers and routes with packets, a LIVE label and "updated n seconds ago". Phones: plate, primary action, map, then the rest.

FORM: seed: none (pinned) "اول | نقشه و مسیر اتصال شخصی | کارت عضویت Dunvex · دوم | نمایشگر مصرف و پیش‌بینی | اتصال‌های من · سوم | گالری کانفیگ‌ها و مسیرهای پیشنهادی | راهنمای اتصال و برنامه‌ها · چهارم | تاریخچهٔ اشتراک و تمدید | پشتیبانی". Signature interaction: shared selection: choosing a connection or a line card lights its route and server on the map, and the map's selection highlights the card. Motion grammar: the plate powers on (LED flicker, figures count up, meter cells light in order), routes draw once then packets ride them, panels rise in reading order once; reduced motion shows the end state.

FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance
