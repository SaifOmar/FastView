import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { formatCell, type Cell } from "../lib/format";
import { ROW_H, clampWidth, columnAtX, rowAtY, totalWidth, widthsFor, windowRows } from "../lib/columns";
import type { SessionState, WireColumn } from "../state/session";

/** A cell click, with enough information for the shell to act on it. */
export type CellClick = {
  row: number;
  col: number;
  extend: boolean;
  toggle: boolean;
};

export type MenuRequest = { row: number; col: number; x: number; y: number };

type Props = {
  state: SessionState;
  focused: boolean;
  page: number;
  onSelect: (click: CellClick) => void;
  onOpenMenu: (req: MenuRequest) => void;
  onBeginEdit: (row: number, col: number) => void;
  onEditText: (text: string) => void;
  onCommitEdit: (advance: number) => void;
  onCancelEdit: () => void;
  onSort: (col: string) => void;
  onResize: (widths: Record<string, Record<string, number>>) => void;
  onRetry: () => void;
  /** Reports the viewport height, which is what PageUp and PageDn page by. */
  onViewport: (h: number) => void;
  onNeedRows: (first: number, last: number) => void;
};

export function Grid({
  state,
  focused,
  page,
  onSelect,
  onOpenMenu,
  onBeginEdit,
  onEditText,
  onCommitEdit,
  onCancelEdit,
  onSort,
  onResize,
  onRetry,
  onViewport,
  onNeedRows,
}: Props) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [viewport, setViewport] = useState({ w: 800, h: 600 });

  const columns = state.node?.columns ?? state.queryCols;
  const widths = useMemo(() => widthsFor(state), [state.nodeKey, state.widths, state.node, state.queryCols]);
  const canvasW = totalWidth(widths);
  const canvasH = state.rows.length * ROW_H;
  const { first, last } = windowRows(scrollTop, viewport.h, state.rows.length);

  // The viewport is measured rather than assumed: a window resize must not
  // leave a screenful of rows unmounted at the bottom.
  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const measure = () => {
      setViewport({ w: el.clientWidth, h: el.clientHeight });
      onViewport(el.clientHeight);
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [onViewport]);

  useEffect(() => {
    onNeedRows(first, last);
  }, [first, last, state.rows.length, state.gen, onNeedRows]);

  // Follow the cursor: keyboard navigation has to bring the row into view, and
  // this is the only place that knows where the viewport actually is.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el || state.selRow < 0) return;
    const top = state.selRow * ROW_H;
    if (top < el.scrollTop) el.scrollTop = top;
    else if (top + ROW_H > el.scrollTop + el.clientHeight) el.scrollTop = top + ROW_H - el.clientHeight;
  }, [state.selRow]);

  // The cell cursor can sit outside a horizontal scroll, since columns resize
  // and the table can be much wider than the window.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el || state.col < 0 || !widths[state.col]) return;
    let left = 0;
    for (let i = 0; i < state.col; i++) left += widths[i];
    const right = left + widths[state.col];
    if (left < el.scrollLeft) el.scrollLeft = left;
    else if (right > el.scrollLeft + el.clientWidth) el.scrollLeft = right - el.clientWidth;
  }, [state.col, widths]);

  /**
   * hitTest resolves a pointer position to a cell, measured against the canvas
   * rather than the scroll container. The header sits inside that container, so
   * measuring from its top edge put every click one row below the row it was
   * aimed at.
   */
  const hitTest = useCallback(
    (e: React.MouseEvent) => {
      const canvas = canvasRef.current;
      if (!canvas) return null;
      const box = canvas.getBoundingClientRect();
      const row = rowAtY(e.clientY - box.top, state.rows.length);
      const col = columnAtX(widths, e.clientX - box.left);
      if (row < 0 || col < 0) return null;
      return { row, col };
    },
    [widths, state.rows.length],
  );

  const resize = useRef<{ col: number; startX: number; startW: number; moved: boolean } | null>(null);
  useEffect(() => {
    const move = (e: PointerEvent) => {
      const drag = resize.current;
      if (!drag || !state.node) return;
      drag.moved = true;
      const table = { ...(state.widths[state.nodeKey] ?? {}) };
      table[state.node.columns[drag.col].name] = clampWidth(drag.startW + (e.clientX - drag.startX));
      onResize({ ...state.widths, [state.nodeKey]: table });
    };
    const up = () => {
      resize.current = null;
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    return () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
  }, [onResize, state.node, state.nodeKey, state.widths]);

  const selected = useMemo(() => new Set(state.selection), [state.selection]);
  // Until a table is picked there are no columns, so the canvas would carry a
  // width of zero and an absolutely centred hint inside it would pin itself to
  // the left edge. An empty canvas is the panel's full width instead.
  const bodyW = canvasW > 0 ? canvasW : "100%";
  const showEmpty = state.rows.length === 0 && !state.loading;

  return (
    <div
      className="gridscroll"
      ref={scrollRef}
      data-page={page}
      tabIndex={focused ? 0 : -1}
      onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
    >
      {/* The header lives inside the scroller so it scrolls in lockstep with the
          rows; sticky keeps it pinned to the top. */}
      <div className="gridhead" style={{ width: canvasW }}>
        {columns.map((col, i) => (
          <div
            key={col.name}
            className="colhead"
            style={{ width: widths[i] }}
            title={`${col.name} ${col.dbType}${col.nullable ? "" : " NOT NULL"}`}
            onClick={() => {
              // Releasing a resize on the same header is not a request to sort.
              if (resize.current?.moved) return;
              onSort(col.name);
            }}
          >
            <span className="name">{col.name}</span>
            {state.sortCol === col.name ? <span className="sort">{state.sortDir === 1 ? "▲" : "▼"}</span> : null}
            {col.isPK ? <span className="type">pk</span> : null}
            <span
              className="grip"
              title="Drag to resize"
              onPointerDown={(e) => {
                e.preventDefault();
                e.stopPropagation();
                resize.current = { col: i, startX: e.clientX, startW: widths[i], moved: false };
              }}
            />
          </div>
        ))}
      </div>

      <div
        className="gridcanvas"
        ref={canvasRef}
        style={{ width: bodyW, height: Math.max(canvasH, state.rows.length === 0 ? viewport.h : 0) }}
        onMouseDown={(e) => {
          const hit = hitTest(e);
          if (!hit) return;
          onSelect({ ...hit, extend: e.shiftKey, toggle: e.ctrlKey || e.metaKey });
        }}
        onDoubleClick={(e) => {
          const hit = hitTest(e);
          if (!hit) return;
          e.preventDefault();
          onSelect({ ...hit, extend: false, toggle: false });
          onBeginEdit(hit.row, hit.col);
        }}
        onContextMenu={(e) => {
          const hit = hitTest(e);
          if (!hit) return;
          e.preventDefault();
          onSelect({ ...hit, extend: false, toggle: false });
          onOpenMenu({ row: hit.row, col: hit.col, x: e.clientX, y: e.clientY });
        }}
      >
        {state.rows.slice(first, last).map((row, k) => {
          const index = first + k;
          return (
            <GridRow
              key={index}
              index={index}
              cells={row}
              columns={columns}
              widths={widths}
              selected={selected.has(index)}
              cursor={state.selRow === index}
              cellCursor={state.col}
              pending={state.pendingRow === index}
              editing={state.editing}
              field={state.field}
              onEditText={onEditText}
              onCommitEdit={onCommitEdit}
              onCancelEdit={onCancelEdit}
              onBeginEdit={onBeginEdit}
            />
          );
        })}
        {showEmpty ? (
          state.error !== "" ? (
            <div className="grid-empty stack error">
              <div>{state.error}</div>
              <button className="btn" onClick={onRetry}>
                Retry
              </button>
            </div>
          ) : !state.node && state.mode === "data" ? (
            <div className="grid-empty">Select a table</div>
          ) : (
            <div className="grid-empty">No rows</div>
          )
        ) : null}
      </div>

      {state.loading && state.rows.length > 0 ? <div className="loadingchip">Loading…</div> : null}
    </div>
  );
}

/**
 * GridRow is one row of cells. It is memoized on the values it paints, so a
 * 100k-row table costs forty-odd mounted rows and a scroll mounts only what
 * scrolled in.
 */
const GridRow = memo(function GridRow({
  index,
  cells,
  columns,
  widths,
  selected,
  cursor,
  cellCursor,
  pending,
  editing,
  field,
  onEditText,
  onCommitEdit,
  onCancelEdit,
  onBeginEdit,
}: {
  index: number;
  cells: Cell[];
  columns: WireColumn[];
  widths: number[];
  selected: boolean;
  cursor: boolean;
  cellCursor: number;
  pending: boolean;
  editing: { row: number; col: number } | null;
  field: string;
  onEditText: (text: string) => void;
  onCommitEdit: (advance: number) => void;
  onCancelEdit: () => void;
  onBeginEdit: (row: number, col: number) => void;
}) {
  const cls = ["gridrow", selected ? "selected" : "", cursor ? "cursor" : "", pending ? "pending" : ""].join(" ");
  return (
    <div className={cls} style={{ top: index * ROW_H, width: totalWidth(widths) }} data-row={index}>
      {columns.map((col, i) => {
        const open = editing !== null && editing.row === index && editing.col === i;
        if (open) {
          return (
            <input
              key={col.name}
              className="cell cell-edit"
              style={{ width: widths[i] }}
              value={field}
              spellCheck={false}
              autoComplete="off"
              autoFocus
              onFocus={(e) => e.target.select()}
              onChange={(e) => onEditText(e.target.value)}
              onMouseDown={(e) => e.stopPropagation()}
              onDoubleClick={(e) => e.stopPropagation()}
              onKeyDown={(e) => {
                // The window-level map must not see these: Enter would open the
                // row inspector and Escape would clear the filter while a cell
                // is open.
                e.stopPropagation();
                if (e.key === "Enter") {
                  e.preventDefault();
                  onCommitEdit(e.shiftKey ? -1 : 1);
                } else if (e.key === "Escape") {
                  e.preventDefault();
                  onCancelEdit();
                } else if (e.key === "Tab") {
                  e.preventDefault();
                  onCommitEdit(0);
                }
              }}
            />
          );
        }
        const view = formatCell(cells[i] ?? null, col.encoding);
        return (
          <div
            key={col.name}
            className={["cell", view.kind, cellCursor === i ? "colfocus" : "", cursor && cellCursor === i ? "cursor" : ""].join(" ")}
            style={{ width: widths[i] }}
            title={view.kind === "text" && view.text ? view.text : undefined}
            onDoubleClick={(e) => {
              e.stopPropagation();
              onBeginEdit(index, i);
            }}
          >
            {view.text}
          </div>
        );
      })}
    </div>
  );
});
