import { describe, expect, it } from "vitest";

import { NULL_TOKEN, fieldText, isDirty, parseFieldValue } from "./fields";
import {
  applySelectHint,
  clampCol,
  clampRow,
  extendSelection,
  unionRows,
  toggleRow,
} from "./selection";
import { base64Bytes, formatCell, hexDump, humanCount, prettyJSON, tsv, tsvRows } from "./format";

describe("parseFieldValue", () => {
  it("turns the NULL token into SQL NULL in a nullable column", () => {
    expect(parseFieldValue("NULL", true)).toEqual({ value: null, notNull: false });
    expect(parseFieldValue("null", true)).toEqual({ value: null, notNull: false });
  });

  it("keeps surrounding spaces, as the Go side does", () => {
    // " Null " is a different string from "NULL", and a column holding it must
    // not turn into a null just because it was retyped.
    expect(parseFieldValue("  Null  ", true)).toEqual({ value: "  Null  ", notNull: false });
  });

  it("refuses NULL in a NOT NULL column rather than writing it", () => {
    expect(parseFieldValue("NULL", false)).toEqual({ value: null, notNull: true });
  });

  it("keeps every other value as typed", () => {
    expect(parseFieldValue("", true)).toEqual({ value: "", notNull: false });
    expect(parseFieldValue("null pointer", true)).toEqual({ value: "null pointer", notNull: false });
    expect(parseFieldValue("42", false)).toEqual({ value: "42", notNull: false });
  });
});

describe("isDirty", () => {
  it("tells NULL and the empty string apart", () => {
    // The distinction that made an edited empty string display as NULL.
    expect(isDirty(NULL_TOKEN, null)).toBe(false);
    expect(isDirty("", null)).toBe(true);
    expect(isDirty("", "")).toBe(false);
    expect(isDirty(NULL_TOKEN, "")).toBe(true);
    expect(isDirty("x", "y")).toBe(true);
  });

  it("shows the NULL token for a null cell", () => {
    expect(fieldText(null)).toBe(NULL_TOKEN);
    expect(fieldText("")).toBe("");
  });
});

describe("clampRow", () => {
  it("parks at the ends instead of wrapping", () => {
    expect(clampRow(0, -1, 10)).toBe(0);
    expect(clampRow(9, 1, 10)).toBe(9);
    expect(clampRow(4, 1, 10)).toBe(5);
  });

  it("has no selection when there is nothing to select", () => {
    expect(clampRow(0, 1, 0)).toBe(-1);
    expect(clampRow(3, 0, 0)).toBe(-1);
  });
});

describe("clampCol", () => {
  it("clamps to the column range", () => {
    expect(clampCol(0, -1, 3)).toBe(0);
    expect(clampCol(2, 1, 3)).toBe(2);
    expect(clampCol(1, 1, 3)).toBe(2);
  });

  it("reports no cursor for a table with no columns", () => {
    expect(clampCol(0, 1, 0)).toBe(-1);
  });
});

describe("applySelectHint", () => {
  it("keeps the cursor where it was for an update", () => {
    expect(applySelectHint("keep", 7, 20)).toBe(7);
  });

  it("shifts up by one for a delete, since later rows moved", () => {
    expect(applySelectHint("shiftUp", 7, 20)).toBe(6);
  });

  it("goes to the last loaded row for an insert", () => {
    expect(applySelectHint("end", 3, 20)).toBe(19);
    // An insert lands on the new row whatever the cursor was on, including when
    // there was no cursor at all.
    expect(applySelectHint("end", -1, 20)).toBe(19);
  });

  it("clamps when the reload came back shorter than the cursor", () => {
    expect(applySelectHint("shiftUp", 0, 5)).toBe(0);
    expect(applySelectHint("keep", 99, 5)).toBe(4);
    expect(applySelectHint("end", 0, 1)).toBe(0);
  });

  it("leaves the cursor alone when nothing is loaded or nothing was selected", () => {
    expect(applySelectHint("", 5, 0)).toBe(5);
    expect(applySelectHint("keep", 5, 0)).toBe(5);
    // A reload must not select a row the user never picked.
    expect(applySelectHint("keep", -1, 20)).toBe(-1);
    expect(applySelectHint("shiftUp", -1, 20)).toBe(-1);
  });

  it("restores the cursor across a plain reload, and clamps it", () => {
    expect(applySelectHint("", 7, 20)).toBe(7);
    expect(applySelectHint("", 7, 3)).toBe(2);
  });
});

describe("selection sets", () => {
  it("toggles a row on and off", () => {
    let set = new Set<number>();
    set = toggleRow(set, 3);
    expect(set.has(3)).toBe(true);
    set = toggleRow(set, 3);
    expect(set.has(3)).toBe(false);
  });

  it("extends from the anchor in both directions", () => {
    expect(extendSelection(2, 5)).toEqual([2, 3, 4, 5]);
    expect(extendSelection(5, 2)).toEqual([2, 3, 4, 5]);
  });

  it("extends idempotently, because the selection is a set", () => {
    const once = unionRows(new Set([2]), extendSelection(2, 5));
    expect([...once].sort((a, b) => a - b)).toEqual([2, 3, 4, 5]);
    const twice = unionRows(once, extendSelection(2, 5));
    expect(twice.size).toBe(once.size);
  });
});

describe("formatCell", () => {
  it("renders NULL as the token, in the faint italic style", () => {
    expect(formatCell(null, "text")).toEqual({ text: "NULL", kind: "null" });
  });

  it("keeps the empty string empty", () => {
    expect(formatCell("", "text")).toEqual({ text: "", kind: "text" });
  });

  it("renders a binary cell as its byte count", () => {
    // "\x00\x01\x02\x03" is 4 bytes, base64-encoded.
    const cell = btoa("\x00\x01\x02\x03");
    expect(base64Bytes(cell)).toBe(4);
    expect(formatCell(cell, "base64")).toEqual({ text: "<blob 4 B>", kind: "binary", bytes: 4 });
  });
});

describe("hexDump", () => {
  it("renders bytes with offsets and an ascii gutter", () => {
    const bytes = new Uint8Array([0x48, 0x69, 0x00, 0xff]);
    const dump = hexDump(bytes);
    expect(dump).toContain("00000000");
    expect(dump).toContain("48 69 00 ff");
    expect(dump).toContain("|Hi..|");
  });
});

describe("prettyJSON", () => {
  it("formats a JSON cell", () => {
    expect(prettyJSON('{"a":1}')).toContain('"a": 1');
  });

  it("leaves other text alone", () => {
    expect(prettyJSON("plain text")).toBeNull();
    expect(prettyJSON("{broken")).toBeNull();
  });
});

describe("tsv", () => {
  it("separates cells with tabs and rows with newlines", () => {
    expect(tsv(["a", "b"])).toBe("a\tb");
    expect(tsvRows([["a"], ["b"]])).toBe("a\nb");
  });

  it("flattens tabs and newlines so a paste is always one row", () => {
    expect(tsv(["a\tb"])).toBe("a b");
    expect(tsv(["a\nb"])).toBe("a b");
  });

  it("renders NULL as an empty field", () => {
    expect(tsv(["a", null])).toBe("a\t");
  });

  it("defuses a leading equals, which would be a formula next door", () => {
    expect(tsv(["=SUM(A1)"])).toBe("'=SUM(A1)");
  });
});

describe("humanCount", () => {
  it("groups thousands", () => {
    expect(humanCount(999)).toBe("999");
    expect(humanCount(1000)).toBe("1,000");
    expect(humanCount(1234567)).toBe("1,234,567");
  });
});
