// Numbers typed on a Persian or an Arabic keyboard: npm test
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { changed, digits, fieldNumber, firstGap, gigabytes, gigabytesText, given, keptLimit, latinDigits, limitBytes, NO_NUMBER, optional, planLimits, readAmount, readNumber, readPaid } from "../src/lib/digits.ts";

const numbers = JSON.parse(readFileSync(new URL("numbers.json", import.meta.url), "utf8"));

test("digits of any keyboard", () => {
  assert.equal(latinDigits("۰۱۲۳۴۵۶۷۸۹ ٠١٢٣٤٥٦٧٨٩ 0123456789"), "0123456789 0123456789 0123456789");
  assert.equal(latinDigits("၀၁၂၃၄၅၆၇၈၉ ０１２３４５６７８９"), "0123456789 0123456789"); // Burmese, and the full width of a Chinese keyboard
  assert.equal(latinDigits("۱٬۵۰۰٫۵ تومان"), "1٬500٫5 تومان");
});

test("a code: its digits alone, no more than it has", () => {
  assert.equal(digits("۱۲۳۴۵۶", 6), "123456");
  assert.equal(digits("١٢٣ ٤٥٦", 6), "123456"); // as an authenticator app shows it, copied
  assert.equal(digits("123 456 789", 6), "123456");
  assert.equal(digits("abc", 6), "");
  assert.equal(digits("۸۰۸۰"), "8080");
});

test("a number from any keyboard", () => {
  for (const [text, v] of [...Object.entries(numbers.read), ["-5", -5], ["−۵", -5], ["-0", 0]]) assert.equal(readNumber(text), v, text);
});

test("what is no number is none, and nothing is dropped to make it one", () => {
  for (const text of [...numbers.none, "9".repeat(400)]) {
    assert.equal(readNumber(text), null, text);
    assert.equal(fieldNumber(text), text.trim() ? NO_NUMBER : "", text); // an empty field is not a wrong one
  }
  assert.equal(fieldNumber("\u200f"), ""); // left over from a number that was pasted and deleted
  assert.equal(fieldNumber("۵۰٫۵"), "50.5");
  assert.equal(fieldNumber("۰"), "0");
});

test("a field that starts at 0 takes nothing below it: -5 is no limit of 0", () => {
  assert.equal(fieldNumber("-5", 0), NO_NUMBER);
  assert.equal(fieldNumber("-5", 1), NO_NUMBER);
  assert.equal(fieldNumber("0", 0), "0");
  assert.equal(fieldNumber("-5", -60000), "-5"); // a relay's shift goes both ways
  assert.equal(fieldNumber("-5"), "-5");
});

test("a field that counts whole things takes no part of one", () => {
  assert.equal(fieldNumber("1.5", 0, true), NO_NUMBER);
  assert.equal(fieldNumber("۳۰", 0, true), "30");
  assert.equal(fieldNumber("30.0", 0, true), "30");
});

test("what a field hands on: a number, or null, which nobody takes for 0", () => {
  assert.equal(given(""), null);
  assert.equal(given(NO_NUMBER), null);
  assert.equal(given("0"), 0);
  assert.equal(given("50.5"), 50.5);
  assert.equal(firstGap({ dataLimit: 0, duration: 30, deviceLimit: 0 }), undefined);
  assert.equal(firstGap({ dataLimit: 0, duration: null, deviceLimit: null }), "duration");
});

test("a field that may stay empty: 0 is its default then, and a text that is no number is not", () => {
  assert.equal(optional(fieldNumber("")), 0);
  assert.equal(optional(fieldNumber("۸۴۴۳")), 8443);
  for (const text of ["8,443", "8443 x", "1,500", "-1"]) assert.equal(optional(fieldNumber(text, 0, true)), null, text);
});

test("a plan's data: what is typed is what is sold, and nothing typed is not no limit", () => {
  assert.equal(gigabytes("۵۰"), 50 * 2 ** 30);
  assert.equal(gigabytes("٥٠"), 50 * 2 ** 30);
  assert.equal(gigabytes("0,5"), 2 ** 29);
  assert.equal(gigabytes("0"), 0); // no limit, on purpose
  for (const text of ["", " ", "abc", "50 GB", "-5", "99999999999", NO_NUMBER]) assert.equal(gigabytes(text), null, text); // the last is more than the server can count
});

test("a plan's form: nothing, or no number, keeps it from being saved", () => {
  const gap = (typed, was = { dataLimit: 0 }) => {
    const l = planLimits({ gb: "50", days: "30", devices: "0", ...typed }, was);
    return firstGap({ dataLimit: l.dataLimit, duration: l.days, deviceLimit: l.ipLimit });
  };
  assert.deepEqual(planLimits({ gb: "۵۰", days: "۳۰", devices: "۲" }, { dataLimit: 0 }), { dataLimit: 50 * 2 ** 30, days: 30, ipLimit: 2 });
  assert.equal(gap({}), undefined);
  assert.equal(gap({ gb: "0" }), undefined); // unlimited, as typed
  for (const gb of ["", "-5", "50 GB", "1,500"]) assert.equal(gap({ gb }), "dataLimit", gb);
  for (const days of ["", "-1", "1.5", "x"]) assert.equal(gap({ days }), "duration", days);
  for (const devices of ["", "-1", "1.5"]) assert.equal(gap({ devices }), "deviceLimit", devices);
  // 500 MB is shown as 0.4883 GB: who does not touch it keeps the 500 MB
  const small = { dataLimit: 500 * 2 ** 20 };
  assert.equal(planLimits({ gb: "0.4883", days: "1", devices: "1" }, small).dataLimit, small.dataLimit);
  assert.equal(planLimits({ gb: "0.4884", days: "1", devices: "1" }, small).dataLimit, Math.round(0.4884 * 2 ** 30));
});

test("a limit in bytes, from a form that keeps its number", () => {
  assert.equal(limitBytes(0.5), 2 ** 29);
  assert.equal(limitBytes(0), 0);
  assert.equal(limitBytes(1e-12), 1); // next to nothing, and not "no limit"
  for (const gb of [null, -5, 1e11, Infinity, NaN]) assert.equal(limitBytes(gb), null, String(gb));
});

test("a limit nobody touched is the stored one: rounded in its field, or above what can be typed", () => {
  for (const stored of [500 * 2 ** 20, 99999999 * 2 ** 30, 0]) {
    const opened = +gigabytesText(stored);
    assert.equal(keptLimit(opened, opened, stored), stored);
    assert.equal(keptLimit(20, opened, stored), 20 * 2 ** 30);
    assert.equal(keptLimit(null, opened, stored), null);
  }
  assert.equal(keptLimit(99999998, 99999999, 99999999 * 2 ** 30), null);
  assert.equal(planLimits({ gb: "99999999", days: "1", devices: "1" }, { dataLimit: 99999999 * 2 ** 30 }).dataLimit, 99999999 * 2 ** 30);
});

test("a form sends what was changed in it: the user may have been renewed while it was open", () => {
  const opened = { gb: 10, note: "", ipLimit: 1, inboundIds: [3, 4], tags: [], resetPeriod: "none" };
  assert.deepEqual(changed({ ...opened, inboundIds: [3, 4], tags: [] }, opened), {});
  assert.deepEqual(changed({ ...opened, note: "paid" }, opened), { note: "paid" });
  assert.deepEqual(changed({ ...opened, gb: 0, inboundIds: [3], tags: ["vip"] }, opened), { gb: 0, inboundIds: [3], tags: ["vip"] });
  assert.deepEqual(changed({ ...opened, gb: null }, opened), { gb: null }); // the form waits for a number
});

test("an amount of money, in the currency's smallest unit", () => {
  const toman = { "": 0, " ": 0, "150000": 150000, "۱۵۰۰۰۰": 150000, "150,000": 150000, "۱۵۰٬۰۰۰": 150000, "150.000": 150000, "1.500.000": 1500000, "-500": -500 };
  for (const [text, v] of Object.entries(toman)) assert.equal(readAmount(text, 0), v, text);
  for (const text of ["150,00", "۱۵۰٬۰۰", "12.5", "150 هزار", "abc"]) assert.equal(readAmount(text, 0), null, text);
  const usd = { "5": 500, "5.5": 550, "5,50": 550, "۵٫۵": 550, "1,500": 150000, "1.500,50": 150050, "1,500.50": 150050, ".5": 50, "0.29": 29 };
  for (const [text, v] of Object.entries(usd)) assert.equal(readAmount(text, 2), v, text);
  for (const text of ["5.505", "1.500", "1,5,0"]) assert.equal(readAmount(text, 2), null, text);
});

test("a sale by hand: an empty field is the plan's price, a typed 0 is not", () => {
  assert.equal(readPaid("", 0), 0);
  assert.equal(readPaid("۱۵۰٬۰۰۰", 0), 150000);
  for (const text of ["0", "۰", "0.00", "-5", "abc"]) assert.equal(readPaid(text, 2), null, text);
});
