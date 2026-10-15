import { useEffect, useRef, useState } from "react";

export type SelectProps = {
  value: string;
  options: { value: string; label: string }[];
  onChange: (value: string) => void;
  id?: string;
  /** Accessible label for the control itself. */
  label: string;
};

/**
 * Select is a styled replacement for a native <select>. A native one cannot be
 * themed inside a webview: the closed box takes its colours from the GTK theme,
 * and the popup is drawn by the toolkit — the dark palette never reaches either
 * half, which is how you end up with white-on-white text on the connect card.
 */
export function Select({ value, options, onChange, id, label }: SelectProps) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
        e.stopPropagation();
      }
    };
    window.addEventListener("mousedown", away);
    window.addEventListener("keydown", esc, true);
    return () => {
      window.removeEventListener("mousedown", away);
      window.removeEventListener("keydown", esc, true);
    };
  }, [open]);

  const current = options.find((o) => o.value === value) ?? options[0];

  return (
    <div className="select" ref={root}>
      <button
        type="button"
        id={id}
        className="select-box"
        aria-label={label}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            setOpen((v) => !v);
          } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            if (!open) {
              setOpen(true);
              return;
            }
            const at = options.findIndex((o) => o.value === value);
            const next = e.key === "ArrowDown" ? Math.min(at + 1, options.length - 1) : Math.max(at - 1, 0);
            onChange(options[next].value);
          }
        }}
      >
        <span>{current?.label ?? value}</span>
        <span className="chev">{open ? "▴" : "▾"}</span>
      </button>

      {open ? (
        <div className="select-menu" role="listbox" aria-label={label}>
          {options.map((o) => (
            <button
              type="button"
              key={o.value}
              role="option"
              aria-selected={o.value === value}
              className="select-item"
              onClick={() => {
                onChange(o.value);
                setOpen(false);
              }}
            >
              {o.label}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}
