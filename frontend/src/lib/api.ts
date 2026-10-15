// The backend, as the frontend sees it: the generated bindings under friendlier
// names, plus the one piece of wiring that has to be hand-written — turning the
// session's event stream into reducer actions.

import { Clipboard, Events } from "@wailsio/runtime";

export type { WireRecent } from "../../bindings/fastview/internal/core/models";

import * as backend from "../../bindings/fastview/app";

export const api = {
  version: backend.Version,
  startupArg: backend.StartupArg,
  recents: backend.Recents,
  pickFile: backend.PickSQLiteFile,
  openSQLite: backend.OpenSQLite,
  openPostgres: backend.OpenPostgres,
  testPostgres: backend.TestPostgres,
  closeSession: backend.CloseSession,
  selectNode: backend.SelectNode,
  setSort: backend.SetSort,
  setFilter: backend.SetFilter,
  refresh: backend.Refresh,
  runQuery: backend.RunQuery,
  ensurePages: backend.EnsurePages,
  updateCell: backend.UpdateCell,
  insertRow: backend.InsertRow,
  deleteRows: backend.DeleteRows,
  exportCSV: backend.ExportCSV,
  beginInsert: backend.BeginInsert,
  endInsert: backend.EndInsert,
};

/** copyToClipboard uses the native clipboard, so it works outside a gesture. */
export async function copyToClipboard(text: string): Promise<void> {
  try {
    await Clipboard.SetText(text);
  } catch {
    // A webview without clipboard access is still a usable app; the copy is
    // simply lost rather than crashing the key handler that asked for it.
  }
}

/** Event names, matching internal/core. */
export const Events_ = {
  catalog: "session:catalog",
  stream: "session:stream",
  page: "session:page",
  error: "session:error",
  status: "session:status",
  columns: "session:columns",
} as const;

/**
 * onSession listens to one session event kind and returns an unsubscribe. The
 * payload is unwrapped because the backend emits one value per event, and the
 * runtime hands it over as the argument list.
 */
export function onSession<T>(name: string, cb: (payload: T) => void): () => void {
  return Events.On(name, (ev: { data?: unknown }) => {
    const data = Array.isArray(ev.data) ? ev.data[0] : ev.data;
    cb(data as T);
  });
}

/** errorText turns a rejected binding call into something worth showing. */
export function errorText(err: unknown): string {
  if (typeof err === "string") return err;
  if (err instanceof Error) return err.message;
  return String(err);
}
