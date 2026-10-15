import { describe, expect, it } from "vitest";

import { dirty, newSession, reducer, type SessionState, type WireNode } from "./session";

const node = (): WireNode => ({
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
});

function loaded(gen = 1, rows: (string | null)[][] = [["1", "one"], ["2", "two"], ["3", null]]): SessionState {
  let s = newSession("s1", "sqlite", "demo.db");
  s = reducer(s, { type: "catalog", payload: { session: "s1", kind: "sqlite", label: "demo.db", nodes: [node()] } });
  s = reducer(s, { type: "selectNode", key: "things" });
  s = reducer(s, { type: "stream", payload: { session: "s1", gen, reason: "select", select: "", advance: 0, replace: true } });
  return reducer(s, {
    type: "page",
    payload: { session: "s1", gen, offset: 0, rows, ms: 4, final: true, loaded: rows.length, replace: true },
  });
}

describe("inline editing", () => {
  it("opens on a cell and loads its value into the field", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 1, col: 1 });
    expect(s.editing).toEqual({ row: 1, col: 1 });
    expect(s.field).toBe("two");
    // Opening an editor selects the cell it is on: the two must not disagree.
    expect(s.selRow).toBe(1);
    expect(s.col).toBe(1);
    expect(dirty(s)).toBe(false);
  });

  it("shows NULL as the NULL token, and can commit it back", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 2, col: 1 });
    expect(s.field).toBe("NULL");
    // An untouched NULL field is clean, so Save is greyed and nothing is written.
    expect(dirty(s)).toBe(false);
    s = reducer(s, { type: "editor", text: "now set" });
    expect(dirty(s)).toBe(true);
  });

  it("closes without discarding an edit, so the bar can still save it", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 0, col: 1 });
    s = reducer(s, { type: "editor", text: "typed" });
    s = reducer(s, { type: "cancelEdit" });
    expect(s.editing).toBeNull();
    expect(s.field).toBe("typed");
    expect(dirty(s)).toBe(true);
  });

  it("restores the cell when an untouched edit is cancelled", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 0, col: 1 });
    s = reducer(s, { type: "cancelEdit" });
    expect(s.field).toBe("one");
    expect(dirty(s)).toBe(false);
  });

  it("drops an empty string edit without treating it as NULL", () => {
    let s = loaded(1, [["1", ""]]);
    s = reducer(s, { type: "beginEdit", row: 0, col: 1 });
    expect(s.field).toBe("");
    expect(dirty(s)).toBe(false);
    s = reducer(s, { type: "editor", text: "" });
    expect(dirty(s)).toBe(false);
    s = reducer(s, { type: "editor", text: "x" });
    expect(dirty(s)).toBe(true);
  });

  it("closes an open editor when the selection moves", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 0, col: 1 });
    s = reducer(s, { type: "setCursor", row: 2, col: 0 });
    expect(s.editing).toBeNull();
    expect(s.field).toBe("3");
  });

  it("closes an open editor when the stream restarts", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 0, col: 1 });
    s = reducer(s, { type: "stream", payload: { session: "s1", gen: 2, reason: "refresh", select: "", advance: 0, replace: true } });
    expect(s.editing).toBeNull();
  });

  it("keeps only one cell open at a time", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 0, col: 1 });
    s = reducer(s, { type: "beginEdit", row: 1, col: 0 });
    expect(s.editing).toEqual({ row: 1, col: 0 });
    expect(s.field).toBe("2");
  });
});

describe("reverting", () => {
  it("puts the cell's value back and closes an open editor", () => {
    // The old shape blanked the field but left the editor open, so the value
    // vanished from the cell while Save was still armed to write whatever was
    // left in it.
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 1, col: 1 });
    s = reducer(s, { type: "editor", text: "typed over" });
    s = reducer(s, { type: "revertField" });
    expect(s.editing).toBeNull();
    expect(s.field).toBe("two");
    expect(s.baseline).toBe("two");
    expect(dirty(s)).toBe(false);
  });

  it("restores the NULL token for a null cell", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 2, col: 1 });
    s = reducer(s, { type: "editor", text: "no longer null" });
    s = reducer(s, { type: "revertField" });
    expect(s.field).toBe("NULL");
    expect(dirty(s)).toBe(false);
  });

  it("works after Escape kept the typed value in the field", () => {
    let s = loaded();
    s = reducer(s, { type: "beginEdit", row: 0, col: 1 });
    s = reducer(s, { type: "editor", text: "half typed" });
    s = reducer(s, { type: "cancelEdit" });
    expect(s.field).toBe("half typed");
    s = reducer(s, { type: "revertField" });
    expect(s.field).toBe("one");
  });
});
