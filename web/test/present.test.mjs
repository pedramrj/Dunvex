// What presentation mode covers in a text, and what it leaves readable: npm test
import assert from "node:assert/strict";
import test from "node:test";
import { keepPrivate, masked, privateParts } from "../src/lib/present.ts";

const covered = (text, log) => privateParts(text, log).map(([from, to]) => text.slice(from, to));
const each = (cases, log) => {
  for (const [text, ...want] of cases) assert.deepEqual(covered(text, log), want, text);
};

test("addresses", () => {
  each([
    ["the server answers on 203.0.113.17:4447, but no page came back", "203.0.113.17:4447"],
    ["pool 10.8.0.0/24, and fd00:abcd::1/64", "10.8.0.0/24", "fd00:abcd::1/64"],
    ["[2001:db8::5]:443 and 2001:db8:0:0:0:0:0:7", "[2001:db8::5]:443", "2001:db8:0:0:0:0:0:7"],
    ["2001:db8::1: i/o timeout", "2001:db8::1"],
    ["range 203.0.113.1-203.0.113.9", "203.0.113.1", "203.0.113.9"],
    ["ip-172-31-5-9, vps-203-0-113-24", "172-31-5-9", "203-0-113-24"],
    ["12:34:56, v1.45.1, sing-box 1.14.0-alpha.27, 2026-12-16 01:47:17 UTC, aa:bb:cc:dd:ee:ff, 16-12-2026"],
  ]);
});

test("links, configs, keys and IDs", () => {
  each([
    ["open https://panel.example.com:2096/secret/#/users now", "https://panel.example.com:2096/secret/#/users"],
    ["vless://0b1c2d3e-0000-4000-8000-000000000001@203.0.113.9:443?type=tcp#DE", "vless://0b1c2d3e-0000-4000-8000-000000000001@203.0.113.9:443?type=tcp#DE"],
    ["http://مثال.ایران:8443/s", "http://مثال.ایران:8443/s"],
    ["id 0b1c2d3e-0000-4000-8000-000000000001", "0b1c2d3e-0000-4000-8000-000000000001"],
    ["key mFmKbHkQwJr5Yy0c5Yx8YJm5v0wq3s4T6u7V8w9X0y0= ok", "mFmKbHkQwJr5Yy0c5Yx8YJm5v0wq3s4T6u7V8w9X0y0="],
    ["https://github.com/pedramrj/Dunvex/releases, vless://… , https://t.me/..., a-very-long-hyphenated-word-without-any-number"],
  ]);
});

test("people", () => {
  each([
    ["mail owner@example.com now", "owner@example.com"],
    ["@zqsupport, t.me/example_support, telegram 123456789", "@zqsupport", "t.me/example_support", "telegram 123456789"],
    ["+98 912 345 6789, 0912 345 6789, ۰۹۱۲۳۴۵۶۷۸۹, +7 999 123-45-67", "+98 912 345 6789", "0912 345 6789", "۰۹۱۲۳۴۵۶۷۸۹", "+7 999 123-45-67"],
    // a user's name made from a contact: util.SanitizeName leaves out + and @, and a space becomes _
    ["98_912_345_6789", "98_912_345_6789"],
    ["79991234567, 905321234567, 8613812345678", "79991234567", "905321234567", "8613812345678"],
    ["sara.ahmadigmail.com", "sara.ahmadigmail.com"],
    ["@types/node, ali_1370, c-k7m2p9qx, AS50810, +12%, 1797360139, 1,234,567,890 bytes, mail.google.com, outlook.com"],
  ]);
});

test("payments", () => {
  each([
    ["6037-9911-2222-3333, ۶۰۳۷ ۹۹۱۱ ۲۲۲۲ ۳۳۳۳, 502229******5995", "6037-9911-2222-3333", "۶۰۳۷ ۹۹۱۱ ۲۲۲۲ ۳۳۳۳", "502229******5995"],
    ["IR12 0170 0000 0012 3456 7890 01, DE89370400440532013000", "IR12 0170 0000 0012 3456 7890 01", "DE89370400440532013000"],
    ["۱۲۳٬۴۵۶٬۷۸۹ تومان، ۱۴۰۵/۰۹/۲۵، 45 600 000 000 B"],
  ]);
});

test("the panel's own domains, with every name under them", () => {
  each([["certificate for vpn.example.com"]]);
  keepPrivate(["example.com", "vmi1234567"]);
  each([
    ["vpn.example.com: no such host, EXAMPLE.COM ends in 5 days", "vpn.example.com", "EXAMPLE.COM"],
    ["live/vpn.example.com-0001/privkey.pem, dunvex-vpn.example.com-20261216.tar", "vpn.example.com", "dunvex-vpn.example.com"],
    ["server vmi1234567: its clock is 3.2s off", "vmi1234567"],
    ["myexample.com, example.community, example.com2"],
  ]);
  assert.equal(masked("vpn.example.com is up"), "••• is up");
  keepPrivate();
  each([["certificate for vpn.example.com"]]);
});

test("a log, where every host name counts", () => {
  each([
    ["lookup de1.other.net on 203.0.113.53:53: no such host", "de1.other.net", "203.0.113.53:53"],
    ["accepted tcp:www.google.com:443 [reality-in >> direct] email: reza", "www.google.com"],
    ["old-vpn.example.net.sql, certs/vpn.gone.org.key", "old-vpn.example.net", "vpn.gone.org"],
    ["backup dunvex-2026-12-16.tar, config.json, x-ui.db, dunvex.service, go1.26.12, 3.2s, e.g. this"],
  ], true);
});

test("no text takes long", () => {
  for (const piece of ["a", "1", "a.", "1.", "1-", "a-", "0:", "1 ", "a@", "a@b.", "+1", "a/", "a://", "****", "a.b_"]) {
    const text = piece.repeat(50000 / piece.length), from = performance.now();
    privateParts(text);
    privateParts(text, true);
    assert.ok(performance.now() - from < 3000, piece);
  }
});
