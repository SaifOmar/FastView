import { describe, expect, it } from "vitest";

import { dirty, newSession, reducer, type SessionState, type WireNode } from "./session";

const node = (over: Partial<WireNode> = {}): WireNode => ({
  kind: "table",
  schema: "",
  name: "things",
  key: "things",
  estRows: 1000,
  writable: true,
  pkCol: "id",
  columns: [
    { name: "id", dbType: "INTEGER", nullable: false, isPK: true, editable: true, encoding: "text" },
    { name: "name", dbType: "TEXT", nullable: true, isPK: false, editable: true, encoding: "text" },
  ],
  ...over,
});

/** A session with a table selected and one page of three rows loaded. */
function loaded(gen = 1, rows: (string | null)[][] = [["1", "one"], ["2", "two"], ["3", null]]): SessionState {
  let s = newSession("s1", "sqlite", "demo.db");
  s = reducer(s, { type: "catalog", payload: { session: "s1", kind: "sqlite", label: "demo.db", nodes: [node()] } });
  s = reducer(s, { type: "selectNode", key: "things" });
  s = reducer(s, { type: "stream", payload: { session: "s1", gen, reason: "select", select: "", advance: 0 } });
  return reducer(s, {
    type: "page",
    payload: { session: "s1", gen, offset: 0, rows, ms: 4, final: true, loaded: rows.length },
  });
}

describe("session reducer: pages", () => {
  it("appends pages in order and stops loading on the last", () => {
    let s = newSession("s1", "sqlite", "demo.db");
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 7, reason: "select", select: "", advance: 0 } });
    expect(s.loading).toBe(true);

    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 7, offset: 0, rows: [["1", "a"]], ms: 3, final: false, loaded: 1 },
    });
    expect(s.rows).toHaveLength(1);
    expect(s.loading).toBe(true);

    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 7, offset: 1, rows: [["2", "b"]], ms: 2, final: true, loaded: 2 },
    });
    expect(s.rows).toHaveLength(2);
    expect(s.loading).toBe(false);
  });

  it("drops a page from a superseded generation", () => {
    let s = loaded(1);
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 2, reason: "sort", select: "", advance: 0 } });
    const before = s.rows.length;
    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 1, offset: before, rows: [["9", "stale"]], ms: 1, final: true, loaded: 99 },
    });
    expect(s.rows).toHaveLength(0);
  });

  it("ignores a page that does not continue the stream", () => {
    const s = loaded(1);
    const after = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 1, offset: 99, rows: [["x", "y"]], ms: 1, final: true, loaded: 100 },
    });
    expect(after.rows).toHaveLength(s.rows.length);
  });
});

describe("session reducer: cursors", () => {
  it("clamps the cursor to the loaded rows", () => {
    let s = loaded();
    s = reducer(s, { type: "setCursor", row: 99, col: 99 });
    expect(s.selRow).toBe(2);
    expect(s.col).toBe(1);
  });

  it("has no cell cursor on a table with no columns", () => {
    let s = newSession("s1", "sqlite", "demo.db");
    s = reducer(s, { type: "selectNode", key: "nothing" });
    s = reducer(s, { type: "setCursor", row: 0, col: 0 });
    expect(s.col).toBe(-1);
  });

  it("builds a multi-selection with shift and toggles with ctrl", () => {
    let s = loaded();
    s = reducer(s, { type: "selectRow", row: 0, extend: false, toggle: false });
    s = reducer(s, { type: "selectRow", row: 2, extend: true, toggle: false });
    expect(s.selection).toEqual([0, 1, 2]);

    // A plain click collapses it back to one row.
    s = reducer(s, { type: "selectRow", row: 1, extend: false, toggle: false });
    expect(s.selection).toEqual([1]);

    // A ctrl-click takes one row in or out and leaves the rest alone.
    s = reducer(s, { type: "selectRow", row: 0, extend: false, toggle: false });
    s = reducer(s, { type: "selectRow", row: 2, extend: false, toggle: true });
    expect(s.selection).toEqual([0, 2]);
    s = reducer(s, { type: "selectRow", row: 0, extend: false, toggle: true });
    expect(s.selection).toEqual([2]);
  });
});

describe("session reducer: the editor field", () => {
  it("shows the selected cell, and NULL as the token", () => {
    let s = loaded();
    s = reducer(s, { type: "setCursor", row: 0, col: 1 });
    expect(s.field).toBe("one");
    s = reducer(s, { type: "setCursor", row: 2, col: 1 });
    expect(s.field).toBe("NULL");
  });

  it("keeps an unsaved edit when the cursor moves", () => {
    let s = loaded();
    s = reducer(s, { type: "setCursor", row: 0, col: 1 });
    s = reducer(s, { type: "editor", text: "edited" });
    expect(dirty(s)).toBe(true);
    s = reducer(s, { type: "setCursor", row: 1, col: 1 });
    expect(s.field).toBe("edited");
  });

  it("shows an empty string as empty, not as NULL", () => {
    let s = loaded(1, [["1", ""]]);
    s = reducer(s, { type: "setCursor", row: 0, col: 1 });
    expect(s.field).toBe("");
    expect(dirty(s)).toBe(false);
  });
});

describe("session reducer: writing", () => {
  it("adds a blank row for an insert and remembers its values", () => {
    let s = loaded();
    s = reducer(s, { type: "beginInsert", row: 3 });
    expect(s.rows).toHaveLength(4);
    expect(s.pendingRow).toBe(3);
    expect(s.selRow).toBe(3);
    // The key is not the column to open on: it is assigned by the database.
    expect(s.col).toBe(1);

    s = reducer(s, { type: "setPendingValue", col: "name", value: "typed" });
    expect(s.rows[3][1]).toBe("typed");
    expect(s.pendingValues).toEqual({ name: "typed" });
  });

  it("drops an unfinished row on discard, without writing anything", () => {
    let s = loaded();
    s = reducer(s, { type: "beginInsert", row: 3 });
    s = reducer(s, { type: "setPendingValue", col: "name", value: "typed" });
    s = reducer(s, { type: "discardInsert" });
    expect(s.rows).toHaveLength(3);
    expect(s.pendingRow).toBe(-1);
    expect(s.pendingValues).toEqual({});
  });
});

describe("session reducer: the cursor after a write", () => {
  it("keeps the row for an update", () => {
    let s = loaded();
    s = reducer(s, { type: "setCursor", row: 2, col: 0 });
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 2, reason: "write", select: "keep", advance: 0 } });
    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 2, offset: 0, rows: [["1", "one"], ["2", "two"], ["3", "three"]], ms: 2, final: true, loaded: 3 },
    });
    expect(s.selRow).toBe(2);
  });

  it("shifts up for a delete", () => {
    let s = loaded();
    s = reducer(s, { type: "setCursor", row: 2, col: 0 });
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 2, reason: "write", select: "shiftUp", advance: 0 } });
    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 2, offset: 0, rows: [["1", "one"], ["2", "two"]], ms: 2, final: true, loaded: 2 },
    });
    expect(s.selRow).toBe(1);
  });

  it("goes to the end for an insert, then steps on when Enter committed it", () => {
    let s = loaded();
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 2, reason: "write", select: "end", advance: 1 } });
    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 2, offset: 0, rows: [["1", "one"], ["2", "two"], ["3", "three"], ["4", "four"]], ms: 2, final: true, loaded: 4 },
    });
    // end lands on 3, and an Enter commit moves one further, clamped to the end.
    expect(s.selRow).toBe(3);
  });

  it("consumes the intent, so an ordinary reload keeps the cursor but not the hint", () => {
    let s = loaded();
    s = reducer(s, { type: "setCursor", row: 0, col: 0 });
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 2, reason: "write", select: "end", advance: 0 } });
    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 2, offset: 0, rows: [["1", "one"], ["2", "two"]], ms: 1, final: true, loaded: 2 },
    });
    expect(s.selRow).toBe(1);

    // A plain refresh keeps the cursor where the user left it. The old shell
    // dropped it to the top of the table on every reload, because the intent
    // was applied to a cursor the reset had already cleared.
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 3, reason: "refresh", select: "", advance: 0 } });
    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 3, offset: 0, rows: [["1", "one"], ["2", "two"], ["3", "three"]], ms: 1, final: true, loaded: 3 },
    });
    expect(s.selRow).toBe(1);

    // And it clamps when the reload came back shorter than the cursor.
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 4, reason: "refresh", select: "", advance: 0 } });
    s = reducer(s, {
      type: "page",
      payload: { session: "s1", gen: 4, offset: 0, rows: [["1", "one"]], ms: 1, final: true, loaded: 1 },
    });
    expect(s.selRow).toBe(0);
  });
});

describe("session reducer: misc", () => {
  it("cycles the sort through ascending, descending and off", () => {
    let s = loaded();
    s = reducer(s, { type: "toggleSort", col: "name" });
    expect([s.sortCol, s.sortDir]).toEqual(["name", 1]);
    s = reducer(s, { type: "toggleSort", col: "name" });
    expect([s.sortCol, s.sortDir]).toEqual(["name", 2]);
    s = reducer(s, { type: "toggleSort", col: "name" });
    expect([s.sortCol, s.sortDir]).toEqual(["", 0]);
  });

  it("clears sort and filter when another table is picked", () => {
    let s = loaded();
    s = reducer(s, { type: "toggleSort", col: "name" });
    s = reducer(s, { type: "applyFilter", text: "id > 1" });
    s = reducer(s, { type: "selectNode", key: "things" });
    expect(s.sortCol).toBe("");
    expect(s.filter).toBe("");
    expect(s.filterText).toBe("");
  });

  it("keeps column widths per table", () => {
    let s = loaded();
    s = reducer(s, { type: "widths", widths: { things: { name: 240 } } });
    s = reducer(s, { type: "selectNode", key: "things" });
    expect(s.widths.things?.name).toBe(240);
  });
});
