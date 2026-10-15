import type { SessionState } from "../state/session";
import { toolbarButtons } from "../lib/keys";

type Props = {
  state: SessionState;
  theme: string;
  onTheme: (theme: string) => void;
  /** Which buttons can act right now, and why the others cannot. */
  enabled: Record<string, boolean>;
  cursor: number;
  onActivate: (name: string) => void;
};

const LABELS: Record<string, string> = {
  open: "New tab",
  export: "Export CSV",
  refresh: "Refresh",
  detail: "Row info",
  insert: "Insert row",
  delete: "Delete",
};

/**
 * Toolbar is mouse-first: every button is a real button, and the keyboard
 * cursor is an addition. A greyed button still takes a click, because its whole
 * job is to explain why it cannot act.
 */
export function Toolbar({ state, theme, onTheme, enabled, cursor, onActivate }: Props) {
  const active = state.mode === "query";
  return (
    <div className="toolbar" role="toolbar">
      {toolbarButtons.map((name) => (
        <button
          key={name}
          className={["btn", name === "delete" ? "danger" : ""].join(" ")}
          disabled={!enabled[name]}
          title={enabled[name] ? "" : why(state, name)}
          onClick={() => onActivate(name)}
          style={cursor === toolbarButtons.indexOf(name) ? { outline: "1px solid var(--accent)", outlineOffset: "-1px" } : undefined}
        >
          {LABELS[name]}
        </button>
      ))}

      <div className="tabs-inline">
        <button className="tab-inline" aria-selected={!active} onClick={() => onActivate("data")}>
          Data
        </button>
        <button className="tab-inline" aria-selected={active} onClick={() => onActivate("query")}>
          Query
        </button>
      </div>

      <div className="spacer" />

      <div className="theme-toggle" role="group" aria-label="Theme">
        {["dark", "light", "system"].map((t) => (
          <button key={t} aria-pressed={theme === t} onClick={() => onTheme(t)} title={`${t} theme`}>
            {t[0].toUpperCase()}
          </button>
        ))}
      </div>
    </div>
  );
}

/** why is the reason a greyed button cannot act. Saying nothing is what makes a
 *  button look broken. */
function why(state: SessionState, name: string): string {
  const rows = state.rows.length > 0;
  switch (name) {
    case "export":
    case "refresh":
      return state.mode === "query" ? "the console has no table to refresh" : "select a table first";
    case "detail":
      return rows ? "select a row first" : "select a row first";
    case "insert":
    case "delete":
      if (!rows) return "select a row first";
      if (!state.node?.writable) {
        return `${state.node?.name ?? "that table"} has no single-column primary key, so its rows cannot be changed`;
      }
      return "this connection is read-only";
    default:
      return "not available";
  }
}
