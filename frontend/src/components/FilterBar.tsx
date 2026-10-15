import { forwardRef } from "react";

import type { SessionState } from "../state/session";

type Props = {
  state: SessionState;
  onText: (text: string) => void;
  onApply: (text: string) => void;
};

/**
 * FilterBar is a raw WHERE fragment, validated by the backend against the
 * table's own columns before it is interpolated. It is the power-user escape
 * hatch, not a query builder, and the placeholder says so.
 */
export const FilterBar = forwardRef<HTMLInputElement, Props>(function FilterBar({ state, onText, onApply }, ref) {
  return (
    <div className={["filterbar", state.filterError ? "invalid" : ""].join(" ")}>
      <input
        ref={ref}
        value={state.filterText}
        spellCheck={false}
        autoComplete="off"
        disabled={state.mode === "query"}
        placeholder="WHERE fragment — e.g. price > 10 AND name LIKE 'a%'"
        onChange={(e) => onText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            onApply(e.currentTarget.value);
          } else if (e.key === "Escape") {
            // Revert to the fragment in effect, not to empty: a half-typed
            // fragment must not look applied.
            e.preventDefault();
            onApply(state.filter);
          }
        }}
      />
      <button className="btn" onClick={() => onApply(state.filterText)} title="Apply the filter (Enter)">
        Filter
      </button>
      <button
        className="btn ghost"
        onClick={() => onApply("")}
        disabled={state.filter === "" && state.filterText === ""}
        title="Clear the filter"
      >
        ✕
      </button>
      {state.filterError ? <span className="filter-note" title={state.filterError}>{state.filterError}</span> : null}
    </div>
  );
});
