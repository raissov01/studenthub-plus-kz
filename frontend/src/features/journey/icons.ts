/* guide key -> icon of the timeline rows (names from lib/icons.ts); unknown keys fall back to 'target' */
import type { IconName } from '@/lib/icons';

const GUIDE_ICON: Record<string, IconName> = {
  work_travel: 'bag', internship: 'briefcase', mobility: 'globe', research: 'course', certificates: 'award', military: 'shield',
  ielts: 'file', extra_language: 'chat', savings: 'coin', investing: 'chart', freelance: 'bolt', student_perks: 'tag',
  public_speaking: 'mic', eq: 'heart', time_soft: 'clock', meetup: 'users', mentor: 'mentor', recommenders: 'doc',
  linkedin_portfolio: 'folder', checkup: 'health', sport: 'sport', hobby: 'spark', travel: 'map', debate: 'megaphone',
  volunteering: 'gift', student_orgs: 'building', hackathons: 'trophy', summer_schools: 'sun', photos: 'camera', journal: 'book',
  meaningful: 'flag', masters_abroad: 'cap', grad_internship_abroad: 'globe',
};

export const guideIcon = (key: string): IconName => GUIDE_ICON[key] ?? 'target';
