export function singleLineDisplayText(value: string): string {
  return value
    .replace(/\p{Cf}/gu, '')
    .replace(/[\p{Cc}\s]+/gu, ' ')
    .trim();
}

/** Labels are untrusted plain text, never Markdown or identity. */
export function displayLabel(value: unknown): string {
  if (typeof value !== 'string') return '';
  const text = singleLineDisplayText(value);
  return !text || [...text].length > 76 || text.includes('@') ? '' : text;
}

/** Script arguments with line breaks are dropped before normalization. */
export function singleLineDisplayLabel(value: unknown): string {
  return typeof value === 'string' && !/[\r\n\v\f\u0085\u2028\u2029]/.test(value)
    ? displayLabel(value)
    : '';
}
