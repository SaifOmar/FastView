import { useEffect, useRef, useState } from "react";

import type { OpenResult } from "../../bindings/fastview/models";
import { api, errorText, type WireRecent } from "../lib/api";
import { Select } from "./Select";
import { baseName } from "../lib/format";
import type { PGConfig } from "../../bindings/fastview/models";

type Props = {
  recents: WireRecent[];
  onOpened: (res: OpenResult) => void;
  onStatus: (text: string, error: boolean) => void;
};

const EMPTY_PG: PGConfig = { host: "", port: 5432, database: "", user: "", password: "", sslMode: "prefer" };

// The modes libpq accepts, in the order the connect screen has always offered.
const SSL_MODES = ["disable", "allow", "prefer", "require", "verify-ca", "verify-full"];

/**
 * ConnectView is what a tab shows before it has a database: a path field with a
 * native picker, a Postgres card, and the recents list. It is the only screen
 * that is not about rows.
 */
export function ConnectView({ recents, onOpened, onStatus }: Props) {
  const [path, setPath] = useState("");
  const [pg, setPg] = useState<PGConfig>(EMPTY_PG);
  const [busy, setBusy] = useState(false);
  const [testNote, setTestNote] = useState<{ text: string; ok: boolean } | null>(null);
  const pathRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    pathRef.current?.focus();
  }, []);

  const openSQLite = async (value: string) => {
    const target = value.trim();
    if (target === "" || busy) return;
    setBusy(true);
    try {
      const res = await api.openSQLite(target);
      onOpened(res);
    } catch (err) {
      onStatus(errorText(err), true);
    } finally {
      setBusy(false);
    }
  };

  const openPostgres = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const res = await api.openPostgres(pg);
      onOpened(res);
    } catch (err) {
      onStatus(errorText(err), true);
    } finally {
      setBusy(false);
    }
  };

  const testPostgres = async () => {
    setTestNote(null);
    try {
      await api.testPostgres(pg);
      setTestNote({ text: "Connected", ok: true });
    } catch (err) {
      setTestNote({ text: errorText(err), ok: false });
    }
  };

  const openRecent = (r: WireRecent) => {
    if (r.kind !== "sqlite") {
      // A Postgres recent is a connection identity, not a path: the password is
      // not stored, so it is prefilled rather than reopened silently.
      const [host, port, database, user] = r.path.split("|");
      setPg({
        host: host ?? "",
        port: Number(port) || 5432,
        database: database ?? "",
        user: user ?? "",
        password: "",
        sslMode: "prefer",
      });
      return;
    }
    void openSQLite(r.path);
  };

  return (
    <div className="connect">
      <div className="connect-card">
        <h1>FastView</h1>
        <p className="sub">A fast viewer for SQLite and Postgres. It opens read-write.</p>

        <div className="card">
          <h2>SQLite</h2>
          <div className="field mono two">
            <label htmlFor="sqlite-path">Path</label>
            <input
              id="sqlite-path"
              ref={pathRef}
              value={path}
              spellCheck={false}
              placeholder="/path/to/database.db"
              onChange={(e) => setPath(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") void openSQLite(path);
              }}
            />
            <button className="btn" onClick={() => void api.pickFile().then(setPath)}>
              Browse…
            </button>
          </div>
          <div className="field actions">
            <button className="btn" disabled={path.trim() === "" || busy} onClick={() => void openSQLite(path)}>
              Open
            </button>
          </div>
          {recents.length > 0 ? (
            <div className="recents">
              {recents.map((r) => (
                <div key={`${r.kind}:${r.path}`} className="recent" onClick={() => openRecent(r)} title={r.path}>
                  <span className="path">{r.kind === "sqlite" ? r.path : r.label || r.path}</span>
                  <span className="kind">{r.kind}</span>
                </div>
              ))}
            </div>
          ) : null}
        </div>

        <div className="card">
          <h2>Postgres</h2>
          <div className="field">
            <label htmlFor="pg-host">Host</label>
            <input id="pg-host" value={pg.host} onChange={(e) => setPg({ ...pg, host: e.target.value })} />
          </div>
          <div className="field two">
            <label htmlFor="pg-port">Port</label>
            <input
              id="pg-port"
              type="number"
              value={pg.port}
              onChange={(e) => setPg({ ...pg, port: Number(e.target.value) })}
            />
            <label htmlFor="pg-db" className="labeled">
              Database
            </label>
            <input id="pg-db" value={pg.database} onChange={(e) => setPg({ ...pg, database: e.target.value })} />
          </div>
          <div className="field two">
            <label htmlFor="pg-user">User</label>
            <input id="pg-user" value={pg.user} onChange={(e) => setPg({ ...pg, user: e.target.value })} />
            <label htmlFor="pg-pass" className="labeled">
              Password
            </label>
            <input
              id="pg-pass"
              type="password"
              placeholder="password"
              value={pg.password}
              onChange={(e) => setPg({ ...pg, password: e.target.value })}
            />
          </div>
          <div className="field">
            <label htmlFor="pg-ssl">sslmode</label>
            <Select
              id="pg-ssl"
              label="sslmode"
              value={pg.sslMode}
              onChange={(v) => setPg({ ...pg, sslMode: v })}
              options={SSL_MODES.map((m) => ({ value: m, label: m }))}
            />
          </div>
          <div className="field actions">
            <button className="btn" disabled={busy} onClick={() => void testPostgres()}>
              Test
            </button>
            <button className="btn" disabled={busy || pg.host.trim() === ""} onClick={() => void openPostgres()}>
              Connect
            </button>
          </div>
          {testNote ? (
            <div className={["note", testNote.ok ? "ok" : "error"].join(" ")}>{testNote.text}</div>
          ) : (
            <div className="note">
              Connects read-write. The key is the identity a row is addressed by, so tables without a
              single-column primary key are browse-only.
            </div>
          )}
        </div>

        {recents.length > 0 ? (
          <div className="sub">
            Recent databases are remembered in the FastView config directory. The most recent is{" "}
            {baseName(recents[0].path)}.
          </div>
        ) : null}
      </div>
    </div>
  );
}
