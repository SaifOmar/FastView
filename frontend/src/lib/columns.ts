// Column geometry. The grid lays every column out absolutely, so the offsets
// have to be exact and cheap: a table with 200 columns still only sums once.

import type { SessionState } from "../state/session";

export const ROW_H = 28;
export const PAGE_SIZE = 500;
export const DEFAULT_WIDTH = 120;
export const FIRST_WIDTH = 220;
export const MIN_WIDTH = 48;
/** The resize grip's hit area, deliberately wider than the 1px line it moves. */
export const GRIP = 6;

/** OVERSCAN is how many rows above and below the viewport stay mounted. */
export const OVERSCAN = 8;

/**
 * widthsFor is the width of every column in effect: the defaults, with the
 * user's resized widths drawn over them.
 *
 * The store is treated as sparse on both ends. A missing entry keeps the default
 * for that column, and an entry naming a column the schema no longer has is
 * ignored — so a resize of one column sticks, and an ALTER underneath the session
 * does not misalign the grid. The earlier shape, which demanded that the stored
 * map carry every column, threw the whole store away the first time only one
 * column was dragged.
 */
export function widthsFor(state: SessionState): number[] {
  const cols = state.node?.columns ?? state.queryCols;
  if (cols.length === 0) return [];
  const stored = state.widths[state.nodeKey];
  return cols.map((c, i) => clampWidth(stored?.[c.name] ?? defaultWidth(i, c.encoding)));
}

/** defaultWidth gives the first text column room and everything else a fixed size. */
function defaultWidth(i: number, encoding: string): number {
  if (i === 0 && encoding !== "base64") return FIRST_WIDTH;
  return DEFAULT_WIDTH;
}

export function clampWidth(w: number): number {
  return Math.max(MIN_WIDTH, Math.round(w));
}

/** totalWidth is the canvas width, which is also how far it can scroll. */
export function totalWidth(widths: number[]): number {
  return widths.reduce((a, b) => a + b, 0);
}

/** offsets is the left edge of each column. */
export function offsets(widths: number[]): number[] {
  const out: number[] = [];
  let x = 0;
  for (const w of widths) {
    out.push(x);
    x += w;
  }
  return out;
}

/** columnAtX is the column under a content x position, or -1 past the last. */
export function columnAtX(widths: number[], x: number): number {
  let at = 0;
  for (let i = 0; i < widths.length; i++) {
    if (x >= at && x < at + widths[i]) return i;
    at += widths[i];
  }
  return -1;
}

/**
 * rowAtY is the row under a content y position.
 *
 * Both coordinates are measured against the canvas — the element the rows are
 * positioned in — rather than against the scroll container. The column header
 * lives inside that container, so measuring from its top edge made every click
 * land one row lower than the row actually under the pointer.
 */
export function rowAtY(y: number, count: number): number {
  if (y < 0) return -1;
  const row = Math.floor(y / ROW_H);
  if (row >= count) return -1;
  return row;
}

/** windowRows is the slice of rows to mount for a viewport. */
export function windowRows(scrollTop: number, viewportH: number, count: number): { first: number; last: number } {
  const first = Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN);
  const visible = Math.ceil(viewportH / ROW_H) + OVERSCAN * 2;
  return { first, last: Math.min(count, first + visible) };
}

/** visibleRowCount is how many rows fit, which is what PageUp and PageDn move. */
export function visibleRowCount(viewportH: number): number {
  return Math.max(1, Math.floor(viewportH / ROW_H));
}
