export type Tab = { id: string; label: string; connected: boolean };

/**
 * TabBar is one tab per open database, plus the button that opens another. Tabs
 * are how the app became a multi-database tool: the old build replaced the
 * connection instead of keeping it.
 */
export function TabBar({
  tabs,
  active,
  onSelect,
  onNew,
  onClose,
}: {
  tabs: Tab[];
  active: string;
  onSelect: (id: string) => void;
  onNew: () => void;
  onClose: (id: string) => void;
}) {
  return (
    <div className="tabbar" role="tablist">
      {tabs.map((t) => (
        <div
          key={t.id}
          className="tab"
          role="tab"
          aria-selected={t.id === active}
          onClick={() => onSelect(t.id)}
          title={t.label}
        >
          <span className="dot" style={{ background: t.connected ? "var(--ok)" : "var(--text-faint)" }} />
          <span className="name">{t.label}</span>
          {tabs.length > 1 ? (
            <button
              className="close"
              title="Close tab"
              onClick={(e) => {
                e.stopPropagation();
                onClose(t.id);
              }}
            >
              ✕
            </button>
          ) : null}
        </div>
      ))}
      <button className="tab-new" title="Open another database (Ctrl+O)" onClick={onNew}>
        +
      </button>
    </div>
  );
}
