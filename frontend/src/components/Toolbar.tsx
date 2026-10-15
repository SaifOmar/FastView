import type { SessionState } from "../state/session";
import { toolbarButtons } from "../lib/keys";

/** What sits at the leading edge of the toolbar, and what at the trailing edge. */
const LEADING = ["open", "export", "refresh", "detail", "insert"] as const;
const TRAILING = ["save", "revert", "delete"] as const;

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
  save: "Save",
  revert: "Revert",
  delete: "Delete",
};

/**
 * Toolbar is mouse-first: every button is a real button, and the keyboard
 * cursor is an addition. A greyed button still takes a click, because its whole
 * job is to explain why it cannot act.
 */
export function Toolbar({ state, theme, onTheme, enabled, cursor, onActivate }: Props) {
  const active = state.mode === "query";
  const button = (name: string) => {
    const index = toolbarButtons.indexOf(name as (typeof toolbarButtons)[number]);
    return (
      <button
        key={name}
        className={["btn", name === "delete" ? "danger" : ""].join(" ")}
        disabled={!enabled[name]}
        title={enabled[name] ? "" : why(state, name)}
        onClick={() => onActivate(name)}
        style={cursor === index ? { outline: "1px solid var(--accent)", outlineOffset: "-1px" } : undefined}
      >
        {LABELS[name]}
      </button>
    );
  };

  return (
    <div className="toolbar" role="toolbar">
      {LEADING.map(button)}

      <div className="tabs-inline">
        <button className="tab-inline" aria-selected={!active} onClick={() => onActivate("data")}>
          Data
        </button>
        <button className="tab-inline" aria-selected={active} onClick={() => onActivate("query")}>
          Query
        </button>
      </div>

      <div className="spacer" />

      {/* The write actions sit at the trailing edge: they change the database,
          and a cluster on the right is where a hand learns not to rest. Save and
          Revert arm only when a cell is open and dirty. */}
      {TRAILING.map(button)}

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
  const hasRow = state.selRow >= 0 && state.selRow < state.rows.length;
  const writable = state.mode === "data" && !!state.node?.writable;
  switch (name) {
    case "export":
    case "refresh":
      return state.mode === "query" ? "the console has no table to refresh" : "select a table first";
    case "detail":
      return "select a row first";
    case "insert":
    case "delete":
      if (!hasRow) return "select a row first";
      if (!writable) {
        return `${state.node?.name ?? "that table"} has no single-column primary key, so its rows cannot be changed`;
      }
      return "this connection is read-only";
    case "save":
    case "revert":
      if (!hasRow) return "select a row first";
      if (!writable) return "this connection is read-only";
      return state.mode === "query" ? "the console is read-only" : "nothing to write: edit a cell first";
    default:
      return "not available";
  }
}
