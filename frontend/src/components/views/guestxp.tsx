'use client';
/* Guest XP on screen (lib/guestxp.ts): the Shell's hook that counts a signed-out student's first actions and, after
   sign-in, claims them into the account once; the guest's points chip; the device total for the profile. */
import { useEffect, useRef, useSyncExternalStore } from 'react';
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { hasAccount, useFeature } from '@/components/views/common';
import { ApiError, api, useAccount } from '@/lib/account';
import {
  GUEST_CHANGED, GUEST_KEY, actionsInState, addActions, afterClaimError, claimBody, claimedStore, guestTotal,
  readGuest, writeGuest, type GuestStore,
} from '@/lib/guestxp';
import { awardText, newKey, pointsChanged, type PointsReply } from '@/lib/points';

/* the device copy as an external store: one parsed snapshot until it changes */
let snap: GuestStore | null = null;
const subscribe = (cb: () => void) => {
  const on = (e?: Event) => { if (!e || e.type !== 'storage' || (e as StorageEvent).key === GUEST_KEY) { snap = null; cb(); } };
  window.addEventListener(GUEST_CHANGED, on);
  window.addEventListener('storage', on);
  return () => { window.removeEventListener(GUEST_CHANGED, on); window.removeEventListener('storage', on); };
};
const getSnap = () => (snap ??= readGuest(newKey));
export function useGuestStore(): GuestStore | null {
  return useSyncExternalStore(subscribe, getSnap, () => null);
}
/** the guest XP shown on this device (0 once claimed, or with points switched off) */
export function useGuestXpTotal(): number {
  const on = useFeature('points');
  const s = useGuestStore();
  return on ? guestTotal(s) : 0;
}

/** Shell hook: counts while signed out, claims once after sign-in */
export function useGuestXp() {
  const { S, lang, tt, toast } = useApp();
  const on = useFeature('points');
  const acc = useAccount();
  const guest = acc.loaded && !acc.user;
  const signedIn = hasAccount(acc);
  const nTimetable = S.timetable.length, nDeadlines = S.deadlines.length;
  const nSaved = Object.keys(S.saved).length + Object.keys(S.fav).length;

  // counting: what the device state shows (a finished quiz is reported by the quiz screen itself)
  useEffect(() => {
    if (!on || !guest) return;
    const { store, added } = addActions(readGuest(newKey), actionsInState({ timetable: S.timetable, deadlines: S.deadlines, saved: S.saved, fav: S.fav }), Date.now());
    if (added.length) writeGuest(store);
    // the counts are enough to notice a first class / task / save
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [on, guest, nTimetable, nDeadlines, nSaved]);

  // claiming: once per page load per account, with the device copy's own idempotency key
  const tried = useRef(0);
  const uid = acc.user?.id ?? 0;
  useEffect(() => {
    if (!on || !signedIn || !uid || tried.current === uid) return;
    const cur = readGuest(newKey);
    const body = claimBody(cur);
    if (!body) return;
    tried.current = uid;
    api<PointsReply>('/api/points/guest', { method: 'POST', body, lang }).then(r => {
      writeGuest(claimedStore(cur));
      const text = awardText(r.award, tt);
      if (text) toast(tt(`Қонақ ретінде жинағаныңыз аккаунтқа қосылды: ${text}`, `Набранное гостем добавлено в аккаунт: ${text}`));
      pointsChanged();
    }, (e: unknown) => {
      const status = e instanceof ApiError ? e.status : 0;
      if (afterClaimError(status) === 'close') writeGuest(claimedStore(cur));
    });
  }, [on, signedIn, uid, lang, tt, toast]);
}

/** The points chip of a signed-out student: the device's XP and the sign-in it waits for. Nothing at 0. */
export function GuestPointsChip({ onSignIn }: { onSignIn: () => void }) {
  const { tt } = useApp();
  const xp = useGuestXpTotal();
  if (!xp) return null;
  return (
    <button type="button" className="pts-chip pts-guest" id="guestPointsChip" onClick={onSignIn}
      aria-label={tt(`Құрылғыдағы ${xp} XP. Сақтау үшін кіріңіз`, `${xp} XP на устройстве. Войдите, чтобы сохранить`)}>
      <span className="pts-chip-i"><Icon n="trophy" s={16} /><b className="num">{xp}</b><span className="tiny muted">XP</span></span>
      <span className="pts-chip-i pts-guest-cta">{tt('Кіріп сақтау', 'Войти и сохранить')}</span>
      <Icon n="chev" s={16} className="pts-chip-chev" />
    </button>
  );
}
