import type { Question } from '@/lib/quiz-api';

export function isCorrectOption(q: Question, index: number): boolean {
  if (q.type === 'mcq_multi') return !!q.correctIndexes?.includes(index);
  return (q.type === 'mcq' || q.type === 'dropdown') && q.correctIndex === index;
}

export function removeOption(q: Question, index: number): Question {
  if (q.options?.[index] === undefined) return q;
  const options = q.options.filter((_, i) => i !== index);
  const shift = (i: number) => i > index ? i - 1 : i;
  if (q.type === 'mcq_multi') {
    const correctIndexes = q.correctIndexes?.filter(i => i !== index).map(shift);
    return { ...q, options, correctIndexes };
  }
  if (q.type === 'mcq' || q.type === 'dropdown') {
    const correctIndex = q.correctIndex === undefined || q.correctIndex === index
      ? undefined
      : shift(q.correctIndex);
    return { ...q, options, correctIndex };
  }
  return { ...q, options };
}

export function removeZone(q: Question, id: string): Question {
  const zones = q.zones?.filter(zone => zone.id !== id);
  return { ...q, zones, correctZone: q.correctZone === id ? undefined : q.correctZone };
}

/** Checks keys that refer to an editable list of options or zones, including nested MCQs. */
export function hasAnswerSelection(q: Omit<Question, 'id'>): boolean {
  const inRange = (i: number | undefined) =>
    i !== undefined && Number.isInteger(i) && i >= 0 && i < (q.options?.length ?? 0);
  switch (q.type) {
    case 'mcq':
    case 'dropdown':
      return inRange(q.correctIndex);
    case 'mcq_multi':
      return !!q.correctIndexes?.length && q.correctIndexes.every(inRange);
    case 'hotspot':
      return !!q.correctZone && !!q.zones?.some(zone => zone.id === q.correctZone);
    case 'comprehension':
      return (q.subQuestions ?? []).every(hasAnswerSelection);
    default:
      return true;
  }
}
