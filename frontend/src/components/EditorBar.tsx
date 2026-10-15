import { useEffect, useRef } from "react";

import { parseFieldValue } from "../lib/fields";
import { humanCount } from "../lib/format";
import { columnAt, dirty, type SessionState } from "../state/session";

type Props = {
  state: SessionState;
  focused: boolean;
  onChange: (text: string) => void;
  onSave: (advance: number) => void;
  onRevert: () => void;
  onDelete: () => void;
  onFocusRef: (el: HTMLInputElement | null) => void;
};

/**
 * EditorBar is the always-visible field at the foot of the grid: it shows the
 * selected cell and takes Save, Revert and Delete for its row. Editing is not a
 * mode — the field is always there, and it is simply the selected cell.
 */
export function EditorBar({ state, focused, onChange, onSave, onRevert, onDelete, onFocusRef }: Props) {
  const ref = useRef<HTMLInputElement>(null);
  const column = columnAt(state, state.col);
  const row = state.selRow;
  const editable = !!state.node?.writable && !!column?.editable;
  const isDirty = dirty(state);

  // Keep the field pointed at whatever the grid has selected, without stealing
  // an unsaved edit: a repaint must never throw one away.
  useEffect(() => {
    onFocusRef(ref.current);
  }, [onFocusRef, state.selRow, state.col]);

  const reason = (() => {
    if (state.mode === "query") return "the console is read-only";
    if (row < 0 || !column) return "select a row and a column";
    if (!column.editable) return `${column.name} is binary and cannot be edited as text`;
    if (!state.node?.writable) return `${state.node?.name ?? "that table"} has no single-column primary key`;
    return "";
  })();

  return (
    <div className="editorbar">
      <div className="meta">
        <span className="col">{column?.name ?? "—"}</span>
        <span className="row">{row >= 0 ? `row ${humanCount(row + 1)}` : "no row"}</span>
      </div>
      <input
        ref={ref}
        value={state.field}
        disabled={!editable}
        spellCheck={false}
        autoComplete="off"
        placeholder={editable ? "type a value, or NULL for SQL NULL" : ""}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            onSave(1);
          } else if (e.key === "Escape") {
            e.preventDefault();
            onRevert();
          }
        }}
        style={focused ? { borderColor: "var(--accent)" } : undefined}
      />
      {state.fieldError ? <span className="why">{state.fieldError}</span> : null}
      <button className="btn" disabled={!editable || !isDirty || state.busy} onClick={() => onSave(0)}>
        Save
      </button>
      <button className="btn" disabled={!isDirty} onClick={onRevert}>
        Revert
      </button>
      <button className="btn danger" disabled={!state.node?.writable || row < 0 || state.busy} title={reason} onClick={onDelete}>
        Delete
      </button>
    </div>
  );
}

/** parseSave is the value a save would write, or the reason it would not. */
export function parseSave(state: SessionState): { value: string | null } | { error: string } {
  const column = columnAt(state, state.col);
  if (!column) return { error: "select a column to save" };
  const parsed = parseFieldValue(state.field, column.nullable);
  if (parsed.notNull) return { error: `${column.name} is NOT NULL; NULL is not allowed` };
  return { value: parsed.value };
}
