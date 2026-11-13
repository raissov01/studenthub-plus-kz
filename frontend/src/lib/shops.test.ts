import { test } from "node:test";
import assert from "node:assert/strict";
import { isSampleShop, liveShops } from "./shops";

// the shops prod had on 2026-11-14 (/api/cafes, /api/print/shops)
const demoCafe = { isDemo: true, nameKk: "Демо кофейня", nameRu: "Демо кофейня", placeKk: "Үлгі: тапсырыс нақты орындалмайды", placeRu: "Пример: заказы не выполняются" };
const demoPrint = { nameKk: "Демо полиграфия", nameRu: "Демо полиграфия", placeKk: "Үлгі: тапсырыс нақты орындалмайды", placeRu: "Пример: заказы не выполняются" };
const seeded = { isDemo: true, nameKk: "Demo Coffee", nameRu: "Demo Coffee", placeKk: "1-қабат, фойе (үлгі)", placeRu: "1 этаж, фойе (пример)" };
const real = { isDemo: false, nameKk: "Тест кофейня", nameRu: "Тест кофейня", placeKk: "1-қабат", placeRu: "1 этаж" };
const realPrint = { nameKk: "Copy Center", nameRu: "Копи-центр", placeKk: "Бас ғимарат, 104", placeRu: "Главный корпус, 104" };

test("sample shops: by the API flag or by what the name and place say", () => {
  assert.ok(isSampleShop(demoCafe));
  assert.ok(isSampleShop(demoPrint));
  assert.ok(isSampleShop(seeded));
  assert.ok(isSampleShop({ nameKk: "Кофехана", placeRu: "Sample shop" }));
  assert.ok(!isSampleShop(real));
  assert.ok(!isSampleShop(realPrint));
  // words that only contain the markers are not markers: «Демократия», «например», «Пример» without a colon
  assert.ok(!isSampleShop({ nameKk: "Демократия кафесі", nameRu: "Кафе «Например»", placeRu: "Например, у входа" }));
  assert.ok(!isSampleShop({}));
});

test("liveShops hides samples unless this is a demo build", () => {
  assert.deepEqual(liveShops([demoCafe, real, seeded], false), [real]);
  assert.deepEqual(liveShops([demoPrint], false), []);
  assert.deepEqual(liveShops([demoCafe, real], true), [demoCafe, real]);
  assert.deepEqual(liveShops([], false), []);
});
