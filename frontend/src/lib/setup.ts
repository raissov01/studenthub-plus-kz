/* «3 қадам → +50 XP»: the profile checklist on «Мен». The steps are read from the account where it has the field
   (the server checks the same fields before it pays, points.ReasonProfileSetup), from the device profile otherwise.
   Pure; tested in setup.test.ts. */

export type SetupStep = 'university' | 'study' | 'trust';
export const SETUP_STEPS: SetupStep[] = ['university', 'study', 'trust'];
export const SETUP_XP = 50;

export interface SetupInput {
  signedIn: boolean;
  /** the account's fields (null when signed out) */
  account: { university: string | null; faculty: string | null; course: number | null; telegram: boolean; verified: boolean } | null;
  /** the device profile */
  device: { spec: string; course: number };
}

/** which steps are done */
export function setupDone(i: SetupInput): Record<SetupStep, boolean> {
  const a = i.signedIn ? i.account : null;
  return {
    university: !!a?.university?.trim(),
    // signed in: what the server knows (the claim checks it); signed out: the device profile
    study: a ? !!a.faculty?.trim() && !!a.course : !!i.device.spec && !!i.device.course,
    trust: !!a && (a.verified || a.telegram),
  };
}

export function setupCount(d: Record<SetupStep, boolean>): number {
  return SETUP_STEPS.filter(s => d[s]).length;
}

/** stroke-dasharray of the progress ring: the done share of the circumference */
export function ringDash(done: number, total: number, r: number): string {
  const c = 2 * Math.PI * r;
  const part = total > 0 ? Math.max(0, Math.min(1, done / total)) : 0;
  return `${(c * part).toFixed(2)} ${c.toFixed(2)}`;
}
