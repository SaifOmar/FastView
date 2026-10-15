import { describe, expect, it } from "vitest";

import {
  DEFAULT_WIDTH,
  FIRST_WIDTH,
  MIN_WIDTH,
  ROW_H,
  clampWidth,
  columnAtX,
  offsets,
  rowAtY,
  totalWidth,
  visibleRowCount,
  widthsFor,
  windowRows,
} from "./columns";
import { newSession, reducer, type WireNode } from "../state/session";

const node = (encoding: string[] = ["text", "text", "text"]): WireNode => ({
  kind: "table",
  schema: "",
  name: "things",
  key: "things",
  estRows: 0,
  writable: true,
  pkCol: "id",
  columns: encoding.map((e, i) => ({
    name: `c${i}`,
    dbType: "TEXT",
    nullable: true,
    isPK: i === 0,
    editable: true,
    encoding: e,
  })),
});

/** A session with a table selected, which is what widthsFor reads. */
function withNode(state: ReturnType<typeof newSession>): ReturnType<typeof newSession> {
  const n = node();
  return reducer(
    reducer(state, { type: "catalog", payload: { session: state.id, kind: "sqlite", label: state.label, nodes: [n] } }),
    { type: "selectNode", key: "things" },
  );
}

describe("rowAtY", () => {
  it("resolves the row under the pointer", () => {
    expect(rowAtY(0, 100)).toBe(0);
    expect(rowAtY(ROW_H - 1, 100)).toBe(0);
    expect(rowAtY(ROW_H, 100)).toBe(1);
    expect(rowAtY(ROW_H * 3 + 10, 100)).toBe(3);
  });

  it("reports nothing above the first row or past the last", () => {
    expect(rowAtY(-1, 100)).toBe(-1);
    expect(rowAtY(ROW_H * 100, 100)).toBe(-1);
    expect(rowAtY(0, 0)).toBe(-1);
  });

  it("is measured from the canvas, so a header above it cannot shift the row", () => {
    // The bug this pins: the header sits inside the scroll container, and
    // measuring from the container's top edge made every click one row low.
    const headerH = 28;
    const clickAtViewportY = headerH + 5; // the middle of the first row
    expect(rowAtY(clickAtViewportY - headerH, 100)).toBe(0);
  });
});

describe("columnAtX", () => {
  const widths = [100, 50, 200];

  it("resolves the column under the pointer", () => {
    expect(columnAtX(widths, 0)).toBe(0);
    expect(columnAtX(widths, 99)).toBe(0);
    expect(columnAtX(widths, 100)).toBe(1);
    expect(columnAtX(widths, 149)).toBe(1);
    expect(columnAtX(widths, 150)).toBe(2);
  });

  it("reports nothing past the last column", () => {
    expect(columnAtX(widths, 350)).toBe(-1);
    expect(columnAtX([], 10)).toBe(-1);
  });
});

describe("widthsFor", () => {
  it("gives the first text column room and the rest a fixed size", () => {
    const widths = widthsFor(withNode(newSession("s1", "sqlite", "x.db")));
    expect(widths[0]).toBe(FIRST_WIDTH);
    expect(widths[1]).toBe(DEFAULT_WIDTH);
    expect(widths[2]).toBe(DEFAULT_WIDTH);
  });

  it("does not give a binary first column the wide default", () => {
    const n = node(["base64", "text", "text"]);
    const state = reducer(
      reducer(newSession("s1", "sqlite", "x.db"), { type: "catalog", payload: { session: "s1", kind: "sqlite", label: "x.db", nodes: [n] } }),
      { type: "selectNode", key: "things" },
    );
    expect(widthsFor(state)[0]).toBe(DEFAULT_WIDTH);
  });

  it("honours the user's resized widths", () => {
    const state = withNode(newSession("s1", "sqlite", "x.db"));
    const resized = reducer(state, { type: "widths", widths: { things: { c0: 240, c1: 90, c2: 310 } } });
    expect(widthsFor(resized)).toEqual([240, 90, 310]);
  });

  it("keeps a stored width per column and ignores ones the schema dropped", () => {
    const state = withNode(newSession("s1", "sqlite", "x.db"));
    // c0 kept its width, c2 is new so far, and "gone" is a column the schema no
    // longer has. The first two stick; the third is simply never read.
    const stale = reducer(state, {
      type: "widths",
      widths: { things: { c0: 240, gone: 400 } },
    });
    expect(widthsFor(stale)).toEqual([240, DEFAULT_WIDTH, DEFAULT_WIDTH]);
  });

  it("keeps one dragged column without needing the whole table resized", () => {
    // One dragged column used to produce a single-entry store that the count
    // check then threw away, so resizing did nothing at all.
    const state = withNode(newSession("s1", "sqlite", "x.db"));
    const resized = reducer(state, { type: "widths", widths: { things: { c1: 90 } } });
    expect(widthsFor(resized)[1]).toBe(90);
    expect(widthsFor(resized)[0]).toBe(FIRST_WIDTH);
  });

  it("clamps a resize to the minimum", () => {
    expect(clampWidth(4)).toBe(MIN_WIDTH);
    expect(clampWidth(100.6)).toBe(101);
  });
});

describe("offsets and totals", () => {
  it("lays columns out back to back", () => {
    const widths = [100, 50, 200];
    expect(offsets(widths)).toEqual([0, 100, 150]);
    expect(totalWidth(widths)).toBe(350);
    expect(totalWidth([])).toBe(0);
  });
});

describe("windowRows", () => {
  it("mounts the visible rows plus a margin", () => {
    const { first, last } = windowRows(0, 280, 1000);
    expect(first).toBe(0);
    expect(last).toBeGreaterThan(10);
    expect(last).toBeLessThanOrEqual(28);
  });

  it("follows the scroll position", () => {
    const { first } = windowRows(ROW_H * 500, 280, 1000);
    expect(first).toBeGreaterThan(480);
  });

  it("never reaches past the end of the data", () => {
    expect(windowRows(ROW_H * 10_000, 280, 12).last).toBe(12);
    expect(windowRows(0, 280, 0).last).toBe(0);
  });
});

describe("visibleRowCount", () => {
  it("is what a page key moves by", () => {
    expect(visibleRowCount(280)).toBe(10);
    expect(visibleRowCount(0)).toBe(1);
  });
});
