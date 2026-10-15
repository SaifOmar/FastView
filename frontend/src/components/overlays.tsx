import { useEffect, useState } from "react";

export type MenuItem = {
  label: string;
  shortcut?: string;
  disabled?: boolean;
  danger?: boolean;
  action: () => void;
};

/**
 * ContextMenu is the right-click route to everything the grid can do. Items
 * carry their shortcut as a hint, not as the affordance: a user who never
 * learns a key can still do everything from here.
 */
export function ContextMenu({ x, y, items, onClose }: { x: number; y: number; items: MenuItem[]; onClose: () => void }) {
  const [cursor, setCursor] = useState(0);
  const [pos, setPos] = useState({ x, y });

  // Keep the card on screen: a right-click near an edge would otherwise open a
  // menu that runs off the window.
  useEffect(() => {
    const w = 220;
    const h = items.length * 26 + 8;
    setPos({ x: Math.min(x, window.innerWidth - w - 8), y: Math.min(y, window.innerHeight - h - 8) });
  }, [x, y, items.length]);

  const move = (delta: number) => {
    setCursor((c) => {
      let next = c;
      for (let i = 0; i < items.length; i++) {
        next = (next + delta + items.length) % items.length;
        if (!items[next].disabled) return next;
      }
      return c;
    });
  };

  const activate = (i: number) => {
    const item = items[i];
    if (item.disabled) return;
    item.action();
    onClose();
  };

  return (
    <>
      <div className="scrim" onMouseDown={onClose} />
      <div
        className="menu"
        style={{ left: pos.x, top: pos.y }}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") move(1);
          else if (e.key === "ArrowUp") move(-1);
          else if (e.key === "Enter") activate(cursor);
          else if (e.key === "Escape") onClose();
          else return;
          e.preventDefault();
        }}
        onMouseMove={(e) => {
          const i = Number((e.target as HTMLElement).dataset.index);
          if (!Number.isNaN(i)) setCursor(i);
        }}
      >
        {items.map((item, i) => (
          <div
            key={item.label}
            data-index={i}
            className={["menu-item", item.disabled ? "disabled" : "", item.danger ? "danger" : ""].join(" ")}
            style={i === cursor ? { background: "var(--surface-hi)" } : undefined}
            onClick={() => activate(i)}
          >
            <span>{item.label}</span>
            {item.shortcut ? <span className="key">{item.shortcut}</span> : null}
          </div>
        ))}
      </div>
    </>
  );
}

/**
 * ConfirmDialog is the one genuinely modal surface. It captures every key while
 * it is open, which is what stops the Delete that opened it from re-firing.
 */
export function ConfirmDialog({
  title,
  message,
  confirmLabel,
  onConfirm,
  onCancel,
}: {
  title: string;
  message: string;
  confirmLabel: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onCancel();
      } else if (e.key === "Enter") {
        e.preventDefault();
        onConfirm();
      } else if (e.key === "Tab") {
        // Two focusables and one key: the ring would otherwise escape the
        // dialog, which is the one thing a modal must not do.
        e.preventDefault();
      }
      e.stopPropagation();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [onConfirm, onCancel]);

  return (
    <div className="modal-scrim" onMouseDown={onCancel}>
      <div className="modal" onMouseDown={(e) => e.stopPropagation()}>
        <h2>{title}</h2>
        <p>{message}</p>
        <div className="actions">
          <button className="btn" onClick={onCancel}>
            Cancel
          </button>
          <button className="btn danger" onClick={onConfirm} autoFocus>
            {confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
