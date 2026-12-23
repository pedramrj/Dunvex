// Numbers typed on a Persian or an Arabic keyboard: npm test
import assert from "node:assert/strict";
import test from "node:test";
import { digits, gigabytes, latinDigits, plainNumber, readAmount, readNumber } from "../src/lib/digits.ts";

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
  const is = {
    "50": 50, "۵۰": 50, "٥٠": 50, "၅၀": 50, "５０": 50, "0": 0, "۰": 0, "007": 7,
    "50.5": 50.5, "50,5": 50.5, "۵۰٫۵": 50.5, "۵۰/۵": 50.5, "۵۰،۵": 50.5, "٫۵": 0.5, "5.": 5, "0,125": 0.125,
    "1,500": 1500, "۱٬۵۰۰": 1500, "1 500": 1500, "1,500,000": 1500000, "1.500.000": 1500000, "1,500.5": 1500.5, "1.500,5": 1500.5,
    "1.500": 1.5, "-5": -5, "−۵": -5, "+5": 5, "-0": 0, " ۵۰ ": 50, "\u200e۵۰\u200f": 50,
  };
  for (const [text, v] of Object.entries(is)) assert.equal(readNumber(text), v, text);
});

test("what is no number is none, and nothing is dropped to make it one", () => {
  for (const text of ["", " ", "abc", "50 GB", "۵۰ گیگ", "50GB", "5 0", "1.2.3", "1,5,0", "15,000,0", "1e3", "--5", "5-", ".", "٫", "/", "5//5", "-", "NaN", "Infinity", "0x10", "9".repeat(400)]) {
    assert.equal(readNumber(text), null, text);
    assert.equal(plainNumber(text), "", text);
  }
  assert.equal(plainNumber("۵۰٫۵"), "50.5");
  assert.equal(plainNumber("۰"), "0");
});

test("a plan's data: what is typed is what is sold, and nothing typed is not no limit", () => {
  assert.equal(gigabytes("۵۰"), 50 * 2 ** 30);
  assert.equal(gigabytes("٥٠"), 50 * 2 ** 30);
  assert.equal(gigabytes("0,5"), 2 ** 29);
  assert.equal(gigabytes("0"), 0); // no limit, on purpose
  for (const text of ["", " ", "abc", "50 GB", "-5"]) assert.equal(gigabytes(text), null, text);
});

test("an amount of money, in the currency's smallest unit", () => {
  const toman = { "": 0, " ": 0, "150000": 150000, "۱۵۰۰۰۰": 150000, "150,000": 150000, "۱۵۰٬۰۰۰": 150000, "150.000": 150000, "1.500.000": 1500000, "-500": -500 };
  for (const [text, v] of Object.entries(toman)) assert.equal(readAmount(text, 0), v, text);
  for (const text of ["150,00", "۱۵۰٬۰۰", "12.5", "150 هزار", "abc"]) assert.equal(readAmount(text, 0), null, text);
  const usd = { "5": 500, "5.5": 550, "5,50": 550, "۵٫۵": 550, "1,500": 150000, "1.500,50": 150050, "1,500.50": 150050, ".5": 50, "0.29": 29 };
  for (const [text, v] of Object.entries(usd)) assert.equal(readAmount(text, 2), v, text);
  for (const text of ["5.505", "1.500", "1,5,0"]) assert.equal(readAmount(text, 2), null, text);
});
