import { test } from "node:test";
import assert from "node:assert/strict";
import { payText } from "./domain";
import type { I18n } from "./format";
import type { Job } from "./types";

const I = { lang: "ru", tt: (_kk: string, ru: string) => ru } as unknown as I18n;

test("a job without a stated salary shows «По договорённости», never 0 ₸", () => {
  const t = payText({ pay: 0, per: "month", hours: 0 } as Job, I);
  assert.equal(t.main, "По договорённости");
  assert.equal(t.sub, "");
  assert.notEqual(payText({ pay: 150000, per: "month", hours: 0 } as Job, I).main, "По договорённости");
});

test("a shift pay without hours does not say «0 ч»", () => {
  assert.equal(payText({ pay: 8000, per: "shift", hours: 0 } as Job, I).sub, "за смену");
  assert.equal(payText({ pay: 8000, per: "shift", hours: 6 } as Job, I).sub, "за смену · 6 ч");
});
