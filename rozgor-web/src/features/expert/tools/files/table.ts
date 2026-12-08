/**
 * Collecting cells into a rectangular table under row and column limits. Pure.
 *
 * A row counts only if some cell in it is non-empty after `trim()`; whitespace is kept in the cell
 * itself. The table is as wide as the rightmost non-empty cell of any kept row, every row padded with
 * ''. A non-empty cell beyond the column limit, or a non-empty row beyond the row limit, sets
 * `truncated` — nothing is ever cut silently.
 *
 * Every kept row carries its own 1-based row number in the source (`lines`, parallel to `rows`): the
 * number the user sees in the spreadsheet, so a row named in the UI can be found in the file although
 * empty rows were dropped. By default the rows are counted as they end (empty ones included); a reader
 * that knows the number (an XLSX row's `r`) passes it, and the count goes on from there.
 */

export interface Limits {
  rows: number;
  cols: number;
}

export interface Table {
  rows: string[][];
  /** Each kept row's 1-based row number in the source. */
  lines: number[];
  truncated: boolean;
}

export class TableBuilder {
  private readonly limits: Limits;
  private readonly rows: string[][] = [];
  private readonly lines: number[] = [];
  private row: string[] = [];
  private last = -1;
  private line = 0;
  private width = 0;
  private truncated = false;

  constructor(limits: Limits) {
    this.limits = limits;
  }

  put(col: number, value: string): void {
    const filled = value.trim() !== '';
    if (col >= this.limits.cols) {
      if (filled) this.truncated = true;
      return;
    }
    if (value === '') return;
    this.row[col] = value;
    if (filled && col > this.last) this.last = col;
  }

  /**
   * Ends the current row (`line`: its number in the source when the reader knows it, else the next
   * one); false once the row limit has cut the table (stop reading).
   */
  endRow(line?: number): boolean {
    const { row, last } = this;
    this.row = [];
    this.last = -1;
    this.line = line !== undefined && line > this.line ? line : this.line + 1;
    if (last < 0) return true;
    if (this.rows.length >= this.limits.rows) {
      this.truncated = true;
      return false;
    }
    this.rows.push(row);
    this.lines.push(this.line);
    this.width = Math.max(this.width, last + 1);
    return true;
  }

  finish(): Table {
    const width = this.width;
    return { rows: this.rows.map((r) => Array.from({ length: width }, (_, i) => r[i] ?? '')), lines: this.lines, truncated: this.truncated };
  }
}
