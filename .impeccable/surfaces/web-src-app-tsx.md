---
version: 1
slug: "web-src-app-tsx"
primary_target: "web/src/App.tsx"
related_targets: ["web/src/pages/Overview.tsx","web/src/pages/Mission.tsx","web/src/components/scene/Scene.tsx"]
---

# Dunvex admin panel

Scope: the whole operator panel (login, overview, users, protocols, servers, network, sales, reports, settings) and mission control. Mode: Operate. The overview's first screen and mission control carry the brand at full finish (the owner asked for a "very special, luxurious, detail-rich" panel with more visual displays around the live map).

Audience: VPN operators and resellers, Persian-first (English by switch), on a desktop or a phone, sometimes a big monitor. Job: see the whole network at a glance, act on a user or a server in one or two taps, watch quality from inside Iran, and run sales and support. Constraints: React 18 + Tailwind 4 built into the Go binary; every number and place from the server, nothing sampled or invented in release builds; reduced motion honoured (system and the panel's own switch); off-screen views stop their animation; the light and OLED themes keep the same geometry and identity.

Approved by the owner (Codex design review, 2 Dec 2026): the first page is the live scene; a 3D globe beside the 2D map; shared selection across the map, globe and an equipment rack of servers and relays; mission control for a big screen with presets; an operator × server quality table from real probe data; a live event strip that moves the scene; a traffic distribution view; a time replay of the network from hourly snapshots; role-based typography; one card family and one design document; light and OLED themes in the same family.

## Direction contract

THESIS: The network as one live instrument. The overview opens on a scene, not a grid of cards: the stage in the middle (the live map, the globe or the equipment rack), the readouts above it, the selected server's resources and the quality from inside Iran beside it, live traffic and events under it; one selection lights the same server, user, network or place in every view. It refuses the uniform card grid and the protocol rack as the first thing seen.

OWN-WORLD: Signal Console as DESIGN.md defines it, with the Reserve finish: anodized graphite ground, machined panels with the platinum top light, one action blue, LEDs that always carry a word, 10- and 20-cell segment meters, printed mono capitals for Latin labels only, Persian digits; Vazirmatn for Persian text and labels, Estedad for titles and figures, Geist for Latin, JetBrains Mono for technical values; Persian never below 13px. Server pins keep their own colours on the map, globe and rack; protocol families keep theirs. The equipment rack's units wear the same brushed graphite as the customer's membership plate (scripts/platebrush), so plate, server and scene read as one family.

STORY: The operator sees at once who is online, the rates now, today and the month; where users connect from and which server each reaches; whether any server is hot or unreachable and whether lines are blocked from inside Iran. They pick a server (on the map, the globe, the rack, the resources list or an event) and every view follows it; they open the quality table to see each network against each server; they put mission control on a big screen in the layout the moment needs.

FIRST VIEWPORT: Desktop (1280px and wider): page head (title, server address, the all-good or issues badge, Customize, New user), then the readout rail of six (online now of all users, download now, upload now, today, this month, devices), then three columns: resources (start side, about 260px), the stage (about 520px tall: Map, Globe, Equipment tabs, the selection chip, LIVE, the mission control entry), quality (end side, about 280px); under them live traffic and the event strip. Phones: the rail in two columns, the stage, then resources and quality, then traffic and events.

FORM: seed: none (pinned) "the review's eight upgrades: command room with a network globe; three coordinated views (earth, routes, equipment) with one selection; a visual rack of servers and relays; a quality table of routes and operators; network replay; traffic distribution; a live event strip that focuses the scene; an exhibition layout for big monitors". Signature interaction: shared selection: one thing selected lights in every view, the map glides and the globe turns to it, the rack and the quality panel follow. Motion grammar: arcs draw once and packets ride them, the globe turns slowly until something is chosen, trunks of busy relays carry a moving light; reduced motion shows the still end state, and nothing animates off screen.

FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance
