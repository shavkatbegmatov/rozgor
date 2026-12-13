/**
 * When Home offers «Yil yakuni», and for which year. This file is the only part of the year summary
 * in the initial bundle (Home imports it), so it stays pure and imports nothing; the screen and its
 * model (yearModel.ts, which re-exports these) load lazily.
 */

/** The first year the contract accepts (`getYearSummary`: earlier — `422 out_of_range`). */
export const YEAR_MIN = 2000;

/**
 * Today's local day key (YYYY-MM-DD, household zone) → the year Home's card opens, or null outside the
 * season: 15–31 December — the year that is ending; all of January — the year just finished.
 */
export function yearCardYear(todayKey: string): number | null {
  const year = Number(todayKey.slice(0, 4));
  const month = Number(todayKey.slice(5, 7));
  const day = Number(todayKey.slice(8, 10));
  if (month === 12 && day >= 15) return year;
  if (month === 1 && year - 1 >= YEAR_MIN) return year - 1;
  return null;
}
