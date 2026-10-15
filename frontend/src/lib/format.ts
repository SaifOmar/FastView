// Cell rendering and copying. A cell is a JSON value: null for SQL NULL, a
// string otherwise, base64 for a binary column.

export type Cell = string | null;

export type CellView = {
  text: string;
  kind: "text" | "null" | "binary";
  bytes?: number;
};

/** formatCell maps a cell to what the grid paints. */
export function formatCell(cell: Cell, encoding: string): CellView {
  if (cell === null) return { text: "NULL", kind: "null" };
  if (encoding === "base64") {
    return { text: `<blob ${base64Bytes(cell)} B>`, kind: "binary", bytes: base64Bytes(cell) };
  }
  return { text: cell, kind: "text" };
}

/** base64Bytes is the decoded length of a base64 cell. */
export function base64Bytes(b64: string): number {
  const clean = b64.replace(/=+$/, "");
  return Math.floor((clean.length * 3) / 4);
}

/** base64ToBytes decodes a binary cell for the hex view. */
export function base64ToBytes(b64: string): Uint8Array {
  const binary = atob(b64);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}

/**
 * hexDump renders bytes as the classic offset | hex | ascii block. Binary
 * columns were previously invisible past "<blob N B>"; this is what makes them
 * actually readable.
 */
export function hexDump(bytes: Uint8Array, perLine = 16): string {
  const lines: string[] = [];
  for (let off = 0; off < bytes.length; off += perLine) {
    const slice = bytes.subarray(off, off + perLine);
    const hex = Array.from(slice, (b) => b.toString(16).padStart(2, "0"));
    while (hex.length < perLine) hex.push("  ");
    const ascii = Array.from(slice, (b) => (b >= 0x20 && b < 0x7f ? String.fromCharCode(b) : ".")).join("");
    const offset = off.toString(16).padStart(8, "0");
    lines.push(`${offset}  ${hex.slice(0, 8).join(" ")}  ${hex.slice(8).join(" ")}  |${ascii}|`);
  }
  return lines.join("\n");
}

/** prettyJSON reformats a JSON-looking cell, or returns null when it is not one. */
export function prettyJSON(text: string): string | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith("{") && !trimmed.startsWith("[")) return null;
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return null;
  }
}

/** tsvEscape flattens a cell so a pasted row is always exactly one row. */
export function tsvEscape(cell: Cell): string {
  if (cell === null) return "";
  if (!/[\t\n\r]/.test(cell) && !cell.startsWith("=")) return cell;
  // A leading = is a formula to whatever the cell lands in next; defuse it.
  let out = cell.startsWith("=") ? "'" + cell : cell;
  return out.replace(/[\t\n\r]+/g, " ").replace(/ +$/, "");
}

/** tsv renders one row as tab-separated values. */
export function tsv(cells: readonly Cell[]): string {
  return cells.map(tsvEscape).join("\t");
}

/** tsvRows renders a selection, one row per line. */
export function tsvRows(rows: readonly (readonly Cell[])[]): string {
  return rows.map(tsv).join("\n");
}

/** humanCount renders 1234567 as "1,234,567". */
export function humanCount(n: number): string {
  const s = String(Math.trunc(n));
  if (s.length <= 3) return s;
  return s.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

/** baseName is the last path segment, for a tab label. */
export function baseName(path: string): string {
  const parts = path.split(/[\\/]/);
  return parts[parts.length - 1] || path;
}

/** pluralRows renders "1 row" / "12 rows". */
export function pluralRows(n: number): string {
  return `${humanCount(n)} ${n === 1 ? "row" : "rows"}`;
}
