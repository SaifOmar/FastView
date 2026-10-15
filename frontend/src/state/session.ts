// One session's whole frontend state, and the only way it changes.
//
// The Go side owns the connection, the stream parameters and the fetch loop;
// everything the grid draws is here. Rows arrive as page events and are
// appended, which is why a 100k-row table costs one array copy per 500 rows
// rather than a round trip per keystroke.

import type { Cell } from "../lib/format";
import { fieldText } from "../lib/fields";
import { applySelectHint, toggleRow, unionRows, extendSelection } from "../lib/selection";

// The shapes the backend sends. They mirror internal/core's wire types.
export type WireColumn = {
  name: string;
  dbType: string;
  nullable: boolean;
  isPK: boolean;
  editable: boolean;
  encoding: string;
};

export type WireNode = {
  kind: "table" | "view" | "index";
  schema: string;
  name: string;
  key: string;
  estRows: number;
  writable: boolean;
  pkCol: string;
  columns: WireColumn[];
};

export type WireCatalog = { session: string; kind: string; label: string; nodes: WireNode[] };
export type WireStream = { session: string; gen: number; reason: string; select: string; advance: number; replace: boolean };
export type WirePage = {
  session: string;
  gen: number;
  offset: number;
  rows: Cell[][];
  ms: number;
  final: boolean;
  loaded: number;
  replace: boolean;
};
export type WireError = { session: string; gen: number; text: string };
export type WireStatus = { session: string; text: string; isError: boolean };

export type SortDir = 0 | 1 | 2; // none, ascending, descending

export type Mode = "data" | "query";

export type Status = { text: string; error: boolean; at: number };

export type SessionState = {
  id: string;
  kind: string;
  label: string;
  nodes: WireNode[];

  node: WireNode | null;
  nodeKey: string;
  gen: number;
  rows: Cell[][];
  loading: boolean;
  error: string;
  lastMS: number;

  selRow: number;
  col: number;
  selection: number[];
  anchor: number;

  field: string;
  baseline: string;
  fieldError: string;
  /** The cell with an open inline editor, or null. */
  editing: { row: number; col: number } | null;
  busy: boolean;
  verifying: boolean;
  pendingRow: number;
  pendingValues: Record<string, string | null>;

  filter: string;
  filterText: string;
  filterError: string;

  sortCol: string;
  sortDir: SortDir;
  showDetail: boolean;
  /** Column widths per table, per column. Session memory, never on disk. */
  widths: Record<string, Record<string, number>>;
  mode: Mode;
  querySql: string;
  queryCols: WireColumn[];

  /** The statusbar's transient message, cleared on a timer by the shell. */
  status: Status | null;
  /** A write's cursor intent, held until its reload finishes. */
  streamSelect: string;
  streamAdvance: number;
  /** The row the cursor was on before a stream reset it. */
  restoreRow: number;
};

export function newSession(id: string, kind: string, label: string): SessionState {
  return {
    id,
    kind,
    label,
    nodes: [],
    node: null,
    nodeKey: "",
    gen: 0,
    rows: [],
    loading: false,
    error: "",
    lastMS: 0,
    selRow: -1,
    col: -1,
    selection: [],
    anchor: -1,
    field: "",
    baseline: "",
    fieldError: "",
    editing: null,
    busy: false,
    verifying: false,
    pendingRow: -1,
    pendingValues: {},
    filter: "",
    filterText: "",
    filterError: "",
    sortCol: "",
    sortDir: 0,
    showDetail: false,
    widths: {},
    mode: "data",
    querySql: "",
    queryCols: [],
    status: null,
    streamSelect: "",
    streamAdvance: 0,
    restoreRow: -1,
  };
}

export type Action =
  // from the backend
  | { type: "catalog"; payload: WireCatalog }
  | { type: "stream"; payload: WireStream }
  | { type: "page"; payload: WirePage }
  | { type: "streamError"; payload: WireError }
  | { type: "status"; payload: WireStatus }
  | { type: "queryColumns"; columns: WireColumn[] }
  // local
  | { type: "selectNode"; key: string }
  | { type: "setCursor"; row: number; col: number }
  | { type: "selectRow"; row: number; extend: boolean; toggle: boolean }
  | { type: "clearSelection" }
  | { type: "editor"; text: string }
  | { type: "beginEdit"; row: number; col: number }
  | { type: "commitEdit" }
  | { type: "cancelEdit" }
  | { type: "editorError"; text: string }
  | { type: "clearEditor" }
  | { type: "revertField" }
  | { type: "busy"; on: boolean }
  | { type: "beginVerify" }
  | { type: "endVerify" }
  | { type: "patchCell"; row: number; col: number; value: Cell }
  | { type: "confirmRow"; index: number; pkCol: string; pkVal: Cell; row: Cell[] }
  | { type: "removeRows"; indexes: number[] }
  | { type: "beginInsert"; row: number }
  | { type: "discardInsert" }
  | { type: "setPendingValue"; col: string; value: string | null }
  | { type: "filterText"; text: string }
  | { type: "filterError"; text: string }
  | { type: "applyFilter"; text: string }
  | { type: "toggleSort"; col: string }
  | { type: "toggleDetail" }
  | { type: "widths"; widths: Record<string, Record<string, number>> }
  | { type: "mode"; mode: Mode }
  | { type: "querySql"; sql: string };

/** dirty is whether the field differs from what it was last synced to. */
export function dirty(s: SessionState): boolean {
  return s.field !== s.baseline;
}

/**
 * syncField re-loads the field from the selected cell, but only while it is
 * clean. Repainting over an unsaved edit is how an edit gets lost, so a dirty
 * field keeps its text and the selection follows it.
 */
function syncField(s: SessionState): SessionState {
  if (dirty(s)) return s;
  const text = s.pendingRow === s.selRow ? "" : fieldText(cellAt(s, s.selRow, s.col));
  return { ...s, field: text, baseline: text, fieldError: "" };
}

/** cellAt is the raw cell under a row and column, or null. */
export function cellAt(s: SessionState, row: number, col: number): Cell {
  if (row < 0 || row >= s.rows.length || col < 0) return null;
  return s.rows[row][col] ?? null;
}

/** columnAt is the active column's metadata. */
export function columnAt(s: SessionState, col: number): WireColumn | null {
  if (!s.node || col < 0 || col >= s.node.columns.length) return null;
  return s.node.columns[col];
}

export function reducer(state: SessionState, action: Action): SessionState {
  switch (action.type) {
    case "catalog": {
      return {
        ...state,
        label: action.payload.label,
        kind: action.payload.kind,
        nodes: action.payload.nodes,
      };
    }

    case "stream": {
      if (!action.payload.replace) {
        return {
          ...state,
          gen: action.payload.gen,
          loading: true,
          error: "",
          lastMS: 0,
          restoreRow: state.selRow,
          editing: null,
          verifying: false,
          streamSelect: action.payload.select,
          streamAdvance: action.payload.advance,
        };
      }
      const next: SessionState = {
        ...state,
        gen: action.payload.gen,
        rows: [],
        loading: true,
        error: "",
        lastMS: 0,
        restoreRow: state.selRow,
        selRow: -1,
        selection: [],
        anchor: -1,
        pendingRow: -1,
        pendingValues: {},
        field: "",
        baseline: "",
        fieldError: "",
        editing: null,
        verifying: false,
        streamSelect: action.payload.select,
        streamAdvance: action.payload.advance,
      };
      if (action.payload.reason === "query") {
        return { ...next, node: null, nodeKey: "", filter: "", filterText: "", sortCol: "", sortDir: 0 };
      }
      return next;
    }

    case "page": {
      const p = action.payload;
      if (p.gen !== state.gen) return state; // superseded by a newer stream
      if (p.replace) {
        if (state.verifying) {
          const rows = state.rows.slice();
          for (let i = 0; i < p.rows.length; i++) {
            rows[p.offset + i] = p.rows[i];
          }
          if (p.final) {
            const trimmed = rows.slice(0, p.offset + p.rows.length);
            const selRow = Math.min(state.selRow, trimmed.length - 1);
            return syncField({
              ...state,
              rows: trimmed,
              lastMS: p.ms,
              loading: false,
              verifying: false,
              busy: false,
              pendingRow: -1,
              pendingValues: {},
              selRow,
              selection: selRow >= 0 ? [selRow] : [],
              anchor: selRow,
            });
          }
          return { ...state, rows, lastMS: p.ms };
        }
        const rows = p.rows.slice();
        const next: SessionState = {
          ...state,
          rows,
          lastMS: p.ms,
          loading: !p.final,
        };
        if (p.final) {
          const selRow = applySelectHint(next.streamSelect, next.restoreRow, rows.length);
          const advance = next.streamAdvance;
          return syncField({
            ...next,
            streamSelect: "",
            streamAdvance: 0,
            restoreRow: -1,
            selRow: advance !== 0 ? Math.min(Math.max(selRow + advance, 0), rows.length - 1) : selRow,
            selection: selRow >= 0 ? [selRow] : [],
            anchor: selRow,
            loading: false,
          });
        }
        return next;
      }
      if (p.offset !== state.rows.length) return state;
      const rows = state.rows.concat(p.rows);
      const next: SessionState = {
        ...state,
        rows,
        lastMS: p.ms,
        loading: !p.final,
      };
      if (p.final) {
        // The stream is complete, so the cursor intent can be applied and
        // consumed. It is honoured once: a later ordinary reload must not yank
        // the cursor back.
        const selRow = applySelectHint(next.streamSelect, next.restoreRow, rows.length);
        const advance = next.streamAdvance;
        return syncField({
          ...next,
          streamSelect: "",
          streamAdvance: 0,
          restoreRow: -1,
          selRow: advance !== 0 ? Math.min(Math.max(selRow + advance, 0), rows.length - 1) : selRow,
          selection: selRow >= 0 ? [selRow] : [],
          anchor: selRow,
          loading: false,
        });
      }
      return next;
    }

    case "streamError": {
      if (action.payload.gen !== state.gen) return state;
      return { ...state, loading: false, error: action.payload.text };
    }

    case "status": {
      return {
        ...state,
        status: { text: action.payload.text, error: action.payload.isError, at: Date.now() },
      } as SessionState;
    }

    case "queryColumns":
      return { ...state, queryCols: action.columns };

    case "selectNode": {
      const node = state.nodes.find((n) => n.key === action.key) ?? null;
      if (!node) return state;
      return {
        ...state,
        node,
        nodeKey: node.key,
        // A different table has different columns, so sort and filter start empty.
        sortCol: "",
        sortDir: 0,
        filter: "",
        filterText: "",
        filterError: "",
        col: -1,
        showDetail: false,
        widths: state.widths,
      };
    }

    case "setCursor": {
      const row = Math.max(-1, Math.min(action.row, state.rows.length - 1));
      const cols = state.node?.columns.length ?? 0;
      const col = cols === 0 ? -1 : Math.max(-1, Math.min(action.col, cols - 1));
      const next = { ...state, selRow: row, col, anchor: row };
      return { ...syncField({ ...next, selection: row >= 0 ? [row] : [] }), editing: null };
    }

    case "selectRow": {
      const row = Math.max(-1, Math.min(action.row, state.rows.length - 1));
      if (row < 0) return { ...state, selRow: -1, selection: [], anchor: -1 };
      const current = new Set(state.selection);
      const selection = (
        action.toggle
          ? [...toggleRow(current, row)]
          : action.extend && state.anchor >= 0
            ? [...unionRows(current, extendSelection(state.anchor, row))]
            : [row]
      ).sort((a, b) => a - b);
      return {
        ...syncField({ ...state, selRow: row, selection, anchor: action.extend ? state.anchor : row }),
        editing: null,
      };
    }

    case "clearSelection":
      return { ...state, selection: [] };

    case "editor":
      return { ...state, field: action.text, fieldError: "" };

    case "beginEdit": {
      // Opening an editor on a cell loads that cell into the field, so the bar
      // at the foot of the grid and the cell itself never disagree about what
      // is being edited.
      const text = fieldText(cellAt(state, action.row, action.col));
      return {
        ...state,
        selRow: action.row,
        col: action.col,
        anchor: action.row,
        selection: [action.row],
        field: text,
        baseline: text,
        fieldError: "",
        editing: { row: action.row, col: action.col },
      };
    }

    case "commitEdit":
      return { ...state, editing: null };

    case "cancelEdit":
      // Cancelling discards the open input. An edit that was typed stays in the
      // field, so Save and Revert can still act on it; an untouched cell goes
      // back to showing its own value.
      return dirty(state) ? { ...state, editing: null } : { ...state, editing: null, field: state.baseline };

    case "revertField": {
      // A true revert: the editor closes and the field goes back to the cell's
      // own value. Closing only the editor would leave a field the cell no longer
      // says, and a Save right after it would write whatever was there instead.
      const text = fieldText(cellAt(state, state.selRow, state.col));
      return { ...state, field: text, baseline: text, fieldError: "", editing: null };
    }

    case "editorError":
      return { ...state, fieldError: action.text };

    case "clearEditor":
      return { ...state, field: "", baseline: "", fieldError: "" };

    case "busy":
      return { ...state, busy: action.on };

    case "beginVerify":
      return { ...state, verifying: true };

    case "endVerify":
      return { ...state, verifying: false };

    case "patchCell": {
      if (action.row < 0 || action.row >= state.rows.length || action.col < 0) return state;
      const rows = state.rows.slice();
      const row = rows[action.row].slice();
      row[action.col] = action.value;
      rows[action.row] = row;
      return { ...state, rows };
    }

    case "confirmRow": {
      const pkIdx = state.node?.columns.findIndex((c) => c.name === action.pkCol) ?? -1;
      let index = action.index;
      if (index < 0 || index >= state.rows.length) {
        index = state.rows.findIndex((row) => row[pkIdx] === action.pkVal);
      }
      if (index < 0 || index >= state.rows.length) return state;
      const rows = state.rows.slice();
      rows[index] = action.row.slice();
      return syncField({ ...state, rows });
    }

    case "removeRows": {
      const gone = new Set(action.indexes);
      const rows = state.rows.filter((_, i) => !gone.has(i));
      const selRow = state.selRow >= rows.length ? rows.length - 1 : state.selRow;
      const text = fieldText(selRow >= 0 && state.col >= 0 && state.col < (rows[selRow]?.length ?? 0) ? (rows[selRow][state.col] ?? null) : null);
      return {
        ...state,
        rows,
        selRow,
        selection: selRow >= 0 ? [selRow] : [],
        anchor: selRow,
        editing: null,
        field: text,
        baseline: text,
        fieldError: "",
      };
    }

    case "beginInsert": {
      if (!state.node) return state;
      // Go said where the row lands; the frontend draws it, because nothing is
      // written until the user saves.
      const row = state.rows.length;
      const blank = new Array<Cell>(state.node.columns.length).fill(null);
      return { ...state, rows: state.rows.concat([blank]), selRow: row, anchor: row, selection: [row], col: firstFillable(state), field: "", baseline: "", fieldError: "", pendingRow: row, pendingValues: {} };
    }

    case "discardInsert": {
      if (state.pendingRow < 0) return state;
      const rows = state.rows.slice(0, state.pendingRow);
      const selRow = Math.min(state.selRow, rows.length - 1);
      return { ...state, rows, pendingRow: -1, pendingValues: {}, selRow, selection: selRow >= 0 ? [selRow] : [], field: "", baseline: "" };
    }

    case "setPendingValue": {
      if (state.pendingRow < 0) return state;
      const values = { ...state.pendingValues, [action.col]: action.value };
      const col = state.node?.columns.findIndex((c) => c.name === action.col) ?? -1;
      if (col < 0 || state.pendingRow >= state.rows.length) return { ...state, pendingValues: values };
      const row = state.rows[state.pendingRow].slice();
      row[col] = action.value;
      const rows = state.rows.slice();
      rows[state.pendingRow] = row;
      return { ...state, pendingValues: values, rows };
    }

    case "filterText":
      return { ...state, filterText: action.text };

    case "filterError":
      return { ...state, filterError: action.text };

    case "applyFilter":
      return { ...state, filterText: action.text, filter: action.text, filterError: "" };

    case "toggleSort": {
      // Click cycles ascending → descending → unsorted.
      const dir: SortDir = state.sortCol !== action.col ? 1 : state.sortDir === 1 ? 2 : 0;
      return { ...state, sortCol: dir === 0 ? "" : action.col, sortDir: dir };
    }

    case "toggleDetail":
      return { ...state, showDetail: !state.showDetail };

    case "widths":
      return { ...state, widths: action.widths };

    case "mode":
      return { ...state, mode: action.mode };

    case "querySql":
      return { ...state, querySql: action.sql };

    default:
      return state;
  }
}

/**
 * firstFillable is the column a new row opens on: the first ordinary one. The
 * key already holds a value the database assigned, so landing there would invite
 * the user to overwrite an identity they never chose.
 */
function firstFillable(s: SessionState): number {
  const node = s.node;
  if (!node) return -1;
  const i = node.columns.findIndex((c) => c.name !== node.pkCol && c.editable);
  return i >= 0 ? i : 0;
}
