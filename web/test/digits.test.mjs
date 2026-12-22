// Numbers typed on a Persian or an Arabic keyboard: npm test
import assert from "node:assert/strict";
import test from "node:test";
import { digits, latinDigits } from "../src/lib/digits.ts";

test("digits of any keyboard", () => {
  assert.equal(latinDigits("۰۱۲۳۴۵۶۷۸۹ ٠١٢٣٤٥٦٧٨٩ 0123456789"), "0123456789 0123456789 0123456789");
  assert.equal(latinDigits("۱٬۵۰۰٫۵ تومان"), "1٬500٫5 تومان");
});

test("a code: its digits alone, no more than it has", () => {
  assert.equal(digits("۱۲۳۴۵۶", 6), "123456");
  assert.equal(digits("١٢٣ ٤٥٦", 6), "123456"); // as an authenticator app shows it, copied
  assert.equal(digits("123 456 789", 6), "123456");
  assert.equal(digits("abc", 6), "");
  assert.equal(digits("۸۰۸۰"), "8080");
});
