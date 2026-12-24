---
name: Dunvex Signal Console
description: A VPN panel drawn like a precision studio console - anodized graphite, machined panels, LEDs that always carry a word, one action blue.
mode: operate
themes: [console, oled, light, system]
colors:
  bg: "#08090b"
  rail: "#060708"
  surface: "#121317"
  surface-2: "#17191d"
  surface-3: "#1d2025"
  border: "#22252b"
  border-2: "#2d3138"
  text: "#ece9e2"
  text-2: "#aaa69c"
  text-3: "#8a867d"
  action: "#2f6af0"
  led-blue: "#3d8bff"
  ok: "#3ad48a"
  warn: "#ffb23f"
  bad: "#ff4f5e"
  pause: "#a48bff"
  cyan: "#24cfd2"
  platinum: "#cdd2da"
  plate-ink: "#d9d6ce"
  plate-ink-3: "#a3a096"
  plate-tick: "#e6e8ec"
  plate-sheen: "#a8badc"
  line-reality: "#ff5a66"
  line-cdn: "#3d8bff"
  line-udp: "#ffb23f"
  line-classic: "#3ad48a"
  pin-1: "#3d8bff"
  pin-2: "#24cfd2"
  pin-3: "#a48bff"
  pin-4: "#3ad48a"
  pin-5: "#ff8fb1"
  pin-6: "#f2c94c"
  viz-1: "#3987e5"
  viz-2: "#d95926"
  viz-3: "#199e70"
  viz-4: "#c98500"
  viz-5: "#d55181"
  viz-6: "#9085e9"
  oled-bg: "#000000"
  oled-surface: "#0c0d0f"
  light-bg: "#eeeff1"
  light-surface: "#ffffff"
  light-text: "#16171a"
  light-action: "#2a5fd8"
typography:
  title:
    fontFamily: "DVX Estedad, DVX Geist, system-ui, sans-serif"
    fontSize: "28px"
    fontWeight: 600
    lineHeight: 1.25
  figure:
    fontFamily: "DVX Estedad, DVX Geist, system-ui, sans-serif"
    fontSize: "26px"
    fontWeight: 400
    lineHeight: 1.1
  figure-plate:
    fontFamily: "DVX Estedad, DVX Geist, system-ui, sans-serif"
    fontSize: "56px"
    fontWeight: 400
    lineHeight: 1
  body:
    fontFamily: "DVX Vazirmatn, DVX Geist, system-ui, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.7
  label:
    fontFamily: "DVX Vazirmatn, DVX Geist, system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 500
    lineHeight: 1.5
  printed:
    fontFamily: "DVX Mono, ui-monospace, monospace"
    fontSize: "10.5px"
    fontWeight: 500
    letterSpacing: "0.14em"
  mono:
    fontFamily: "DVX Mono, ui-monospace, monospace"
    fontSize: "12px"
    fontWeight: 400
  page-body:
    fontFamily: "DVX Vazirmatn, DVX Geist, system-ui, sans-serif"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.8
  page-heading:
    fontFamily: "DVX Vazirmatn, DVX Geist, system-ui, sans-serif"
    fontSize: "16.5px"
    fontWeight: 600
    lineHeight: 1.45
  page-title:
    fontFamily: "DVX Vazirmatn, DVX Geist, system-ui, sans-serif"
    fontSize: "18px"
    fontWeight: 600
    lineHeight: 1.45
  page-name:
    fontFamily: "DVX Vazirmatn, DVX Geist, system-ui, sans-serif"
    fontSize: "15.5px"
    fontWeight: 600
    lineHeight: 1.45
  figure-word:
    fontFamily: "DVX Estedad, DVX Geist, system-ui, sans-serif"
    fontSize: "34px"
    fontWeight: 400
    lineHeight: 1
  figure-plate-compact:
    fontFamily: "DVX Estedad, DVX Geist, system-ui, sans-serif"
    fontSize: "46px"
    fontWeight: 400
    lineHeight: 1
  dial:
    fontFamily: "DVX Estedad, DVX Geist, system-ui, sans-serif"
    fontSize: "36px"
    fontWeight: 400
    lineHeight: 1
  dial-compact:
    fontFamily: "DVX Estedad, DVX Geist, system-ui, sans-serif"
    fontSize: "30px"
    fontWeight: 400
    lineHeight: 1
rounded:
  mark: "2px"
  inner: "7px"
  control: "10px"
  card: "12px"
  panel: "16px"
  plate: "24px"
  pill: "999px"
spacing:
  gap: "16px"
  pad: "20px"
components:
  button-primary:
    backgroundColor: "{colors.action}"
    textColor: "#ffffff"
    rounded: "{rounded.control}"
    height: "44px"
  button-ghost:
    backgroundColor: "{colors.surface-2}"
    textColor: "{colors.text}"
    rounded: "{rounded.control}"
    height: "44px"
  panel:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.text}"
    rounded: "{rounded.panel}"
    padding: "16px"
  plate:
    backgroundColor: "{colors.surface-2}"
    textColor: "{colors.plate-ink}"
    rounded: "{rounded.plate}"
    padding: "26px 28px 22px"
  chip:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.text-2}"
    rounded: "{rounded.pill}"
    height: "34px"
---

# Dunvex design: Signal Console

## Overview

A VPN is signal routing, so the panel is drawn like a high-end studio console or a synth rack:
black anodized ground, machined panels with a lit top edge, labels printed in small mono capitals,
LEDs and segment meters for state, and one action blue. The brushed-platinum DV logo sits on it
unchanged, never recoloured, cropped or redrawn. The look is precision and finish, never costume:
every control is a standard web control (buttons, tabs, inputs, tables); the console lends only
palette, type, density and the signature moves below. No glitch, no scanline wallpaper, no fake
terminal noise.

The finish (Reserve) makes it a precision instrument, and two surfaces carry the brand at full
strength: the operator's **live scene** (the overview's first screen and mission control) and the
customer's **membership plate** (their own subscription page). The plate, the equipment rack and the
scene are one family: the same brushed graphite, the same LEDs and cells, the same server colours.

## Colors

Graphite, warm ink, one action blue, and state that is always a light with a word.

### Themes
- **Console** (default; the `navy` id in stored preferences): the palette above.
- **OLED**: the same graphite panels, warm ink and lights on a true black ground (`oled-bg`,
  `oled-surface`); nothing else changes.
- **Light**: aluminium ground (`light-bg`), white machined panels, graphite ink (`light-text`), the
  same action blue a step deeper (`light-action`) and the state colours deepened to hold their
  contrast. The instruments follow it by day: the live map turns to a pale sea
  with white land, the globe to porcelain with graphite dots, the equipment units and the About
  nameplate to brushed aluminium (the night raster turned light) with graphite ink, and the server
  colours step deeper (`SERVER_COLORS_LIGHT`) so pins and routes hold their contrast on white; small
  names on the map and globe are set in ink, the pin beside them carries the colour. The customer's
  membership plate stays graphite.
- **System** follows the OS. All colours are CSS variables per `html[data-theme]`, mapped to
  Tailwind tokens; no component carries a raw hex.

### Roles
- `action` (and `led-blue` for its light) is the only accent: things you press and the selection.
- `ok`, `warn`, `bad`, `pause` are state, shown as LEDs and cells, always beside a word.
- `line-*` are the protocol families (Reality red, CDN blue, UDP amber, classic green); `pin-*` the
  servers in their fixed order on every map, globe and rack; `viz-1…6` the charts' categorical set
  (validated for colour-blind readers), never reused for state.
- `platinum` is the top light of every machined panel and the colour of the DV mark.
- The plate's own inks (`plate-ink`, `plate-ink-3`, `plate-tick`) are the platinum steps that read on
  brushed graphite, under a cool light (`plate-sheen` at 10%, fading out across the plate).

### Named rules
- **One accent.** Blue means "you can press this" or "this is selected"; nothing decorative is blue.
- **A light always speaks.** No LED, cell or coloured dot without its word beside it.

## Typography

Type by role (the panel's default since v1.43): Persian text and labels in **Vazirmatn** (clearer
at small sizes), titles and figures in **Estedad**, Latin in **Geist**, technical values (ports,
addresses, AS numbers, keys) in **JetBrains Mono**, left to right. The Appearance setting may still
choose Estedad for text.

### Hierarchy
- Page title: Estedad 28px, the purpose under it at 13.5px; nothing printed above a title.
- Figures: large and light (`lux-figure`), the unit small beside them; 26px in readout rails, 34-46px
  on mission control, 56px on the membership plate, 36px in its time dial.
- Text 14px; labels and notes 13px. The subscription page reads a step larger for phones: text
  15px, card titles 16.5px, the open gallery's title 18px, line names and the main action 15.5px; on
  phones under 420px the plate's figure is 46px and the dial's 30px.
  **Persian is never below 13px**: the 10-12.5px sizes components
  use for Latin labels grow to 13px in Persian (styles.css), and charts, dials and drawings size their
  text so it renders at 13px or more at their smallest width.
- Printed labels: JetBrains Mono capitals, 10.5-11px, tracked 0.14em, Latin only and only where they
  carry information (LIVE, CPU, MEM, DISK, RELAY); Persian is never letter-spaced.
- Persian digits and the Persian decimal sign; tabular figures only in table columns, never applied
  to the decimal sign (it widens to a digit's width: «۱۶ , ۹»).

## Layout

### Navigation
Grouped by what the owner does: **Daily** (overview, users, live map, support), **Network** (protocols,
servers, network centre, routing, filtering and safety, domains), **Sales & messages** (sales, wallet,
broadcast), **Reports** (analytics, logs, alerts), **Admin** (security, settings). Phones keep the
bottom bar and a More sheet.

### The overview: a live scene
The overview opens on the scene, not on a grid of cards. A rail of six readouts (online now of all
users, download now, upload now, today, this month, devices) sits over three columns: the selected
server's **resources** at the start side (about 260px), the **stage** in the middle (about 520px tall),
**quality** at the end side (about 280px); under them live traffic and the event strip, then the
traffic split. On phones the rail runs two by three, then the stage, resources, quality, traffic and
events. The other overview widgets (week pulse, protocol rack, topology, config health, usage, top
users, cores) follow in the order the owner chooses; the old live, health, map and events widgets
can be turned back on in Customize.

### The customer's own page
At 1100px and wider, content up to 1240px in four rows: the membership plate (about 40%) beside the
live routes map; usage beside "my connections"; the line gallery beside the connect guide (sticky);
membership and renewal (with the order history) beside support. Phones: plate, the primary action,
the map, then the rest; the guide comes first among the lower rows.

## Elevation & Depth

- **Machined panel** (`.mach`): a two-stop vertical gradient, 1px border, a platinum hairline along the
  top (`--platinum`; a faint blue on light) and one offset shadow (`--lux-shadow`, `--lux-lift` on hover
  for things that open). Glass and blur only for overlays (menus, sheets).
- **Material**: the membership plate and the equipment units are brushed graphite, a real raster
  (`plate-brushed.jpg`, 640×320, tiles both ways); the plate's chamfer is a 9-slice raster
  (`plate-bevel.png`, 192×192, slice 48 drawn at 24px) lit from the top start corner. Both are drawn
  by `scripts/platebrush` from a fixed seed. Light over them is light only (a pointer sheen, a falloff),
  never a CSS imitation of a bevel, an inner frame or engraving.
- **Recess**: inputs sit slightly sunk (`.field-recess`); the map is a screen set into its module (the
  canvas paints its own sea, an inset shadow over it sinks the edge).
- No tiled grid backgrounds, no drifting halos, no grain.

## Shapes
Controls 10px, cards and units 12px, panels 16px, the membership plate 24px, pills round. A control
inside a track (a segmented switch, 3px of track around it) is 7px, so the two curves stay concentric;
cells and marks are 2px. The panel and the subscription page share this scale and the same four font
families (DVX Vazirmatn, DVX Estedad, DVX Geist, DVX Mono). Server pins
are diamonds (relays dashed), places are round amber lights, meters are square-ended cells.

## Components

### State
- `.led` (on, am, rd, bl, live): state lights; state is always said in words too.
- Segment meters: 10 cells for a share (CPU, memory, disk), 20 for remaining data, a 36-tick dial for
  days left; cells light one after another on first show.

### Signature: the live map
A real Earth (Natural Earth 1:50m coastlines and borders, Natural Earth projection, Antarctica left
out, 270 KB loaded only with the map). Every server and node is a diamond pin in its own colour
(relays dashed, offline grey); every place users connect from is an amber light sized by its devices;
an arc runs from each place to each server its devices reach, colour of that server, and a white
packet rides each arc. Places are cities from the server's own offline data (DB-IP City and ASN Lite,
CC BY 4.0, `geoip-city.bin.gz`, fetched with the country data), never a third-party service or tiles.
Users behind a relay are counted as relayed, since their own place is behind it.

The map page lists everything by **country → city → users**, by **server**, and by **network operator**
(well-known Iranian networks by their everyday names: ایرانسل، همراه اول، مخابرات، ابر آروان…), with a
user search that lights that user's places and arcs. Wheel or buttons zoom, drag moves, labels keep
their size and never collide: the lit and busier places name first, each name right of its dot or
else left of it, and a name with no free room is left off (its light, the lists and the tooltip
still name it). Resellers see only their own users. The user drawer has a **Connections** tab with that
user's own map and each address (city, country, operator and AS number, server or relay, last seen).

### The live scene (components/scene)
- **One selection.** A server, a user, a network or a place selected anywhere (a pin, a rack unit, the
  resources list, a quality cell, a traffic branch, an event) lights in every view; the map glides to
  it and the globe turns to it. It lasts across view switches and a trip to mission control.
- **Stage views.** *Map* (the live map above); *Globe* (one canvas, the 2.5° land grid as LED dots,
  servers, places, lifted great-circle routes with packets; turns slowly until something is chosen,
  follows a drag, rests off screen and under reduced motion); *Equipment* (every server and relay as a
  brushed unit with its light, CPU, memory, disk and traffic; relays hang under their server on a
  trunk in its colour that carries a moving light while traffic flows).
- **Resources**: the selected server (this one by default) as 10-cell meters, its rates and uptime,
  and every server as a row to pick from.
- **Quality**: the check from inside Iran (open, blocked, not tested) and the config check, for the
  selected server or all; the **quality table** sets each network against each server: the test from
  inside Iran only on the relays' own networks, this week's real carriage elsewhere, and "not tested"
  where there is neither.
- **Event strip**: the newest events; one that names a server or a user moves the scene to it.
- **Traffic split**: the period's traffic by server, protocol, network or country as one bar of shares
  and a list; no multi-step path is drawn, because none is recorded as one.
- **Replay**: once an hour the panel keeps a picture of the network (servers' lights, places with
  device and user counts and the servers they reached; never a name or an address), 30 days by
  default (`replay_keep_days`); a strip at the foot of the stage plays it back, and the map, globe and
  rack show that hour.
- **Mission control** (full screen, Esc leaves): three layouts, each fitting one screen from 1000px
  of height (a 1080p display in full screen; the stage takes the height the rest leaves): *Network* (the stage
  with resources and quality), *Daily operations* (traffic and events, servers, quality and the four
  heaviest users in one row) and *Showcase* (the globe across the screen with the readouts, every
  secret covered while it is on).

### The membership plate and the customer's page
- The plate: the DV emblem, the state LED and its word (online, active, pending, paused, ending soon,
  or the reason it is cut), the name, remaining data as the largest figure, days in the 36-tick dial
  (amber in the last tenth of the plan's days, a full platinum ring without an end), the 20-cell meter,
  the end date, used, plan and member since (never after the first payment). In its last three days
  or last tenth of data it says "ending soon" in amber and offers the renewal on the plate itself.
- The routes map: the visitor's places and servers on the Natural Earth coastlines clipped on the
  server to their region (sent again only when the region changes), one label per place, city names
  in Persian on the Persian page (or the country when the city has none).
- The line gallery: each card leads with the line's own name as the apps show it (its separators kept
  with the next word; the port or address added when names repeat), its protocol and family, server
  and country, path, and why it is recommended: on which network and for how many users this week.
- Usage as an instrument: thin marks on a hairline grid with the scale at the top and today's figure
  over its mark, the week's pace as a dashed line, the days ahead to the plan's end as outlines with
  the run-out day marked, and a runway of the plan's days as cells with a light and a word. Notes
  in the chart are placed, never just drawn: the run-out note sits beside its line, crosses to the
  other side near the plot's edge, and never covers today's figure or the scale.
- The connect guide: the visitor's system detected (iPhone, Android or desktop), the recommended app
  with a link to its official store or release page, the add action, and other apps.

### Charts (web/src/components/viz.tsx)
One quiet system for every chart: thin marks, a hairline grid, the data the only loud thing.
- **Motion**: a first draw sweeps in once, values ease between updates, the live line scrolls
  continuously; reduced motion (system or panel) stops all of it.
- **Hover**: a crosshair snaps to the nearest bucket with one tooltip listing every series, values
  first; the arrow keys step through it. Bars, columns, cells and segments answer per mark.
- **Time**: an hourly axis over several days marks the viewer's midnights; buckets follow the viewer's
  clock (`?tz=`), and empty buckets are drawn as zero, never skipped.
- **Drill-down**: any protocol, server, operator, country, user or plan opens a sheet with its own days
  and breakdowns, which drill further.

### The terminal: the installer and the SSH menu (install.sh; cmd/dunvex, Bubble Tea + Lip Gloss)
The one place where Dunvex plays the hacker. Pure black, greens from the terminal's 256 colours by number (22, 28, 35, 41,
48, 84, 121; never RGB, which a 256-colour terminal bends), DUNVEX from white at the top to green below with POWERED BY
PEDRAM under it, grey for what waits, and red only for what failed. A disturbed signal (cyan 51 and pink 199 at the
edges) breaks the name for a moment as a screen opens and now and then after that; it lasts under half a second, never
touches what has to be read, and stays away on a slow line, with `NO_COLOR` and with `DUNVEX_PLAIN`.

A first installation has the whole screen from 36 columns and 16 rows up: the steps with their parts, the code that runs,
typed as in an editor, what the commands print, a bar and an editor's status line. The code and the output are the real
ones, never decoration. A part that did not work is red and says why. When it closes, the steps stay in the terminal as
plain lines; an update keeps to those lines.

The menu goes on in the same look: spaced capitals for printed labels, LED lamps for state (always with a word), segment
meters for CPU, memory and disk, block columns and areas for traffic. Only glyphs one column wide in
every Linux terminal (box drawing, block elements, the bullet). Ten sections on the number keys
(1–9, 0), a command palette, and an action menu on every user (link and QR, renew, add data, reset
usage, on/off, delete). Two panes from 64 columns and 18 rows up, the menu and the page, and from 156
columns a third, "this server"; a phone gets one page at a time, and whatever changes something takes a
second tap. From 64 columns up no width cuts the menu's own words: with less room a text has a shorter
form or goes on in a second row. A page that is higher than its pane scrolls: a heavier part of the
frame's right edge shows where the rows in view stand, and the lower edge how many are out of sight and
which keys bring them. A box gives up its empty rows before it scrolls, and a frame with nothing out of
sight stays plain. A QR code is there whole or not at all, and a note then says how large the window has
to be. `DUNVEX_TUI_SHOTS=<folder> go test ./cmd/dunvex -run TestTUIShots` writes every screen for a
visual check.

## Do's and Don'ts

- **Do** take every number and place from the server. Places are as precise as the offline data
  allows (a city, or a country centre when the city file is missing, which the map says). Nothing is
  sampled or invented in release builds; sample data exists only in builds made with `-tags devseed`.
- **Do** let motion show state or answer the user: arcs draw once, packets ride them, live pins and
  the online LED breathe, meters fill cell by cell, drawers slide. `prefers-reduced-motion` and the
  panel's "reduce motion" switch stop all of it; nothing animates off screen. GSAP stays for the
  intro only.
- **Do** cover every secret on screen (subscription links, keys, UUIDs, QR codes, IP addresses, the
  panel's own domains, payment details, what a customer wrote) with a plain bar in presentation mode
  and in mission control's showcase. Never blur one: a blur can be calculated back from a screenshot.
  Addresses, links, keys and the panel's domains are found in any text. Mark the rest: `sensitive` on
  a value that is private as a whole, `data-log` on a sentence from a server, where every host name
  counts. Draw a shortened name with `short()`.
- **Don't** fill text with gradients, put kickers above titles, nest cards, or print a label that only
  repeats what the screen already says.
- **Don't** imitate a material in CSS (bevels, frames, engraving); use the material's raster or none.
- **Don't** draw a route or a flow the data does not record.
