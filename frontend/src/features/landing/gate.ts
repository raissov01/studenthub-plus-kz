/* First-visit gate for the public landing /welcome. A visitor on «/» who has never dismissed the landing and shows no
   sign of an existing user is sent to /welcome before the first paint (an inline script in <head>, so the app never
   flashes). «Бастау» on the landing sets the flag and goes to «/». The script is a plain string (it runs before React);
   gate.test.ts runs it against a fake window. Everything is wrapped in try/catch: no storage, no redirect. */

export const LANDING_KEY = 'studenthub.landing';
export const LANDING_PATH = '/welcome';

/** «don't show the landing again» (CTA, or the visitor turns out to have an account) */
export function dismissLanding() {
  try { window.localStorage.setItem(LANDING_KEY, '1'); } catch { /* storage unavailable: the landing may show once more */ }
}

/* Who is NOT sent to the landing:
   - the flag is set;
   - the device already has a profile (studenthub.v1 / studygo.v1 with onboarded) or a saved account answer (siva.read.*,
     lib/offline.ts): a signed-in or returning user;
   - the URL carries a hash (Telegram Mini App launch parameters, old #/ links) or a query (referral ?ref=, ?google= return);
   - search-engine and link-preview bots, which should see «/» as it is. */
export const landingGateScript = `try{var l=location;if(l.pathname==='/'&&!l.hash&&!l.search&&!/bot|crawl|spider|slurp|facebookexternalhit|preview/i.test(navigator.userAgent)){var w=localStorage,go=!w.getItem('${LANDING_KEY}');if(go){var s=w.getItem('studenthub.v1')||w.getItem('studygo.v1');if(s){try{if(JSON.parse(s).onboarded)go=false}catch(e){}}}if(go){for(var i=0;i<w.length;i++){var k=w.key(i);if(k&&k.indexOf('siva.read.')===0){go=false;break}}}if(go)l.replace('${LANDING_PATH}')}}catch(e){}`;
