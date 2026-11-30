export const GAME_POWERS = ['fifty_fifty', 'plus_time', 'double_score', 'skip', 'streak_shield'] as const;
export type GamePower = typeof GAME_POWERS[number];
export interface GameState { used: GamePower[]; hidden: number[]; double: boolean; shield: boolean; streak: number; score: number }
export const emptyGame = (): GameState => ({ used: [], hidden: [], double: false, shield: false, streak: 0, score: 0 });
/** Game points are separate from the API's answer accuracy and account XP. */
export function gameOutcome(state: GameState, credit: number, graded: boolean, elapsed: number, limit: number) {
  let streak = state.streak, shield = state.shield;
  if (graded) {
    if (credit === 1) streak++;
    else if (shield) shield = false;
    else streak = 0;
  }
  const speed = 1 - Math.min(1, Math.max(0, elapsed / Math.max(1, limit))) / 2;
  const bonus = graded && credit === 1 && streak >= 3 ? 100 * Math.min(streak - 2, 5) : 0;
  const gain = graded && credit > 0 ? (Math.round(1000 * credit * speed) + bonus) * (credit === 1 && state.double ? 2 : 1) : 0;
  return { gain, bonus, saved: graded && credit !== 1 && state.shield, state: { ...state, hidden: [], double: false, shield, streak, score: state.score + gain } };
}
