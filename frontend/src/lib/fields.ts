// The value the editor bar is holding, and the rules about turning typed text
// into a cell. These mirror the Go side's ParseFieldValue exactly: a nil cell is
// SQL NULL and an empty string is a real, distinct empty value.

export const NULL_TOKEN = "NULL";

export type FieldValue = {
  /** The cell to write: null is SQL NULL. */
  value: string | null;
  /** True when the column would refuse the NULL, so nothing was written. */
  notNull: boolean;
};

export function parseFieldValue(text: string, nullable: boolean): FieldValue {
  // Matched exactly, as the Go side does: surrounding spaces are part of the
  // value, so a column genuinely holding " Null " does not silently become
  // NULL. The two sides have to agree on this or an edit round-trips
  // differently depending on which half you ask.
  if (text.toLowerCase() === NULL_TOKEN.toLowerCase()) {
    return { value: null, notNull: !nullable };
  }
  return { value: text, notNull: false };
}

/**
 * isDirty compares the field against the cell it was loaded from. NULL and ""
 * are different values, so a field showing the literal NULL token is clean only
 * when the cell really is NULL.
 */
export function isDirty(field: string, cell: string | null): boolean {
  return cell === null ? field.toLowerCase() !== NULL_TOKEN.toLowerCase() : field !== cell;
}

/** fieldText is the text the field should show for a cell. */
export function fieldText(cell: string | null): string {
  return cell === null ? NULL_TOKEN : cell;
}
