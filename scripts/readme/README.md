# The front page

The moving pictures of the README are drawn here, once for every language. Each one is a single SVG file with no script
and nothing loaded from elsewhere, so it plays on GitHub as it is.

| Picture | What it is made of |
| --- | --- |
| `hero` | The logo, nine protocol lines and the words in `strings/` |
| `tour` | Photographs of the real panel with sample data, from `photos/` |
| `terminal` | A real installation, shortened, and `dunvex menu`, recorded in `terminal/`; one film serves every language |
| `layers` | A photograph of the panel, the engines, the servers and the words in `strings/` |

Every picture exists twice, for a wide page and for a phone (`-phone`). Words are drawn as outlines, so they look the same
on every device.

## Drawing them

You need Node.js 22.

```bash
cd scripts/readme
npm ci
node build.mjs       # every language, or only the ones you name: node build.mjs ru zh
node check.mjs       # what is missing, different from English or out of date
```

Change a word in `strings/<code>.json`, a scene in `scenes/` or a photograph, draw again, and commit the pictures with it.
After a change to the opening scene, `node social.mjs` makes the picture that sites show beside a link to the project
(`assets/branding/social-preview.png`). It uses the Chrome on your computer, and GitHub takes the file by hand.

## Adding a language

1. Copy `strings/en.json` to `strings/<code>.json` and translate it. `<code>` is the panel's own (`ar`, `tr`…), `name` is
   the language's name in itself, and `dir` is `rtl` when it reads from right to left: the pictures mirror themselves.
   `lines` is `text` in two halves, for a phone. A text that does not fit stops the drawing and says which one it is.
2. Run `node build.mjs <code>`.
3. Copy `README.md` to `README.<code>.md` and translate it. Change `-en` to `-<code>` in the names of the pictures, and
   keep the sections, lists, tables, commands and numbers as they are.
4. Add the language to the row at the top of every README.
5. Run `node check.mjs` until it finds nothing.

The film shows the English panel until the language has photographs of its own (below). A script that none of our fonts
has, such as Burmese, needs one in `lib/text.mjs`.

**From right to left**, GitHub takes the direction of every paragraph, heading and list from its first letter, so begin it
with one of the language's own. Put `<div dir="rtl">` around tables and folds. Two things change places on the
screen without U+200F between them: two Latin words that a comma joins, and a Latin word and the Persian number after it.
The check finds all of these.

## Photographing the panel

Do this when the panel looks different, or for a new language the panel speaks. It needs Chrome, and a panel with sample
data, which brings a PostgreSQL of its own:

```bash
cd web && npm ci && npm run build && cd ..
go build -tags devseed -o demo ./cmd/dunvex
export DUNVEX_HOME="$PWD/demo-home" DUNVEX_LISTEN=127.0.0.1 DUNVEX_DEV_SEED=1
./demo setup --no-cores --port 2096 --path panel --user demo --pass "…"
./demo serve
```

Put the same username and password in a file, `{"user": "demo", "pass": "…"}`, and photograph it from another terminal:

```bash
node scripts/readme/photos.mjs http://127.0.0.1:2096/panel/ sign-in.json <code>
node scripts/readme/build.mjs <code>
```

It also measures where the buttons are, so the film's pointer lands on them in every language.

## Recording the terminal

When the SSH menu changes, or the lines the installer ends with, record them again. This needs Bash and Go:

```bash
node scripts/readme/terminal/capture.mjs
node scripts/readme/build.mjs
```

The menu is the real one with sample data, driven by keys on a wide screen and by taps on a phone's.

The installation is cut out of a real one. When the installer's screen changes, record it on two new servers, one for
each size. `record.py` needs nothing but Python:

```bash
python3 record.py 120 36 wide.json -- bash install.sh
python3 record.py 46 34 phone.json -- bash install.sh
```

Copy the recordings here and cut them:

```bash
node scripts/readme/terminal/console.mjs wide wide.json
node scripts/readme/terminal/console.mjs phone phone.json
node scripts/readme/build.mjs
```

A recording holds the server's address and its setup link, so keep it out of the repository. `console.mjs` writes only
the pictures the film shows, and stops if an address is left in them.
