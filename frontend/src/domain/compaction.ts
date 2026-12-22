import type { CoreCompactionInfo } from '../api/generated/types';

/** Short token count for a compaction, e.g. "1.29M", "350K", "2.6K". */
export function compactionTokens(value: number): string {
  const trim = (text: string) => text.replace(/\.?0+$/, '');
  if (value >= 999_500) return `${trim((value / 1_000_000).toFixed(2))}M`;
  if (value >= 9_950) return `${Math.round(value / 1_000)}K`;
  if (value >= 1_000) return `${trim((value / 1_000).toFixed(1))}K`;
  return String(Math.round(value));
}

export function compactionTitle(info?: CoreCompactionInfo): string {
  if (info?.kind === 'condensed') return 'Older messages condensed';
  if (info?.kind === 'summary') return 'Conversation summarized';
  return 'Context compacted';
}

/** The server found the conversation too large to send, even after condensing it. */
export const HISTORY_TOO_LARGE = 'history_too_large';
