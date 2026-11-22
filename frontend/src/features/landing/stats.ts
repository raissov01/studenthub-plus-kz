/* The real numbers on the landing. Materials and courses are counted from the repo's own data at build time. The
   opportunities, grants, clubs and discounts live in the production database (backend/data/*.json is empty on purpose),
   so those four are a snapshot taken by the owner on SNAPSHOT.asOf: refresh them when the landing is redeployed.
   Nothing here is invented: no user counts, ratings or reviews. */
import { MATERIALS } from '@/lib/data/materials';
import { COURSES } from '@/lib/data/static';

export interface LandingStats {
  opportunities: number; grants: number; courses: number; clubs: number; materials: number; discounts: number;
  /** date of the database snapshot, ISO */
  asOf: string;
}

export const SNAPSHOT = { asOf: '2026-11-20', opportunities: 219, grants: 151, clubs: 49, discounts: 34 } as const;

export function landingStats(): LandingStats {
  return { ...SNAPSHOT, courses: COURSES.length, materials: MATERIALS.length };
}
