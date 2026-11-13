/* Campus cafés and print shops on the student side: a sample («Демо») shop is a showcase, not a real place to order,
   so real students never see one — the list, the home shortcut and the home tiles act as if it did not exist, and an
   empty list shows «coming soon» with a partner link. Only a demo build (/api/config sampleShops,
   SHOW_SAMPLE_SHOPS=true) lists them. A shop is a sample when the API marks it (café isDemo) or when its name or
   place says so (the print shop has no flag: «Демо полиграфия», «Үлгі: тапсырыс нақты орындалмайды»). Pure. */

export interface ShopLike {
  isDemo?: boolean;
  nameKk?: string; nameRu?: string;
  placeKk?: string; placeRu?: string;
  noteKk?: string; noteRu?: string;
}

/** «Демо …», «Demo …», «… (үлгі)», «Үлгі: …», «Пример: …», «Sample …» */
const SAMPLE = /(^|[^\p{L}])(демо|demo|үлгі|sample)([^\p{L}]|$)|(^|[^\p{L}])пример\s*:/iu;

export function isSampleShop(s: ShopLike): boolean {
  if (s.isDemo) return true;
  return [s.nameKk, s.nameRu, s.placeKk, s.placeRu].some(t => !!t && SAMPLE.test(t));
}

/** the shops a student sees: real ones only, unless this is a demo build */
export function liveShops<T extends ShopLike>(list: readonly T[], samples: boolean): T[] {
  return samples ? [...list] : list.filter(s => !isSampleShop(s));
}
