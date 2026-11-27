'use client';
/* What Platonus told the server (course, institute, programme, the student card's name) goes into the device profile as
   soon as the account is loaded, on any screen. Only empty device fields are filled, so what the student typed stays.
   When course and institute are known afterwards the first-run sheet has nothing left to ask, so the device counts as
   onboarded (the Shell then never opens it). */
import { useEffect } from 'react';
import { useAccount } from '@/lib/account';
import { instituteByKey, programmeByCode, specCategory } from '@/lib/data/katu';
import { profileFill, profileKnown } from '@/lib/platonus-view';
import { getState, update } from '@/lib/store';

export function usePlatonusProfileFill() {
  const acc = useAccount();
  const user = acc.loaded && acc.user?.platonusLinked ? acc.user : null;
  useEffect(() => {
    if (!user) return;
    const fill = (p: Parameters<typeof profileFill>[0]) => profileFill(p, user, k => !!instituteByKey(k), (i, c) => specCategory(i, c), c => !!programmeByCode(c));
    const f = fill(getState().profile);
    if (!f && (getState().onboarded || !profileKnown(getState().profile))) return;
    update(st => {
      Object.assign(st.profile, fill(st.profile) ?? {});
      if (!st.onboarded && profileKnown(st.profile)) st.onboarded = true;
    });
  }, [user]);
}
