import { useMemo } from "react";

import { humanCount } from "../lib/format";
import type { SessionState } from "../state/session";

type Props = {
  state: SessionState;
  cursorKey: string;
  onPick: (key: string) => void;
};

const GROUPS: { kind: "table" | "view" | "index"; label: string }[] = [
  { kind: "table", label: "Tables" },
  { kind: "view", label: "Views" },
  { kind: "index", label: "Indexes" },
];

/**
 * Sidebar is the schema tree, grouped by kind. Groups collapse; the expanded
 * set is local to the component, which is the only place it is needed.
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
          <SidebarGroup key={g.kind} label={g.label}>
            {nodes.map((n) => (
              <div
                key={n.key}
                className={["node", n.key === state.nodeKey ? "selected" : "", n.key === cursorKey ? "cursor" : ""].join(" ")}
                onClick={() => onPick(n.key)}
                title={`${n.key}${n.columns.length ? ` · ${n.columns.length} columns` : ""}`}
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

function SidebarGroup({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="group">
      <div className="group-head">
        <span className="chev">▾</span>
        {label}
      </div>
      <div className="group-items">{children}</div>
    </div>
  );
}
