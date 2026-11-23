import { test, expect, onboard, fits, label, withContent } from './fixtures';

// GPA calculator «Симулятор»: live what-if, target mode, own threshold chip and retake effect, all on this device.
test('GPA simulator: what-if, threshold, target and retake', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await withContent(page, { jobs: [], opportunities: [], discounts: [], events: [], places: [] });
  await onboard(page, lang);
  await page.goto('/gpa');
  await page.locator('#gpaAdd').click();
  await page.getByLabel(t('Баға (әріп немесе балл)', 'Оценка (буква или балл)')).fill('A');
  await page.getByLabel(t('Баға (әріп немесе балл)', 'Оценка (буква или балл)')).blur();
  await page.locator('#gsGpa').fill('3');
  await page.locator('#gsGpa').blur();
  await page.locator('#gsCr').fill('60');
  await page.locator('#gsCr').blur();
  await expect(page.locator('#gsSem')).toHaveText('4.00');
  await expect(page.locator('#gsNew')).toHaveText('3.08');
  await expect(page.locator('#gsDelta')).toContainText('+0.08');
  // a score becomes its letter
  const grade = page.getByLabel(t('Баға (әріп немесе балл)', 'Оценка (буква или балл)'));
  await grade.fill('87'); await grade.blur();
  await expect(grade).toHaveValue('B+');
  await expect(page.locator('#gsSem')).toHaveText('3.33');
  // own threshold, never preset
  await expect(page.locator('#gsThrState')).toContainText(t('Шек көрсетілмеген', 'Порог не задан'));
  await page.locator('#gsThr').fill('3.5'); await page.locator('#gsThr').blur();
  await expect(page.locator('#gsThrState')).toContainText(t('жетпейді', 'Не дотягивает'));
  // target mode: 3.5 over 5 more credits is out of reach from 3.0 / 60
  await page.locator('#gTarget').fill('3.5'); await page.locator('#gTarget').blur();
  await expect(page.locator('#gsTarget')).toContainText(/4\.00/);
  await page.locator('#gTarget').fill('3.05'); await page.locator('#gTarget').blur();
  await expect(page.locator('#gsTarget')).toContainText('A-');
  // retake
  await page.locator('#gsPastAdd').click();
  await expect(page.locator('#gsRetSub')).toBeVisible();
  await fits(page);
  await page.reload();
  await expect(page.locator('#gsThr')).toHaveValue('3.5');
});
