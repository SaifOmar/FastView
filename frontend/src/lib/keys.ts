// The keyboard map. One pure function from a DOM key event to an action, so
// the whole map is table-testable and the shell holds no key handling at all.
//
// The shape comes from the Gio shell: four zones cycled with Tab, and every
// zone-scoped key gated on which zone is active, so the grid's arrows are never
// typed into the filter box and the filter's Esc is never a grid command.
//
// Directions are separate actions rather than one "move" with an argument: a
// handler that has to re-read the event to know which way to go is a handler
// that will eventually get it backwards.

export type Zone = "toolbar" | "sidebar" | "grid" | "filter";

export type Action =
  // shell-wide
  | "cycleZone"
  | "open"
  | "focusFilter"
  | "export"
  | "refresh"
  // toolbar
  | "toolbarNext"
  | "toolbarPrev"
  | "activateToolbar"
  // sidebar
  | "nodeDown"
  | "nodeUp"
  | "nodeHome"
  | "nodeEnd"
  | "nodeExpand"
  | "nodeCollapse"
  | "nodeActivate"
  // grid
  | "rowDown"
  | "rowUp"
  | "rowPageDown"
  | "rowPageUp"
  | "rowHome"
  | "rowEnd"
  | "colRight"
  | "colLeft"
  | "beginEdit"
  | "insertRow"
  | "deleteRows"
  | "rowDetail"
  | "copyCell"
  | "copyRow"
  // overlays and inputs
  | "saveCell"
  | "revertCell"
  | "menuUp"
  | "menuDown"
  | "menuActivate"
  | "dismiss";

export type KeyLike = {
  key: string;
  ctrlKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
  metaKey: boolean;
};

/** What the caller knows about the current focus, which decides who sees the key. */
export type KeyContext = {
  zone: Zone;
  /** The editor bar's field: Enter saves and Esc reverts. */
  editorFocused?: boolean;
  /** The filter field: Esc reverts the pending fragment. */
  filterFocused?: boolean;
  /** A modal confirm dialog: it captures everything. */
  dialogOpen?: boolean;
  /** A context menu is open: Esc and the arrows belong to it. */
  menuOpen?: boolean;
};

/** toolbarButtons is the toolbar's activation order, and the cursor's walk. */
export const toolbarButtons = [
  "open",
  "export",
  "refresh",
  "detail",
  "insert",
  "save",
  "revert",
  "delete",
] as const;

export function isCtrl(e: KeyLike): boolean {
  return e.ctrlKey && !e.metaKey;
}

/**
 * resolveKey maps a key press to the action it means, or null when nothing
 * should happen. Only the active zone's bindings apply.
 */
export function resolveKey(e: KeyLike, ctx: KeyContext): Action | null {
  // A modal dialog captures everything. This comes first because the Delete that
  // opened it would otherwise reach the grid and re-fire.
  if (ctx.dialogOpen) return null;

  if (ctx.menuOpen) {
    switch (e.key) {
      case "Escape":
        return "dismiss";
      case "ArrowUp":
        return "menuUp";
      case "ArrowDown":
        return "menuDown";
      case "Enter":
        return "menuActivate";
      default:
        return null;
    }
  }

  // The editor bar's field owns its caret keys; only the two form-style
  // shortcuts are added here.
  if (ctx.editorFocused) {
    if (e.key === "Enter") return "saveCell";
    if (e.key === "Escape") return "revertCell";
    return null;
  }

  const ctrl = isCtrl(e);

  // Tab cycles zones and is consumed everywhere: inside the filter it must not
  // walk the browser's focus ring instead.
  if (e.key === "Tab") return "cycleZone";

  // Ctrl+C and Ctrl+Shift+C are checked together, and the Shift is read off the
  // event rather than split into two filters. The Gio shell matched a plain
  // Ctrl+C against the row-copy filter first, so copying a cell copied the
  // whole row.
  if (ctrl && e.key.toLowerCase() === "c" && ctx.zone === "grid") {
    return e.shiftKey ? "copyRow" : "copyCell";
  }

  if (ctrl && !e.shiftKey) {
    switch (e.key.toLowerCase()) {
      case "o":
        return "open";
      case "f":
        return "focusFilter";
      case "e":
        return "export";
      case "r":
        return "refresh";
      case "i":
        // The Insert key is not nameable in every layout, so Ctrl+I is the
        // chord that reaches the same intent everywhere.
        return ctx.zone === "grid" ? "insertRow" : null;
    }
  }
  if (e.key === "F5") return "refresh";

  // The filter field's Esc reverts a pending fragment and clears the filter.
  if (ctx.filterFocused) {
    if (e.key === "Escape") return "dismiss";
    return null;
  }

  switch (ctx.zone) {
    case "toolbar":
      return toolbarKey(e);
    case "sidebar":
      return sidebarKey(e);
    case "grid":
      return gridKey(e);
    default:
      return null;
  }
}

function toolbarKey(e: KeyLike): Action | null {
  switch (e.key) {
    case "ArrowDown":
    case "ArrowRight":
      return "toolbarNext";
    case "ArrowUp":
    case "ArrowLeft":
      return "toolbarPrev";
    case "Enter":
      return "activateToolbar";
    default:
      return null;
  }
}

function sidebarKey(e: KeyLike): Action | null {
  switch (e.key) {
    case "ArrowDown":
      return "nodeDown";
    case "ArrowUp":
      return "nodeUp";
    case "Home":
      return "nodeHome";
    case "End":
      return "nodeEnd";
    case "ArrowRight":
      return "nodeExpand";
    case "ArrowLeft":
      return "nodeCollapse";
    case "Enter":
      return "nodeActivate";
    default:
      return null;
  }
}

function gridKey(e: KeyLike): Action | null {
  switch (e.key) {
    case "ArrowDown":
      return "rowDown";
    case "ArrowUp":
      return "rowUp";
    case "PageDown":
      return "rowPageDown";
    case "PageUp":
      return "rowPageUp";
    case "Home":
      return "rowHome";
    case "End":
      return "rowEnd";
    case "ArrowRight":
      return "colRight";
    case "ArrowLeft":
      return "colLeft";
    case "F2":
      return "beginEdit";
    case "Delete":
      return "deleteRows";
    case "Enter":
      return "rowDetail";
    default:
      return null;
  }
}

/**
 * preventDefaultKeys are the chords the webview would otherwise answer itself:
 * F5 and Ctrl+R reload the page, Ctrl+F opens find, Ctrl+E and Ctrl+P print.
 */
export function shouldPreventDefault(e: KeyLike): boolean {
  if (isCtrl(e) || e.metaKey) {
    switch (e.key.toLowerCase()) {
      case "r":
      case "f":
      case "e":
      case "p":
      case "s":
      case "w":
        return true;
      default:
        return e.key === "F5";
    }
  }
  return e.key === "F5";
}
