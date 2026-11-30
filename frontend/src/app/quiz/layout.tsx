import type { ReactNode } from 'react';
import { QuizGate } from '@/components/quiz/common';
import './quiz.css';

export default function Layout({ children }: { children: ReactNode }) {
  return <QuizGate>{children}</QuizGate>;
}
