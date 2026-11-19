/* Free online courses collected from the Telegram channel «NUcleus — Ядро знаний» (t.me/nucleus_borziyon and the channels it reposts).
   Every entry is one concrete course with the link given in the post; the course itself is free, a certificate is paid
   (cert: 'paid') unless the provider states that it is free (OpenLearn statement of participation, Skill Badge: 'badge'). */
import type { Course } from '@/lib/types';

type Cert = Course['cert'];
const c = (id: string, kk: string, ru: string, en: string, platform: string, url: string, weeks: number, cert: Cert, spec: string[], skills: string[]): Course =>
  ({ id: 'nc' + id, title: { kk, ru, en }, platform, url, weeks, cert, spec, skills });

export const COURSES_NUCLEUS: Course[] = [
  /* Harvard Online (pll.harvard.edu) */
  c('1', 'TinyML негіздері', 'Основы TinyML', 'Fundamentals of TinyML', 'Harvard Online', 'https://pll.harvard.edu/course/fundamentals-tinyml', 5, 'paid', ['it', 'all'], ['python']),
  c('2', 'Деректер ғылымы: визуализация', 'Наука о данных: визуализация', 'Data Science: Visualization', 'Harvard Online', 'https://pll.harvard.edu/course/data-science-visualization/2025-10', 8, 'paid', ['it', 'econ', 'all'], ['data']),
  c('3', 'Python-мен машиналық оқыту және ЖИ', 'Машинное обучение и ИИ на Python', 'Machine Learning and AI with Python', 'Harvard Online', 'https://pll.harvard.edu/course/machine-learning-and-ai-python', 6, 'paid', ['it', 'all'], ['python', 'data']),
  c('4', 'Әділеттілік (Justice)', 'Справедливость (Justice)', 'Justice', 'Harvard Online', 'https://pll.harvard.edu/course/justice/2025-08', 12, 'paid', ['all'], []),
  c('5', 'Бақытты басқару', 'Управление счастьем', 'Managing Happiness', 'Harvard Online', 'https://pll.harvard.edu/course/managing-happiness', 6, 'paid', ['all'], ['comm']),
  /* The Open University (OpenLearn): free statement of participation */
  c('6', 'Эссе және есеп жазу дағдылары', 'Навыки написания эссе и отчётов', 'Essay and Report Writing Skills', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/education-development/essay-and-report-writing-skills', 8, 'badge', ['all'], ['en']),
  c('7', 'Ағылшын тілі: оқу дағдылары', 'Английский: навыки для учёбы', 'English: Skills for Learning', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/education-development/english-skills-learning', 12, 'badge', ['all'], ['en']),
  c('8', 'Шығармашылық жазу және сыни оқу', 'Творческое письмо и критическое чтение', 'Creative Writing and Critical Reading', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/history-the-arts/creative-writing-and-critical-reading/content-section-0', 8, 'badge', ['all'], ['en']),
  c('9', 'Көркем проза жазуды бастау', 'Начало работы над художественной прозой', 'Start Writing Fiction', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/history-the-arts/creative-writing/start-writing-fiction/content-section-0', 8, 'badge', ['all'], ['en']),
  c('10', 'Көшбасшылық бойынша тегін курс', 'Бесплатный курс по лидерству', 'Free course on leadership', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/mod/oucontent/view.php?id=143830', 4, 'badge', ['all'], ['team']),
  c('11', 'Тілді қалай үйренуге болады', 'Как изучать иностранный язык', 'How to learn a language', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/languages/how-learn-language/content-section-overview?active-tab=description-tab', 8, 'badge', ['all'], ['en']),
  c('12', 'Этикалық зерттеуші болу', 'Как стать этичным исследователем', 'Becoming an ethical researcher', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/education-development/becoming-ethical-researcher/content-section-overview?active-tab=description-tab', 4, 'badge', ['all'], []),
  c('13', 'Тағылымдама және басқа жұмыс тәжірибесі', 'Стажировки и другой опыт работы', 'Internships and other work experiences', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/money-business/internships-and-other-work-experiences/content-section-overview?active-tab=description-tab', 6, 'badge', ['all'], ['comm']),
  c('14', 'Жастарға арналған ақшаны басқару', 'Управление деньгами для молодёжи', 'Managing my money for young adults', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/money-business/personal-finance/managing-my-money-young-adults/content-section-overview?active-tab=description-tab', 6, 'badge', ['all'], []),
  c('15', 'Жоғары білімге алғашқы қадамдар', 'Первые шаги в высшем образовании', 'Taking your first steps into higher education', 'OpenLearn (The Open University)', 'https://www.open.edu/openlearn/education-development/taking-your-first-steps-higher-education/content-section-overview?active-tab=description-tab', 8, 'badge', ['all'], []),
  /* edX */
  c('16', 'Академиялық жазу оңай (TUM)', 'Академическое письмо без труда (TUM)', 'Academic Writing Made Easy', 'edX (TU Munich)', 'https://www.edx.org/learn/writing/technische-universitat-munchen-academic-writing-made-easy', 4, 'paid', ['all'], ['en']),
  c('17', 'Академиялық және іскерлік жазу', 'Академическое и деловое письмо', 'Academic and Business Writing', 'edX (UC Berkeley)', 'https://www.edx.org/learn/writing/university-of-california-berkeley-academic-and-business-writing', 5, 'paid', ['all'], ['en', 'comm']),
  c('18', 'Академиялық жазу (Аделаида университеті)', 'Академическое письмо (Университет Аделаиды)', 'Academic Writing', 'edX (University of Adelaide)', 'https://www.edx.org/learn/writing/university-of-adelaide-academic-writing', 4, 'paid', ['all'], ['en']),
  c('19', 'TOEFL-ге дайындық: ішкі нұсқаулық', 'Подготовка к TOEFL: советы изнутри', 'TOEFL Test Preparation: The Insider\'s Guide', 'edX (ETS)', 'https://www.edx.org/learn/test-prep/educational-testing-service-toefl-r-test-preparation-the-insiders-guide', 6, 'paid', ['all'], ['en']),
  /* Coursera */
  c('20', 'Google UX Design кәсіби сертификаты', 'Профессиональный сертификат Google UX Design', 'Google UX Design Professional Certificate', 'Coursera (Google)', 'https://www.coursera.org/professional-certificates/google-ux-design', 24, 'paid', ['all'], ['design']),
  c('21', 'Xbox Graphic Designer сертификаты', 'Сертификат Xbox Graphic Designer', 'Xbox Graphic Designer Certificate', 'Coursera (Microsoft)', 'https://www.coursera.org/professional-certificates/xbox-graphic-designer', 12, 'paid', ['all'], ['design']),
  c('22', 'Графикалық дизайн негіздері', 'Основы графического дизайна', 'Fundamentals of Graphic Design', 'Coursera (CalArts)', 'https://www.coursera.org/learn/fundamentals-of-graphic-design', 6, 'paid', ['all'], ['design']),
  c('23', 'ЖИ көмегімен дизайн негіздері', 'Основы дизайна с ИИ', 'Design Fundamentals with AI', 'Coursera (Adobe)', 'https://www.coursera.org/learn/design-fundamentals-ai', 3, 'paid', ['all'], ['design']),
  c('24', 'Коммуникация дағдылары (Wharton)', 'Навыки коммуникации (Wharton)', 'Wharton: Communication Skills', 'Coursera (University of Pennsylvania)', 'https://www.coursera.org/learn/wharton-communication-skills', 4, 'paid', ['all'], ['comm']),
  c('25', 'Көшбасшылық және ынтымақтастық', 'Лидерство и сотрудничество', 'Leadership and Collaboration', 'Coursera (Northwestern University)', 'https://www.coursera.org/learn/leadership-collaboration', 4, 'paid', ['all'], ['team']),
  c('26', 'Бизнеске арналған деректер талдауы', 'Аналитика данных для бизнеса', 'Data Analytics for Business', 'Coursera (University of Colorado Boulder)', 'https://www.coursera.org/learn/data-analytics-business', 4, 'paid', ['econ', 'it', 'all'], ['data']),
  c('27', 'Жобаны басқару негіздері', 'Основы управления проектами', 'Fundamentals of Project Management', 'Coursera (Johns Hopkins University)', 'https://www.coursera.org/learn/fundamentals-project-management', 4, 'paid', ['all'], ['team']),
  c('28', 'Мәселелерді шешу', 'Решение проблем', 'Problem Solving', 'Coursera (UC Irvine)', 'https://www.coursera.org/learn/problem-solving', 4, 'paid', ['all'], ['team']),
  c('29', 'Generative AI негіздері', 'Основы Generative AI', 'Generative AI Essentials', 'Coursera', 'https://www.coursera.org/learn/generative-ai-essentials', 3, 'paid', ['it', 'all'], ['data']),
  c('30', 'Цифрлық маркетингке кіріспе', 'Введение в цифровой маркетинг', 'Introduction to Digital Marketing', 'Coursera', 'https://www.coursera.org/learn/introduction-digital-marketing', 4, 'paid', ['econ', 'all'], ['sales']),
  c('31', 'Бәріне арналған Generative AI', 'Generative AI для всех', 'Generative AI for Everyone', 'Coursera (DeepLearning.AI)', 'https://www.coursera.org/learn/generative-ai-for-everyone', 1, 'paid', ['all'], ['data']),
  c('32', 'Бәріне арналған жасанды интеллект', 'ИИ для всех', 'AI For Everyone', 'Coursera (DeepLearning.AI)', 'https://www.coursera.org/learn/ai-for-everyone', 4, 'paid', ['all'], ['data']),
  c('33', 'Әл-ауқат ғылымы', 'Наука о благополучии', 'The Science of Well-Being', 'Coursera (Yale)', 'https://www.coursera.org/learn/the-science-of-well-being', 10, 'paid', ['all'], []),
  c('34', 'Қаржы нарықтары', 'Финансовые рынки', 'Financial Markets', 'Coursera (Yale)', 'https://www.coursera.org/learn/financial-markets-global', 7, 'paid', ['econ', 'acc', 'all'], ['econ']),
  c('35', 'Оқуды үйрену (Learning How to Learn)', 'Учимся учиться (Learning How to Learn)', 'Learning How to Learn', 'Coursera (UC San Diego)', 'https://www.coursera.org/learn/learning-how-to-learn', 4, 'paid', ['all'], []),
  c('36', 'Жоба тәуекелдері мен өзгерістерін басқару (орысша)', 'Управление рисками проекта и изменениями', 'Project Risk and Change Management (Russian)', 'Coursera', 'https://www.coursera.org/learn/project-risk-management-ru', 4, 'paid', ['all'], ['team']),
  /* company and platform courses with a free credential */
  c('37', 'Google Cloud: ЖИ бойынша 5 тегін курс (Skill Badge)', 'Google Cloud: 5 бесплатных курсов по ИИ (Skill Badge)', 'Google Cloud: 5 free AI courses (Skill Badge)', 'Google Cloud Skills Boost', 'https://www.skills.google/paths/118', 4, 'badge', ['it', 'all'], ['data']),
  c('38', 'Anthropic: Claude бойынша тегін курстар', 'Anthropic: бесплатные курсы по Claude', 'Anthropic: free courses on Claude', 'Anthropic', 'https://claude.com/resources/courses', 3, 'free', ['it', 'all'], ['python']),
  c('39', 'Building AI: ЖИ-ді практикада қолдану', 'Building AI: ИИ на практике', 'Building AI', 'Elements of AI (University of Helsinki)', 'https://buildingai.elementsofai.com/', 6, 'paid', ['it', 'all'], ['python', 'data']),
  c('40', 'Kaggle Learn: Python, Pandas, SQL мини-курстары', 'Kaggle Learn: мини-курсы по Python, Pandas, SQL', 'Kaggle Learn: Python, Pandas and SQL micro-courses', 'Kaggle', 'https://www.kaggle.com/learn/', 4, 'free', ['it', 'econ', 'all'], ['python', 'data']),
];
