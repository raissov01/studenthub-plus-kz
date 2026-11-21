/* ORIGINAL sample content for the exam simulator e2e (exam-bundle/1). Written for these tests in the style of the
   Digital SAT and IELTS Academic Reading; no official or licensed test content. */

const mcq = (number: number, stem: string, options: string[], answer: string, domain: string, en: string) => ({
  number, type: 'mcq', stem, domain,
  data: { options: options.map((text, i) => ({ id: 'ABCD'[i], text })) },
  key: { answer }, explanation: { en, kk: `Түсіндірме: ${en}`, ru: `Объяснение: ${en}` },
});
const spr = (number: number, stem: string, accept: string[], domain: string, en: string) => ({
  number, type: 'spr', stem, domain, key: { accept }, explanation: { en, kk: `Түсіндірме: ${en}`, ru: `Объяснение: ${en}` },
});

export function satBundle(slug: string) {
  return {
    format: 'exam-bundle/1', exam: 'sat',
    form: { slug, title: `SAT-style sample ${slug.slice(-6)}`, kind: 'full', source: 'siva_original', rights_note: 'SIVA original e2e sample, written for the tests' },
    sections: [
      {
        kind: 'rw', title: 'Reading and Writing',
        modules: [{
          stage: 1, variant: 'base', duration_sec: 1920,
          groups: [{
            layout: 'single', instructions: 'Read the text and answer the question.',
            items: [
              mcq(1, 'The bakery on Abay Street opens at six, long before the cafés nearby. By the time office workers arrive, the first trays of bread are already ______, and the shelves look half empty.\n\nWhich choice completes the text with the most logical and precise word or phrase?',
                ['sold out', 'cooling down', 'being baked', 'rising slowly'], 'A', 'craft', 'Half-empty shelves mean the bread is gone: sold out.'),
              mcq(2, 'Students in a city science club counted birds at a lake every Saturday for a year. They found the most species in April, when migrating birds stopped to rest.\n\nWhich choice best states the main idea of the text?',
                ['The club met every Saturday.', 'Bird variety at the lake peaked during migration.', 'April is the warmest month.', 'Birds rest only at lakes.'], 'B', 'information', 'The text links the highest species count to migration.'),
              mcq(3, 'Which choice completes the text so that it conforms to the conventions of Standard English?\n\nThe steppe ______ wide and quiet in the early morning.',
                ['are', 'were', 'is', 'being'], 'C', 'conventions', 'A singular subject takes "is".'),
              mcq(4, 'A town library added evening hours. Visits after 6 p.m. rose, while daytime visits stayed the same.\n\nWhich choice best describes the effect of the change?',
                ['Total visits rose.', 'Daytime visits fell.', 'The library closed earlier.', 'Fewer books were lent.'], 'A', 'information', 'More evening visits and unchanged daytime visits add up to more visits.'),
              mcq(5, 'Which transition best connects the sentences?\n\nThe trail was steep. ______, most of the group reached the top before noon.',
                ['Therefore', 'Nevertheless', 'Similarly', 'For example'], 'B', 'expression', 'The second sentence contrasts with the first.'),
            ],
          }],
        }],
      },
      {
        kind: 'math', title: 'Math',
        modules: [{
          stage: 1, variant: 'base', duration_sec: 2100,
          groups: [{
            layout: 'single',
            items: [
              mcq(1, 'If $3x + 5 = 20$, what is the value of $x$?', ['3', '5', '15', '25'], 'B', 'algebra', '$3x = 15$, so $x = 5$.'),
              mcq(2, 'The function $f$ is defined by $f(x) = x^2 - 4$. What is $f(3)$?', ['5', '9', '13', '-1'], 'A', 'advanced', '$9 - 4 = 5$.'),
              spr(3, 'A recipe uses 3 cups of flour for every 4 cups of milk. How many cups of flour are used per cup of milk?', ['3/4', '.75', '0.75'], 'problem', '$3 / 4 = 0.75$.'),
              spr(4, 'What is the value of $2^5$?', ['32'], 'algebra', '$2^5 = 32$.'),
              mcq(5, 'A rectangle has length 8 and width 3. What is its area?', ['11', '22', '24', '64'], 'C', 'geometry', '$8 \\cdot 3 = 24$.'),
            ],
          }],
        }],
      },
    ],
  };
}

export function ieltsBundle(slug: string) {
  const tf = (number: number, stem: string, answer: string) => ({ number, type: 'tfng', stem, domain: 'tfng', key: { answer }, explanation: { en: `The passage says so: ${answer}.` } });
  return {
    format: 'exam-bundle/1', exam: 'ielts_academic',
    form: { slug, title: `IELTS-style reading ${slug.slice(-6)}`, kind: 'full', source: 'siva_original', rights_note: 'SIVA original e2e sample, written for the tests' },
    sections: [{
      kind: 'reading', title: 'Reading',
      modules: [{
        stage: 1, variant: 'base', duration_sec: 3600,
        stimuli: [{
          ref: 'p1', kind: 'passage', title: 'Lanterns of the Old Bazaar',
          body_html: '<p><strong>A</strong> For most of the last century the covered bazaar was lit by oil lanterns that the stall keepers cleaned every evening.</p><p><strong>B</strong> When the town council installed electric lights, several families kept their lanterns as a reminder of the old market.</p><p><strong>C</strong> Today a small museum near the gate shows the lanterns, and visitors can try to light one under a guide\'s eye.</p>',
        }],
        groups: [
          {
            layout: 'split', stimulus: 'p1', instructions: 'Do the following statements agree with the information given in the passage? Choose TRUE, FALSE or NOT GIVEN.',
            items: [
              tf(1, 'Stall keepers cleaned the lanterns each evening.', 'TRUE'),
              tf(2, 'Every family threw its lanterns away.', 'FALSE'),
              tf(3, 'The museum charges an entry fee.', 'NOT GIVEN'),
            ],
          },
          {
            layout: 'split', stimulus: 'p1', instructions: 'Complete the sentence. Write NO MORE THAN TWO WORDS from the passage.',
            items: [{ number: 4, type: 'gap', stem: 'The museum is located near the ______.', data: { max_words: 2 }, domain: 'completion', key: { accept: ['gate'] }, explanation: { en: 'Paragraph C: near the gate.' } }],
          },
        ],
      }],
    }],
  };
}
