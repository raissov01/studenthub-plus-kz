import { test } from "node:test";
import assert from "node:assert/strict";
import { browserLang, deviceLang } from "./device-lang";

test("kk and ru browsers get their language, en gets en, Cyrillic neighbours get ru, the rest kk", () => {
  assert.equal(deviceLang(["kk-KZ"]), "kk");
  assert.equal(deviceLang(["ru-RU"]), "ru");
  assert.equal(deviceLang(["en-US"]), "en");
  assert.equal(deviceLang(["uk"]), "ru");
  assert.equal(deviceLang(["tr-TR"]), "kk");
  assert.equal(deviceLang([]), "kk");
  assert.equal(deviceLang([undefined]), "kk");
});

test("the first known language of the list decides", () => {
  assert.equal(deviceLang(["de-DE", "ru", "kk"]), "ru");
  assert.equal(browserLang({ languages: ["ru-KZ", "kk"], language: "kk" }), "ru");
  assert.equal(browserLang({ language: "en-GB" }), "en");
  assert.equal(browserLang(undefined), "kk");
});
