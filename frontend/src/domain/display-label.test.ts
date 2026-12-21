import { describe, expect, it } from 'vitest';
import { displayLabel, singleLineDisplayLabel } from './display-label';

describe('display labels', () => {
  it('normalizes untrusted labels without leaving bidi controls', () => {
    expect(
      displayLabel('  Review\n\tcancellation\u001b[31m \u202Er\u2066i\u2067s\u2068ks\u2069 '),
    ).toBe('Review cancellation [31m risks');
    expect(displayLabel('ping @jarvis')).toBe('');
    expect(displayLabel('x'.repeat(77))).toBe('');
    expect(displayLabel(7)).toBe('');
  });

  it.each(['\r', '\n', '\v', '\f', '\u0085', '\u2028', '\u2029'])(
    'rejects a script label containing the line break %j before normalization',
    (lineBreak) => {
      expect(singleLineDisplayLabel(`one${lineBreak}two`)).toBe('');
    },
  );
});
