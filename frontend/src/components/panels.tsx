import { useState } from "react";

import { base64ToBytes, formatCell, hexDump, humanCount, pluralRows, prettyJSON } from "../lib/format";
import { cellAt, type SessionState } from "../state/session";

type Props = {
  state: SessionState;
};

/**
 * Statusbar is three things in one line: which database is open, whatever the
 * app last had to say, and how much is loaded. The middle message is the only
 * place refusals appear, so it has to be readable at a glance.
 */
export function Statusbar({ state }: Props) {
  const { status } = state;
  const connected = state.nodes.length > 0 || state.label !== "";
  const rows = state.rows.length;
  const range =
    rows > 0
      ? pluralRows(rows) + (state.loading ? " (loading…)" : "")
      : state.loading
        ? "loading…"
        : "";
  return (
    <div className="statusbar">
      <span className="pill">
        <span className={["dot", connected ? "ok" : ""].join(" ")} />
        {state.label || "no database"}
      </span>
      <span className={["msg", status?.error ? "error" : ""].join(" ")}>
        {status?.text ?? (state.filter ? `WHERE ${state.filter}` : "")}
      </span>
      <span className="right">
        {state.lastMS > 0 ? `${humanCount(state.lastMS)} ms` : ""}
        {range ? `${state.lastMS > 0 ? " · " : ""}${range}` : ""}
      </span>
    </div>
  );
}

/** RowDetail is the inspector: every column of the selected row, and its close. */
export function RowDetail({ state, onClose }: Props & { onClose: () => void }) {
  const { selRow, node } = state;
  if (!node || selRow < 0 || selRow >= state.rows.length) return null;
  return (
    <aside className="detail">
      <div className="detail-head">
        <span className="title">
          {node.name} · row {humanCount(selRow + 1)}
        </span>
        <button className="btn ghost icon" onClick={onClose} title="Close">
          ✕
        </button>
      </div>
      <div className="detail-list">
        {node.columns.map((col, i) => {
          const view = formatCell(cellAt(state, selRow, i), col.encoding);
          return (
            <div key={col.name} className="detail-row">
              <span className="k" title={`${col.dbType}${col.nullable ? "" : " NOT NULL"}`}>
                {col.name}
              </span>
              <span className={["v", view.kind === "text" ? "" : "null"].join(" ")}>{view.text}</span>
            </div>
          );
        })}
      </div>
    </aside>
  );
}

/**
 * CellViewer shows one cell whole: hex for a binary column, pretty-printed JSON
 * when the text is JSON. The grid clips a cell at its column edge; this does
 * not, which is the point of opening it.
 */
export function CellViewer({
  cell,
  encoding,
  column,
  onClose,
}: {
  cell: string | null;
  encoding: string;
  column: string;
  onClose: () => void;
}) {
  const [hex, setHex] = useState(false);
  const binary = encoding === "base64" && cell !== null;
  const json = cell !== null && encoding !== "base64" ? prettyJSON(cell) : null;
  const body = (() => {
    if (cell === null) return "NULL";
    if (binary && hex) return hexDump(base64ToBytes(cell));
    if (json) return json;
    return cell;
  })();

  return (
    <div className="modal-scrim" onMouseDown={onClose}>
      <div className="modal wide" onMouseDown={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <h2>
            {column}
            {binary ? ` · ${base64ToBytes(cell).length} bytes` : json ? " · JSON" : ""}
          </h2>
          {binary || json ? (
            <div className="tabs-inline">
              {binary ? (
                <button className="tab-inline" aria-selected={!hex} onClick={() => setHex(false)}>
                  Summary
                </button>
              ) : null}
              {binary ? (
                <button className="tab-inline" aria-selected={hex} onClick={() => setHex(true)}>
                  Hex
                </button>
              ) : null}
            </div>
          ) : null}
          <button className="btn ghost icon" onClick={onClose} title="Close">
            ✕
          </button>
        </div>
        <div className="cellview">{body}</div>
        <div className="actions">
          <button className="btn" onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    </div>
  );
}
