import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { CellViewer, RowDetail, Statusbar } from "./components/panels";
import { ConnectView } from "./components/ConnectView";
import { ConfirmDialog, ContextMenu, type MenuItem } from "./components/overlays";
import { FilterBar } from "./components/FilterBar";
import { Grid, type CellClick, type MenuRequest } from "./components/Grid";
import { QueryConsole } from "./components/QueryConsole";
import { Sidebar } from "./components/Sidebar";
import { TabBar, type Tab } from "./components/TabBar";
import { Toolbar } from "./components/Toolbar";
import { Events_, api, copyToClipboard, errorText, onSession } from "./lib/api";
import { PAGE_SIZE, visibleRowCount } from "./lib/columns";
import { parseFieldValue } from "./lib/fields";
import { tsv, tsvRows } from "./lib/format";
import { resolveKey, shouldPreventDefault, toolbarButtons, type Action, type Zone } from "./lib/keys";
import { clampCol, clampRow } from "./lib/selection";
import {
  cellAt,
  columnAt,
  newSession,
  reducer,
  type Action as SessionAction,
  type SessionState,
  type WireCatalog,
  type WireColumn,
  type WireError,
  type WirePage,
  type WireStatus,
  type WireStream,
} from "./state/session";

type Session = { id: string; state: SessionState };

const STATUS_MS = 6000;
const ZONES: Zone[] = ["toolbar", "sidebar", "grid", "filter"];
const TOOLBAR_ACTIONS = toolbarButtons;

export default function App() {
  const PLACEHOLDER = "s0";
  const [sessions, setSessions] = useState<Session[]>([
    { id: PLACEHOLDER, state: newSession(PLACEHOLDER, "none", "New tab") },
  ]);
  const [active, setActive] = useState(PLACEHOLDER);
  const [recents, setRecents] = useState<Awaited<ReturnType<typeof api.recents>>>([]);
  const [zone, setZone] = useState<Zone>("grid");
  const [toolbarCursor, setToolbarCursor] = useState(0);
  const [nodeCursor, setNodeCursor] = useState("");
  const [menu, setMenu] = useState<(MenuRequest & { items: MenuItem[] }) | null>(null);
  const [confirm, setConfirm] = useState<{ title: string; message: string; run: () => void } | null>(null);
  const [viewer, setViewer] = useState<{ row: number; col: number } | null>(null);
  const [theme, setTheme] = useState(() => localStorage.getItem("fastview.theme") ?? "dark");

  const sessionsRef = useRef<Session[]>([]);
  sessionsRef.current = sessions;
  const requestedRef = useRef(new Map<string, Map<number, Set<number>>>());
  /**
   * Events for a session that does not exist yet are buffered rather than
   * dropped. The catalog lands the instant the connection opens, which is
   * before the tab that will hold it has been created.
   */
  const buffered = useRef(new Map<string, SessionAction[]>());

  const dispatch = useCallback((id: string, action: SessionAction) => {
    if (!sessionsRef.current.some((s) => s.id === id)) {
      const held = buffered.current.get(id) ?? [];
      held.push(action);
      buffered.current.set(id, held);
      return;
    }
    setSessions((all) => all.map((s) => (s.id === id ? { ...s, state: reducer(s.state, action) } : s)));
  }, []);

  const current = sessions.find((s) => s.id === active)?.state;

  // ---- tabs --------------------------------------------------------------

  const addTab = useCallback((id: string, label: string, kind: string) => {
    setSessions((all) => {
      if (all.some((s) => s.id === id)) return all;
      let state = newSession(id, kind, label);
      const held = buffered.current.get(id) ?? [];
      buffered.current.delete(id);
      for (const action of held) state = reducer(state, action);
      return [...all, { id, state }];
    });
    setActive(id);
    setZone("sidebar");
  }, []);

  const newTab = useCallback((): string => {
    const id = `local-${Date.now()}`;
    addTab(id, "New tab", "none");
    return id;
  }, [addTab]);

  const closeTab = useCallback(
    (id: string) => {
      void api.closeSession(id).catch(() => {});
      requestedRef.current.delete(id);
      setSessions((all) => {
        const rest = all.filter((s) => s.id !== id);
        if (id === active) setActive(rest[rest.length - 1]?.id ?? "");
        return rest;
      });
    },
    [active],
  );

  const status = useCallback(
    (id: string, text: string, error: boolean) => {
      dispatch(id, { type: "status", payload: { session: id, text, isError: error } });
    },
    [dispatch],
  );

  // ---- backend events ----------------------------------------------------

  useEffect(() => {
    const offs = [
      onSession<WireCatalog>(Events_.catalog, (p) => dispatch(p.session, { type: "catalog", payload: p })),
      onSession<WireStream>(Events_.stream, (p) => dispatch(p.session, { type: "stream", payload: p })),
      onSession<WirePage>(Events_.page, (p) => dispatch(p.session, { type: "page", payload: p })),
      onSession<WireError>(Events_.error, (p) => dispatch(p.session, { type: "streamError", payload: p })),
      onSession<WireStatus>(Events_.status, (p) => dispatch(p.session, { type: "status", payload: p })),
      onSession<{ session: string; columns: WireColumn[] }>(Events_.columns, (p) =>
        dispatch(p.session, { type: "queryColumns", columns: p.columns }),
      ),
    ];
    return () => offs.forEach((off) => off());
  }, [dispatch]);

  // A status message fades on its own, as the old statusbar did.
  useEffect(() => {
    if (!current?.status?.text) return;
    const t = window.setTimeout(
      () =>
        dispatch(current.id, {
          type: "status",
          payload: { session: current.id, text: "", isError: false },
        }),
      STATUS_MS,
    );
    return () => window.clearTimeout(t);
  }, [current?.status, current?.id, dispatch]);

  // A database named on the command line opens as the first tab.
  const started = useRef(false);
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void (async () => {
      // A rejected call here must not take the whole start-up with it: the
      // connect screen is usable without a recents list.
      try {
        setRecents(await api.recents());
      } catch {
        setRecents([]);
      }
      const arg = await api.startupArg();
      if (arg === "") return;
      try {
        const res = await api.openSQLite(arg);
        addTab(res.id, res.label, res.kind);
        setRecents(await api.recents());
        // The placeholder was never connected, so a database named on the
        // command line replaces it rather than opening beside it.
        setSessions((all) => all.filter((s) => s.id !== PLACEHOLDER));
      } catch (err) {
        status(PLACEHOLDER, errorText(err), true);
      }
    })();
  }, [addTab, status]);

  useEffect(() => {
    const applied =
      theme === "system" ? (window.matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark") : theme;
    document.documentElement.dataset.theme = applied;
    localStorage.setItem("fastview.theme", theme);
  }, [theme]);

  // ---- actions -----------------------------------------------------------

  const filterRef = useRef<HTMLInputElement | null>(null);
  const viewportH = useRef(600);

  const needPages = useCallback((s: SessionState, first: number, last: number) => {
    if (s.pendingRow >= 0 || s.verifying || s.mode !== "data") return;
    const have = s.rows.length;
    if (last < have) return;
    const startPage = Math.floor(have / PAGE_SIZE);
    const endPage = Math.floor(last / PAGE_SIZE);
    if (endPage < startPage) return;
    let byGen = requestedRef.current.get(s.id);
    if (!byGen) {
      byGen = new Map();
      requestedRef.current.set(s.id, byGen);
    }
    let seen = byGen.get(s.gen);
    if (!seen) {
      seen = new Set();
      byGen.set(s.gen, seen);
    }
    const pages: number[] = [];
    for (let p = startPage; p <= endPage; p++) {
      if (!seen.has(p)) {
        seen.add(p);
        pages.push(p);
      }
    }
    if (pages.length === 0) return;
    void api.ensurePages(s.id, s.gen, pages).catch((err) => status(s.id, errorText(err), true));
  }, [status]);

  const pickNode = useCallback(
    (s: SessionState, key: string) => {
      dispatch(s.id, { type: "selectNode", key });
      setNodeCursor(key);
      setZone("sidebar");
      void api.selectNode(s.id, key).catch((err) => status(s.id, errorText(err), true));
    },
    [dispatch, status],
  );

  const selectCell = useCallback(
    (s: SessionState, click: CellClick) => {
      setZone("grid");
      if (click.col >= 0) {
        dispatch(s.id, { type: "setCursor", row: click.row, col: click.col });
      } else {
        dispatch(s.id, { type: "selectRow", row: click.row, extend: click.extend, toggle: click.toggle });
      }
    },
    [dispatch],
  );

  const save = useCallback(
    (s: SessionState, advance: number) => {
      if (s.busy || s.verifying) {
        status(s.id, "wait for the current write to finish", true);
        return;
      }
      const column = columnAt(s, s.col);
      if (!column) {
        status(s.id, "select a column to save", true);
        return;
      }
      const parsed = parseFieldValue(s.field, column.nullable);
      if (parsed.notNull) {
        dispatch(s.id, { type: "editorError", text: `${column.name} is NOT NULL` });
        status(s.id, `${column.name} is NOT NULL; NULL is not allowed`, true);
        return;
      }
      dispatch(s.id, { type: "commitEdit" });

      if (s.pendingRow >= 0) {
        const values = { ...s.pendingValues, [column.name]: parsed.value };
        dispatch(s.id, { type: "beginVerify" });
        dispatch(s.id, { type: "busy", on: true });
        void (async () => {
          try {
            await api.insertRow(s.id, Object.keys(values), Object.values(values));
            dispatch(s.id, { type: "clearEditor" });
          } catch (err) {
            dispatch(s.id, { type: "endVerify" });
            status(s.id, errorText(err), true);
          } finally {
            dispatch(s.id, { type: "busy", on: false });
          }
        })();
        return;
      }
      const node = s.node;
      if (!node) return;
      const row = s.selRow;
      if (row < 0 || row >= s.rows.length) {
        status(s.id, "select a row to save", true);
        return;
      }
      const pkIdx = node.columns.findIndex((c) => c.name === node.pkCol);
      const pkVal = pkIdx >= 0 ? cellAt(s, row, pkIdx) : null;
      const oldValue = cellAt(s, row, s.col);
      dispatch(s.id, { type: "patchCell", row, col: s.col, value: parsed.value });
      dispatch(s.id, { type: "busy", on: true });
      const needsVerify = s.sortCol !== "" && column.name === s.sortCol;
      if (needsVerify) dispatch(s.id, { type: "beginVerify" });
      void (async () => {
        try {
          const result = await api.updateCell(s.id, node.pkCol, pkVal, column.name, parsed.value);
          if (result && result.verified && result.row) {
            dispatch(s.id, { type: "confirmRow", index: row, pkCol: node.pkCol, pkVal, row: result.row });
          }
          dispatch(s.id, { type: "revertField" });
          if (advance !== 0) {
            dispatch(s.id, { type: "setCursor", row: clampRow(row, advance, s.rows.length), col: s.col });
          }
        } catch (err) {
          dispatch(s.id, { type: "patchCell", row, col: s.col, value: oldValue });
          if (needsVerify) dispatch(s.id, { type: "endVerify" });
          status(s.id, errorText(err), true);
        } finally {
          dispatch(s.id, { type: "busy", on: false });
        }
      })();
    },
    [dispatch, status],
  );

  const revert = useCallback(
    (s: SessionState) => {
      // Discarding an unfinished row is not an edit to undo — nothing was ever
      // written — so it drops out of the view.
      if (s.pendingRow >= 0) {
        dispatch(s.id, { type: "discardInsert" });
        void api.endInsert(s.id).catch(() => {});
        return;
      }
      dispatch(s.id, { type: "revertField" });
    },
    [dispatch],
  );

  const deleteSelected = useCallback(
    (s: SessionState) => {
      if (s.busy || s.verifying) {
        status(s.id, "wait for the current write to finish", true);
        return;
      }
      if (s.pendingRow >= 0) {
        revert(s);
        return;
      }
      const node = s.node;
      if (!node || s.selRow < 0) {
        status(s.id, "select a row first", true);
        return;
      }
      const pkIdx = node.columns.findIndex((c) => c.name === node.pkCol);
      const indexes = (s.selection.length > 0 ? s.selection : [s.selRow]).filter((r) => r >= 0 && r < s.rows.length);
      const refs = indexes.map((r) => ({ col: node.pkCol, val: cellAt(s, r, pkIdx) }));
      if (refs.length === 0) {
        status(s.id, "select a row first", true);
        return;
      }
      setConfirm({
        title:
          refs.length > 1 ? `Delete ${refs.length} rows from ${node.name}?` : `Delete this row from ${node.name}?`,
        message: "This cannot be undone.",
        run: () => {
          dispatch(s.id, { type: "removeRows", indexes });
          dispatch(s.id, { type: "busy", on: true });
          void (async () => {
            try {
              await api.deleteRows(s.id, refs);
            } catch (err) {
              status(s.id, errorText(err), true);
            } finally {
              dispatch(s.id, { type: "busy", on: false });
            }
          })();
        },
      });
    },
    [dispatch, revert, status],
  );

  const insertRow = useCallback(
    (s: SessionState) => {
      if (!s.node) return;
      if (s.busy || s.verifying || s.pendingRow >= 0) {
        status(s.id, "finish the row you are already adding first", true);
        return;
      }
      void api
        .beginInsert(s.id)
        .then((row) => {
          dispatch(s.id, { type: "beginInsert", row });
          setZone("grid");
        })
        .catch((err) => status(s.id, errorText(err), true));
    },
    [dispatch, status],
  );

  const applyFilter = useCallback(
    (s: SessionState, fragment: string) => {
      dispatch(s.id, { type: "filterText", text: fragment });
      void api
        .setFilter(s.id, fragment)
        .then(() => dispatch(s.id, { type: "applyFilter", text: fragment }))
        .catch((err) => {
          dispatch(s.id, { type: "filterError", text: errorText(err) });
          status(s.id, errorText(err), true);
        });
    },
    [dispatch, status],
  );

  const sortBy = useCallback(
    (s: SessionState, col: string) => {
      dispatch(s.id, { type: "toggleSort", col });
      // The reducer decided the direction; send the same answer to the backend,
      // because it is what will build the SQL.
      const dir = s.sortCol === col ? (s.sortDir === 1 ? 2 : 0) : 1;
      void api.setSort(s.id, col, dir).catch((err) => status(s.id, errorText(err), true));
    },
    [dispatch, status],
  );

  const exportCsv = useCallback(
    (s: SessionState) => {
      const many = s.selection.length > 1;
      const rows = many ? s.selection.map((r) => s.rows[r]).filter(Boolean) : [];
      void api.exportCSV(s.id, s.node?.name ?? "export", many ? rows : []).catch((err) =>
        status(s.id, errorText(err), true),
      );
    },
    [status],
  );

  const copy = useCallback((s: SessionState, what: "cell" | "row") => {
    const row = s.rows[s.selRow];
    if (!row) return;
    if (what === "cell") {
      void copyToClipboard(cellAt(s, s.selRow, s.col >= 0 ? s.col : 0) ?? "");
      return;
    }
    const rows = (s.selection.length > 1 ? s.selection : [s.selRow]).map((r) => s.rows[r]).filter(Boolean);
    void copyToClipboard(rows.length > 1 ? tsvRows(rows) : tsv(row));
  }, []);

  const enabled = useMemo<Record<string, boolean>>(() => {
    const s = current;
    const hasRow = !!s && s.selRow >= 0 && s.selRow < s.rows.length;
    const data = s?.mode === "data";
    return {
      open: true,
      export: data && !!s?.node,
      refresh: data && !!s?.node,
      detail: data && hasRow,
      insert: data && hasRow && !!s?.node?.writable,
      save: data && hasRow && !!s?.node?.writable && s.field !== s.baseline,
      revert: data && hasRow && s.field !== s.baseline,
      delete: data && hasRow && !!s?.node?.writable,
    };
  }, [current]);

  const activateToolbar = useCallback(
    (name: string) => {
      const s = current;
      if (!s) return;
      switch (name) {
        case "open":
          newTab();
          break;
        case "export":
          if (enabled.export) exportCsv(s);
          else status(s.id, "select a table first", true);
          break;
        case "refresh":
          void api.refresh(s.id).catch((err) => status(s.id, errorText(err), true));
          break;
        case "detail":
          dispatch(s.id, { type: "toggleDetail" });
          break;
        case "insert":
          insertRow(s);
          break;
        case "save":
          save(s, 0);
          break;
        case "revert":
          revert(s);
          break;
        case "delete":
          deleteSelected(s);
          break;
        case "data":
          dispatch(s.id, { type: "mode", mode: "data" });
          break;
        case "query":
          dispatch(s.id, { type: "mode", mode: "query" });
          break;
      }
    },
    [current, deleteSelected, dispatch, enabled.export, exportCsv, insertRow, newTab, status],
  );

  const runAction = useCallback(
    (action: Action, s: SessionState) => {
      const rowCount = s.rows.length;
      switch (action) {
        case "cycleZone":
          setZone((z) => ZONES[(ZONES.indexOf(z) + 1) % ZONES.length]);
          break;
        case "open":
          newTab();
          break;
        case "focusFilter":
          setZone("filter");
          filterRef.current?.focus();
          break;
        case "export":
          activateToolbar("export");
          break;
        case "refresh":
          activateToolbar("refresh");
          break;
        case "toolbarNext":
          setToolbarCursor((c) => (c + 1) % TOOLBAR_ACTIONS.length);
          break;
        case "toolbarPrev":
          setToolbarCursor((c) => (c + TOOLBAR_ACTIONS.length - 1) % TOOLBAR_ACTIONS.length);
          break;
        case "activateToolbar":
          activateToolbar(TOOLBAR_ACTIONS[toolbarCursor]);
          break;
        case "nodeDown":
        case "nodeUp":
        case "nodeHome":
        case "nodeEnd": {
          const keys = s.nodes.map((n) => n.key);
          if (keys.length === 0) break;
          const at = keys.indexOf(nodeCursor);
          let next = at;
          if (action === "nodeDown") next = Math.min(at + 1, keys.length - 1);
          if (action === "nodeUp") next = at <= 0 ? 0 : at - 1;
          if (action === "nodeHome") next = 0;
          if (action === "nodeEnd") next = keys.length - 1;
          if (at === -1) next = 0;
          setNodeCursor(keys[next]);
          break;
        }
        case "nodeExpand":
        case "nodeCollapse":
          // Groups collapse by click; the tree is flat, so there is nothing to
          // expand from the keyboard. The keys are still bound so they are not
          // dead in the map.
          break;
        case "nodeActivate":
          if (nodeCursor) pickNode(s, nodeCursor);
          break;
        case "rowDown":
          dispatch(s.id, { type: "setCursor", row: clampRow(s.selRow, 1, rowCount), col: s.col });
          break;
        case "rowUp":
          dispatch(s.id, { type: "setCursor", row: clampRow(s.selRow, -1, rowCount), col: s.col });
          break;
        case "rowPageDown":
          dispatch(s.id, {
            type: "setCursor",
            row: clampRow(s.selRow, visibleRowCount(viewportH.current), rowCount),
            col: s.col,
          });
          break;
        case "rowPageUp":
          dispatch(s.id, {
            type: "setCursor",
            row: clampRow(s.selRow, -visibleRowCount(viewportH.current), rowCount),
            col: s.col,
          });
          break;
        case "rowHome":
          dispatch(s.id, { type: "setCursor", row: rowCount > 0 ? 0 : -1, col: s.col });
          break;
        case "rowEnd":
          dispatch(s.id, { type: "setCursor", row: rowCount - 1, col: s.col });
          break;
        case "colRight":
          dispatch(s.id, { type: "setCursor", row: s.selRow, col: clampCol(s.col, 1, s.node?.columns.length ?? 0) });
          break;
        case "colLeft":
          dispatch(s.id, { type: "setCursor", row: s.selRow, col: clampCol(s.col, -1, s.node?.columns.length ?? 0) });
          break;
        case "beginEdit":
          if (s.selRow >= 0 && s.col >= 0) {
            dispatch(s.id, { type: "beginEdit", row: s.selRow, col: s.col });
          }
          break;
        case "insertRow":
          if (s.busy || s.verifying) status(s.id, "wait for the current write to finish", true);
          else insertRow(s);
          break;
        case "deleteRows":
          if (s.busy || s.verifying) status(s.id, "wait for the current write to finish", true);
          else deleteSelected(s);
          break;
        case "rowDetail":
          if (s.selRow >= 0) dispatch(s.id, { type: "toggleDetail" });
          break;
        case "copyCell":
          copy(s, "cell");
          break;
        case "copyRow":
          copy(s, "row");
          break;
        case "saveCell":
          save(s, 1);
          break;
        case "revertCell":
          revert(s);
          break;
        case "dismiss":
          if (menu) setMenu(null);
          else if (s.pendingRow >= 0) revert(s);
          else applyFilter(s, s.filter);
          break;
      }
    },
    [
      activateToolbar,
      applyFilter,
      copy,
      deleteSelected,
      dispatch,
      insertRow,
      menu,
      newTab,
      nodeCursor,
      pickNode,
      revert,
      save,
      status,
      toolbarCursor,
    ],
  );

  // ---- keyboard ----------------------------------------------------------

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const s = current;
      if (!s) return;
      const target = e.target as HTMLElement | null;
      const action = resolveKey(e, {
        zone,
        editorFocused: target instanceof HTMLInputElement && target.classList.contains("cell-edit"),
        filterFocused: target === filterRef.current,
        dialogOpen: confirm !== null,
        menuOpen: menu !== null,
      });
      if (shouldPreventDefault(e)) e.preventDefault();
      if (!action) return;
      e.preventDefault();
      runAction(action, s);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [confirm, current, menu, runAction, zone]);

  const openMenu = useCallback(
    (s: SessionState, req: MenuRequest) => {
      const node = s.node;
      const column = node?.columns[req.col];
      const rowOk = req.row >= 0 && req.row < s.rows.length;
      const writable = s.mode === "data" && !!node?.writable;
      const items: MenuItem[] = [
        {
          label: "Edit cell",
          shortcut: "F2",
          disabled: !writable || !column?.editable,
          action: () => {
            dispatch(s.id, { type: "beginEdit", row: req.row, col: req.col });
            setZone("grid");
          },
        },
        { label: "Copy cell", shortcut: "Ctrl+C", disabled: !rowOk, action: () => copy(s, "cell") },
        { label: "Copy row", shortcut: "Shift+Ctrl+C", disabled: !rowOk, action: () => copy(s, "row") },
        { label: "View cell", disabled: !rowOk, action: () => setViewer({ row: req.row, col: req.col }) },
        { label: "Row info", action: () => dispatch(s.id, { type: "toggleDetail" }) },
        { label: "Insert row", shortcut: "Ctrl+I", disabled: !writable, action: () => insertRow(s) },
        {
          label: s.selection.length > 1 ? `Delete ${s.selection.length} rows` : "Delete row",
          shortcut: "Del",
          disabled: !writable,
          danger: true,
          action: () => deleteSelected(s),
        },
      ];
      setMenu({ ...req, items });
    },
    [copy, deleteSelected, dispatch, insertRow],
  );

  // ---- render ------------------------------------------------------------

  const tabs: Tab[] = sessions.map((s) => ({
    id: s.id,
    label: s.state.label || "New tab",
    connected: s.state.nodes.length > 0,
  }));

  const connected = current && current.nodes.length > 0;

  return (
    <div className="app">
      <TabBar tabs={tabs} active={active} onSelect={setActive} onNew={newTab} onClose={closeTab} />

      {!current ? null : (
        <>
          {connected ? (
            <Toolbar
              state={current}
              theme={theme}
              onTheme={setTheme}
              enabled={enabled}
              cursor={toolbarCursor}
              onActivate={activateToolbar}
            />
          ) : null}

          {!connected ? (
            <ConnectView
              recents={recents}
              onOpened={(res) => {
                addTab(res.id, res.label, res.kind);
                void api.recents().then(setRecents);
              }}
              onStatus={(text, error) => status(current.id, text, error)}
            />
          ) : (
            <div className="body">
              <Sidebar state={current} cursorKey={nodeCursor} onPick={(key) => pickNode(current, key)} />

              <div className="main">
                {current.mode === "data" ? (
                  <FilterBar
                    ref={filterRef}
                    state={current}
                    onText={(text) => dispatch(current.id, { type: "filterText", text })}
                    onApply={(text) => applyFilter(current, text)}
                  />
                ) : (
                  <QueryConsole
                    state={current}
                    onSql={(sql) => dispatch(current.id, { type: "querySql", sql })}
                    onStatus={(text, error) => status(current.id, text, error)}
                  />
                )}

                <Grid
                  state={current}
                  focused={zone === "grid"}
                  page={1}
                  onBeginEdit={(row, col) => dispatch(current.id, { type: "beginEdit", row, col })}
                  onEditText={(text) => dispatch(current.id, { type: "editor", text })}
                  onCommitEdit={(advance) => {
                    dispatch(current.id, { type: "commitEdit" });
                    save(current, advance);
                  }}
                  onCancelEdit={() => dispatch(current.id, { type: "cancelEdit" })}
                  onViewport={(h) => {
                    viewportH.current = h;
                  }}
                  onNeedRows={(first, last) => needPages(current, first, last)}
                  onSelect={(click) => selectCell(current, click)}
                  onOpenMenu={(req) => openMenu(current, req)}
                  onSort={(col) => sortBy(current, col)}
                  onResize={(widths) => dispatch(current.id, { type: "widths", widths })}
                  onRetry={() => void api.refresh(current.id)}
                />

              </div>

              {current.showDetail ? (
                <RowDetail state={current} onClose={() => dispatch(current.id, { type: "toggleDetail" })} />
              ) : null}
            </div>
          )}

          <Statusbar state={current} />
        </>
      )}

      {menu ? <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => setMenu(null)} /> : null}

      {confirm ? (
        <ConfirmDialog
          title={confirm.title}
          message={confirm.message}
          confirmLabel="Delete"
          onConfirm={() => {
            confirm.run();
            setConfirm(null);
          }}
          onCancel={() => setConfirm(null)}
        />
      ) : null}

      {viewer && current?.node ? (
        <CellViewer
          cell={cellAt(current, viewer.row, viewer.col)}
          encoding={current.node.columns[viewer.col]?.encoding ?? "text"}
          column={current.node.columns[viewer.col]?.name ?? ""}
          onClose={() => setViewer(null)}
        />
      ) : null}
    </div>
  );
}
