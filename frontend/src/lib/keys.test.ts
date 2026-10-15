import { describe, expect, it } from "vitest";

import { resolveKey, shouldPreventDefault, toolbarButtons, type KeyLike } from "./keys";

const key = (k: string, mods: Partial<KeyLike> = {}): KeyLike => ({
  key: k,
  ctrlKey: false,
  shiftKey: false,
  altKey: false,
  metaKey: false,
  ...mods,
});

describe("resolveKey", () => {
  it("keeps a plain Ctrl+C a cell copy and Ctrl+Shift+C a row copy", () => {
    // The distinction the Gio shell got wrong once: one filter matched both.
    expect(resolveKey(key("c", { ctrlKey: true }), { zone: "grid" })).toBe("copyCell");
    expect(resolveKey(key("C", { ctrlKey: true, shiftKey: true }), { zone: "grid" })).toBe("copyRow");
  });

  it("does not copy from outside the grid zone", () => {
    expect(resolveKey(key("c", { ctrlKey: true }), { zone: "sidebar" })).toBeNull();
    expect(resolveKey(key("c", { ctrlKey: true }), { zone: "toolbar" })).toBeNull();
  });

  it("gates the global chords on shift, so Ctrl+Shift+E is not an export", () => {
    expect(resolveKey(key("e", { ctrlKey: true }), { zone: "grid" })).toBe("export");
    expect(resolveKey(key("e", { ctrlKey: true, shiftKey: true }), { zone: "grid" })).toBeNull();
  });

  it("accepts F5 and Ctrl+R as the same refresh", () => {
    expect(resolveKey(key("F5"), { zone: "grid" })).toBe("refresh");
    expect(resolveKey(key("r", { ctrlKey: true }), { zone: "grid" })).toBe("refresh");
  });

  it("cycles zones with Tab in every zone", () => {
    for (const zone of ["toolbar", "sidebar", "grid", "filter"] as const) {
      expect(resolveKey(key("Tab"), { zone })).toBe("cycleZone");
      expect(resolveKey(key("Tab", { shiftKey: true }), { zone })).toBe("cycleZone");
    }
  });

  it("tells the two arrow directions apart", () => {
    // Collapsing them would make the grid's arrows move the wrong way.
    expect(resolveKey(key("ArrowDown"), { zone: "grid" })).toBe("rowDown");
    expect(resolveKey(key("ArrowUp"), { zone: "grid" })).toBe("rowUp");
    expect(resolveKey(key("ArrowRight"), { zone: "grid" })).toBe("colRight");
    expect(resolveKey(key("ArrowLeft"), { zone: "grid" })).toBe("colLeft");
    expect(resolveKey(key("ArrowDown"), { zone: "sidebar" })).toBe("nodeDown");
    expect(resolveKey(key("ArrowUp"), { zone: "sidebar" })).toBe("nodeUp");
    expect(resolveKey(key("ArrowRight"), { zone: "toolbar" })).toBe("toolbarNext");
    expect(resolveKey(key("ArrowLeft"), { zone: "toolbar" })).toBe("toolbarPrev");
  });

  it("scopes arrow keys to the active zone", () => {
    expect(resolveKey(key("ArrowDown"), { zone: "grid" })).toBe("rowDown");
    expect(resolveKey(key("ArrowDown"), { zone: "sidebar" })).toBe("nodeDown");
    expect(resolveKey(key("ArrowDown"), { zone: "toolbar" })).toBe("toolbarNext");
    expect(resolveKey(key("ArrowDown"), { zone: "filter", filterFocused: true })).toBeNull();
  });

  it("leaves the filter's Escape to the filter row", () => {
    expect(resolveKey(key("Escape"), { zone: "filter", filterFocused: true })).toBe("dismiss");
    expect(resolveKey(key("Escape"), { zone: "grid" })).toBeNull();
  });

  it("gives the editor field Enter to save and Escape to revert", () => {
    expect(resolveKey(key("Enter"), { zone: "grid", editorFocused: true })).toBe("saveCell");
    expect(resolveKey(key("Escape"), { zone: "grid", editorFocused: true })).toBe("revertCell");
    // and nothing else reaches the grid while it has focus
    expect(resolveKey(key("ArrowDown"), { zone: "grid", editorFocused: true })).toBeNull();
    expect(resolveKey(key("Delete"), { zone: "grid", editorFocused: true })).toBeNull();
  });

  it("lets a modal dialog capture everything", () => {
    const dialog = { zone: "grid" as const, dialogOpen: true };
    for (const k of ["Delete", "Enter", "ArrowDown", "c"]) {
      expect(resolveKey(key(k), dialog)).toBeNull();
    }
    // including the Delete that opened it, which is the whole point
    expect(resolveKey(key("Delete"), dialog)).toBeNull();
  });

  it("gives Escape and the arrows to an open menu", () => {
    const menu = { zone: "grid" as const, menuOpen: true };
    expect(resolveKey(key("Escape"), menu)).toBe("dismiss");
    expect(resolveKey(key("ArrowDown"), menu)).toBe("menuDown");
    expect(resolveKey(key("ArrowUp"), menu)).toBe("menuUp");
    expect(resolveKey(key("Enter"), menu)).toBe("menuActivate");
    expect(resolveKey(key("Delete"), menu)).toBeNull();
  });

  it("maps the grid's own keys", () => {
    expect(resolveKey(key("PageDown"), { zone: "grid" })).toBe("rowPageDown");
    expect(resolveKey(key("PageUp"), { zone: "grid" })).toBe("rowPageUp");
    expect(resolveKey(key("Home"), { zone: "grid" })).toBe("rowHome");
    expect(resolveKey(key("End"), { zone: "grid" })).toBe("rowEnd");
    expect(resolveKey(key("F2"), { zone: "grid" })).toBe("beginEdit");
    expect(resolveKey(key("Delete"), { zone: "grid" })).toBe("deleteRows");
    expect(resolveKey(key("Enter"), { zone: "grid" })).toBe("rowDetail");
    expect(resolveKey(key("i", { ctrlKey: true }), { zone: "grid" })).toBe("insertRow");
  });

  it("uses Backspace for nothing here: deleting a row is the forward Delete", () => {
    expect(resolveKey(key("Backspace"), { zone: "grid" })).toBeNull();
  });

  it("maps the sidebar's remaining keys", () => {
    expect(resolveKey(key("ArrowRight"), { zone: "sidebar" })).toBe("nodeExpand");
    expect(resolveKey(key("ArrowLeft"), { zone: "sidebar" })).toBe("nodeCollapse");
    expect(resolveKey(key("Home"), { zone: "sidebar" })).toBe("nodeHome");
    expect(resolveKey(key("End"), { zone: "sidebar" })).toBe("nodeEnd");
    expect(resolveKey(key("Enter"), { zone: "sidebar" })).toBe("nodeActivate");
  });

  it("maps the toolbar's remaining keys", () => {
    expect(resolveKey(key("Enter"), { zone: "toolbar" })).toBe("activateToolbar");
    expect(resolveKey(key("ArrowDown"), { zone: "toolbar" })).toBe("toolbarNext");
  });

  it("ignores a mac-style cmd chord, which belongs to the desktop", () => {
    expect(resolveKey(key("c", { metaKey: true }), { zone: "grid" })).toBeNull();
  });

  it("has no dead bindings in the toolbar order", () => {
    // Every toolbar button has to be reachable by name, or Enter would have
    // nothing to activate.
    expect(new Set(toolbarButtons).size).toBe(toolbarButtons.length);
    expect(toolbarButtons).toEqual([
      "open",
      "export",
      "refresh",
      "detail",
      "insert",
      "save",
      "revert",
      "delete",
    ]);
  });
});

describe("shouldPreventDefault", () => {
  it("claims the chords the webview would answer itself", () => {
    expect(shouldPreventDefault(key("F5"))).toBe(true);
    expect(shouldPreventDefault(key("r", { ctrlKey: true }))).toBe(true);
    expect(shouldPreventDefault(key("f", { ctrlKey: true }))).toBe(true);
    expect(shouldPreventDefault(key("e", { ctrlKey: true }))).toBe(true);
    expect(shouldPreventDefault(key("p", { ctrlKey: true }))).toBe(true);
  });

  it("leaves typing alone", () => {
    expect(shouldPreventDefault(key("a"))).toBe(false);
    expect(shouldPreventDefault(key("c", { ctrlKey: true }))).toBe(false);
  });
});
