// The light part of features/doccheck/data.ts: which programmes have a vetted document list (so the scholarship and
// internship cards can offer «Құжаттарды дайындау» without loading the lists) and what to keep in mind about a list.
// data.test.ts checks that PROGRAMME_KEYS is exactly the keys of PROGRAMMES.
import type { LText } from '@/lib/types';

/** programme key -> its name (the header title of /prep/<key>) */
export const PROGRAMME_NAMES: Record<string, LText> = {
  'sch-bolashak': { kk: 'Болашақ', ru: 'Болашак', en: 'Bolashak' },
  'sch-chevening': { kk: 'Chevening', ru: 'Chevening', en: 'Chevening' },
  'sch-daad_epos': { kk: 'DAAD EPOS', ru: 'DAAD EPOS', en: 'DAAD EPOS' },
  'sch-gates_cambridge': { kk: 'Gates Cambridge', ru: 'Gates Cambridge', en: 'Gates Cambridge' },
  'sch-stipendium_hungaricum': { kk: 'Stipendium Hungaricum', ru: 'Stipendium Hungaricum', en: 'Stipendium Hungaricum' },
  'sch-gks': { kk: 'Global Korea Scholarship (GKS)', ru: 'Global Korea Scholarship (GKS)', en: 'Global Korea Scholarship (GKS)' },
  'sch-mext': { kk: 'MEXT (Monbukagakusho)', ru: 'MEXT (Monbukagakusho)', en: 'MEXT (Monbukagakusho)' },
  'sch-turkiye_burslari': { kk: 'Türkiye Bursları', ru: 'Türkiye Bursları', en: 'Türkiye Bursları' },
  'sch-csc_china': { kk: 'Chinese Government Scholarship (CSC)', ru: 'Chinese Government Scholarship (CSC)', en: 'Chinese Government Scholarship (CSC)' },
  'sch-knight_hennessy': { kk: 'Knight-Hennessy Scholars', ru: 'Knight-Hennessy Scholars', en: 'Knight-Hennessy Scholars' },
  'gi-j1_intern': { kk: 'J-1 Intern', ru: 'J-1 Intern', en: 'J-1 Intern' },
  'gi-j1_trainee': { kk: 'J-1 Trainee', ru: 'J-1 Trainee', en: 'J-1 Trainee' },
  'gi-un_internship': { kk: 'UN Internship Programme', ru: 'UN Internship Programme', en: 'UN Internship Programme' },
  'gi-erasmus_traineeship': { kk: 'Erasmus+ traineeship', ru: 'Erasmus+ traineeship', en: 'Erasmus+ traineeship' },
  'gi-de_opportunity_card': { kk: 'Chancenkarte (Opportunity Card)', ru: 'Chancenkarte (Opportunity Card)', en: 'Chancenkarte (Opportunity Card)' },
  'gi-bolashak_ns': { kk: 'Болашақ: ғылыми тағылымдама', ru: 'Болашак: научная стажировка', en: 'Bolashak: research internship' },
  'g-work_travel': { kk: 'Work and Travel USA (J-1 SWT)', ru: 'Work and Travel USA (J-1 SWT)', en: 'Work and Travel USA (J-1 SWT)' },
  'g-mobility': { kk: 'Академиялық ұтқырлық (бюджет)', ru: 'Академическая мобильность (бюджет)', en: 'Academic mobility (state budget)' },
  'g-erasmus_exchange': { kk: 'Erasmus+ алмасу', ru: 'Обмен Erasmus+', en: 'Erasmus+ exchange' },
};
export const PROGRAMME_KEYS = Object.keys(PROGRAMME_NAMES);
const KEYS = new Set<string>(PROGRAMME_KEYS);
export const hasProgramme = (key: string) => KEYS.has(key);

const J1 = { kk: 'Бұл — J-1 визасына ортақ құжаттар (Мемдепартаменттің J-1 сайты). Демеуші (sponsor) қосымша құжат сұрауы мүмкін.', ru: 'Это общие документы для визы J-1 (сайт J-1 Госдепартамента). Спонсор может попросить дополнительные.', en: 'These are the common J-1 visa documents (the State Department J-1 site). Your sponsor may ask for more.' };
const ERASMUS = { kk: 'Erasmus+ нұсқаулығы тек осы келісімдерді атайды; қалған құжаттарды жіберуші ЖОО-ң белгілейді.', ru: 'Руководство Erasmus+ называет только эти соглашения; остальные документы определяет ваш вуз.', en: 'The Erasmus+ guide names only these agreements; your sending university sets the other documents.' };

/** a note shown above a programme's list */
export const CAVEATS: Record<string, LText> = {
  'sch-bolashak': { kk: 'Тізім bolashak.gov.kz сайтындағы магистратураға үміткерлерге арналған ресми хабарландырудан (2020). Тапсырар алдында ағымдағы қабылдау хабарландыруынан тексер.', ru: 'Список из официального объявления для претендентов в магистратуру на bolashak.gov.kz (2020). Перед подачей сверьте с текущим объявлением о приёме.', en: 'The list is from the official announcement for master\'s applicants on bolashak.gov.kz (2020). Check it against the current call before you apply.' },
  'sch-mext': { kk: 'Елшілік арқылы ұсыну жолы (MEXT 2027 нұсқаулығы). Қабылдау мерзімін Жапонияның Қазақстандағы елшілігінен қара.', ru: 'Путь через рекомендацию посольства (руководство MEXT 2027). Сроки приёма смотрите у посольства Японии в Казахстане.', en: 'The embassy recommendation track (MEXT 2027 guidelines). Check the intake dates with the Embassy of Japan in Kazakhstan.' },
  'sch-csc_china': { kk: 'Тізім «Халықаралық бағдарламалар орталығының» 2026 жылғы үкіметаралық грант жадынамасынан.', ru: 'Список из памятки АО «Центр международных программ» по межправительственному гранту 2026 года.', en: 'The list is from the Center for International Programs\' 2026 intergovernmental grant guide.' },
  'gi-j1_intern': J1,
  'gi-j1_trainee': J1,
  'g-work_travel': J1,
  'gi-erasmus_traineeship': ERASMUS,
  'g-erasmus_exchange': ERASMUS,
};

/** the programme of a scholarship / graduate internship / guide, when it has a vetted list */
export const schKey = (id: string) => (KEYS.has('sch-' + id) ? 'sch-' + id : null);
export const giKey = (id: string) => (KEYS.has('gi-' + id) ? 'gi-' + id : null);
/** the «Студенттік жол» guides that are programmes: Work and Travel, academic mobility */
export const GUIDE_PROGRAMMES: Record<string, string[]> = { work_travel: ['g-work_travel'], mobility: ['g-mobility', 'g-erasmus_exchange'] };
