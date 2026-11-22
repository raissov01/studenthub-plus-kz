/* First-visit gate for the public landing /welcome. A visitor on «/» who has never dismissed the landing and shows no
   sign of an existing user is sent to /welcome before the first paint (an inline script in <head>, so the app never
   flashes). «Бастау» on the landing sets the flag and goes to «/». The script is a plain string (it runs before React);
   gate.test.ts runs it against a fake window. Everything is wrapped in try/catch: no storage, no redirect. */

export const LANDING_KEY = 'studenthub.landing';
export const LANDING_PATH = '/welcome';
/** set (sessionStorage) by the gate just before it redirects: only such a visit may be sent on to «/» when it turns out to be signed in */
export const AUTO_KEY = 'studenthub.landing.auto';

/** «don't show the landing again» (CTA, or the visitor turns out to have an account) */
export function dismissLanding() {
  try { window.localStorage.setItem(LANDING_KEY, '1'); } catch { /* storage unavailable: the landing may show once more */ }
}

/* Who is NOT sent to the landing:
   - the flag is set;
   - the device already has a profile (studenthub.v1 / studygo.v1 with onboarded) or a saved account answer (siva.read.*,
     lib/offline.ts): a signed-in or returning user;
   - the URL carries a hash (Telegram Mini App launch parameters, old #/ links) or a query (referral ?ref=, ?google= return);
   - the Telegram Mini App (sessionStorage studenthub.inTelegram, TelegramWebviewProxy: the hash can vanish on reload)
     and an installed PWA (display-mode: standalone, iOS navigator.standalone);
   - search-engine, Lighthouse and link-preview bots, which should see «/» as it is. */
export const landingGateScript = `try{var l=location,w=window,n=navigator;if(l.pathname==='/'&&!l.hash&&!l.search&&!/bot|crawl|spider|slurp|facebookexternalhit|preview|lighthouse|inspectiontool/i.test(n.userAgent)&&!w.TelegramWebviewProxy&&!n.standalone&&!(w.matchMedia&&w.matchMedia('(display-mode: standalone)').matches)&&!sessionStorage.getItem('studenthub.inTelegram')){var q=localStorage,go=!q.getItem('${LANDING_KEY}');if(go){var s=q.getItem('studenthub.v1')||q.getItem('studygo.v1');if(s){try{if(JSON.parse(s).onboarded)go=false}catch(e){}}}if(go){for(var i=0;i<q.length;i++){var k=q.key(i);if(k&&k.indexOf('siva.read.')===0){go=false;break}}}if(go){sessionStorage.setItem('${AUTO_KEY}','1');l.replace('${LANDING_PATH}')}}}catch(e){}`;
