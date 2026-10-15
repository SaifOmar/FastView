import { api, errorText } from "../lib/api";
import type { SessionState } from "../state/session";

type Props = {
  state: SessionState;
  onSql: (sql: string) => void;
  onStatus: (text: string, error: boolean) => void;
};

/**
 * QueryConsole is a single-statement read-only runner. Read-only is enforced by
 * the backend — SQLite on a mode=ro handle with query_only set, Postgres inside
 * a read-only transaction — so this pane's job is to be honest about what it
 * will run and to refuse anything it knows is not a read.
 */
export function QueryConsole({ state, onSql, onStatus }: Props) {
  const run = async () => {
    try {
      await api.runQuery(state.id, state.querySql);
    } catch (err) {
      onStatus(errorText(err), true);
    }
  };

  return (
    <div className="console">
      <div className="bar">
        <span className="hint">One read statement: SELECT, WITH, VALUES or EXPLAIN.</span>
        <span className="grow" />
        <button className="btn" disabled={state.querySql.trim() === "" || state.loading} onClick={() => void run()}>
          Run (Ctrl+Enter)
        </button>
      </div>
      <div style={{ padding: "0 12px 8px" }}>
        <textarea
          value={state.querySql}
          spellCheck={false}
          placeholder="SELECT name FROM artists ORDER BY name LIMIT 100"
          onChange={(e) => onSql(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault();
              void run();
            }
          }}
        />
      </div>
    </div>
  );
}
