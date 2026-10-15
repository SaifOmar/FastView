import { useMemo } from "react";

import { humanCount } from "../lib/format";
import type { SessionState } from "../state/session";

type Props = {
  state: SessionState;
  cursorKey: string;
  onPick: (key: string) => void;
};

const GROUPS: { kind: "table" | "view"; label: string; hint: string }[] = [
  { kind: "table", label: "Tables", hint: "Tables, which can be opened read-write" },
  {
    kind: "view",
    label: "Views",
    hint: "Views: stored queries, presented as tables. Read-only — they have no rows of their own to write.",
  },
];

/**
 * Sidebar is the schema tree, grouped by kind. Indexes are deliberately absent:
 * an index has no rows of its own to look at, so listing them only made the
 * tree longer than the thing it is for.
 */
export function Sidebar({ state, cursorKey, onPick }: Props) {
  const groups = useMemo(() => {
    const byKind = new Map<string, typeof state.nodes>();
    for (const g of GROUPS) byKind.set(g.kind, []);
    for (const n of state.nodes) byKind.get(n.kind)?.push(n);
    return byKind;
  }, [state.nodes]);

  return (
    <nav className="sidebar">
      {GROUPS.map((g) => {
        const nodes = groups.get(g.kind) ?? [];
        if (nodes.length === 0) return null;
        return (
          <SidebarGroup key={g.kind} label={g.label} hint={g.hint}>
            {nodes.map((n) => (
              <div
                key={n.key}
                className={["node", n.key === state.nodeKey ? "selected" : "", n.key === cursorKey ? "cursor" : ""].join(" ")}
                onClick={() => onPick(n.key)}
                title={`${n.key}${n.columns.length ? ` · ${n.columns.length} columns` : ""}${
                  n.kind === "view" ? " — a view is a stored query, read-only" : ""
                }${n.writable ? "" : " — no single-column primary key, so read-only"}`}
              >
                <span className="name">{n.name}</span>
                {n.schema ? <span className="schema">{n.schema}.</span> : null}
                {n.estRows > 0 ? <span className="est">{humanCount(n.estRows)}</span> : null}
              </div>
            ))}
          </SidebarGroup>
        );
      })}
      {state.nodes.length === 0 ? <div className="sidebar-hint">Open a database… (Ctrl+O)</div> : null}
    </nav>
  );
}

function SidebarGroup({
  label,
  hint,
  children,
}: {
  label: string;
  hint: string;
  children: React.ReactNode;
}) {
  return (
    <div className="group">
      <div className="group-head" title={hint}>
        <span className="chev">▾</span>
        {label}
      </div>
      <div className="group-items">{children}</div>
    </div>
  );
}
