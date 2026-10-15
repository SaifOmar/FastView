// Cursor and selection arithmetic, kept pure so it can be tested without a
// grid. The Gio shell had this in internal/app/keys.go and the selection-restore
// half in its state machine; both are pure decisions and belong with the tests.

/** clampRow moves a row cursor by delta, clamped to [0, count). */
export function clampRow(cur: number, delta: number, count: number): number {
  if (count <= 0) return -1;
  const next = cur + delta;
  if (next < 0) return 0;
  if (next > count - 1) return count - 1;
  return next;
}

/** clampCol moves a cell cursor by delta, clamped to [0, ncols). */
export function clampCol(cur: number, delta: number, ncols: number): number {
  if (ncols <= 0) return -1;
  const next = cur + delta;
  if (next < 0) return 0;
  if (next > ncols - 1) return ncols - 1;
  return next;
}

/**
 * applySelectHint puts the cursor back where it should land once a
 * write-triggered reload finishes. A write invalidates every cached page, so
 * the view reloads from scratch and the cursor has to be restored deliberately:
 *
 *   keep     an UPDATE that does not move the sort position
 *   shiftUp  a DELETE moved every later row up
 *   end      an INSERT, whose row is the last one loaded
 *
 * The reload can come back shorter than the cursor was — the deleted row was
 * the last one — so the result is clamped, never past the end.
 */
export function applySelectHint(hint: string, cur: number, loaded: number): number {
  if (loaded <= 0) return cur;
  // An INSERT lands on the last loaded row whatever the cursor was doing.
  if (hint === "end") return loaded - 1;
  // Nothing was selected, so there is nothing to put back: a reload must not
  // select a row the user never picked.
  if (cur < 0) return -1;
  const want = hint === "shiftUp" ? cur - 1 : cur;
  return Math.min(Math.max(want, 0), loaded - 1);
}

/** extendSelection selects everything between the anchor and a row, inclusive. */
export function extendSelection(anchor: number, to: number): number[] {
  const [lo, hi] = anchor <= to ? [anchor, to] : [to, anchor];
  const out: number[] = [];
  for (let i = lo; i <= hi; i++) out.push(i);
  return out;
}

/** toggleRow adds or removes one row, for a ctrl-click. */
export function toggleRow(selected: ReadonlySet<number>, row: number): Set<number> {
  const next = new Set(selected);
  if (next.has(row)) next.delete(row);
  else next.add(row);
  return next;
}

/** unionRows folds a shift-click's span into the selection. Duplicates cannot
 *  happen: the selection is a set, so extending twice over the same rows is
 *  idempotent rather than a repeat. */
export function unionRows(selected: ReadonlySet<number>, rows: readonly number[]): Set<number> {
  const next = new Set(selected);
  for (const r of rows) next.add(r);
  return next;
}
