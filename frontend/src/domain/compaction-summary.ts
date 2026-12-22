/** One part of a compaction summary, as markdown. */
export interface SummarySection {
  title: string;
  body: string;
}

export interface CompactionSummary {
  goal: string;
  next: string;
  sections: SummarySection[];
}

/** Summary headings worth showing, in display order, with their names in the card. */
const SECTIONS: readonly [heading: RegExp, title: string][] = [
  [/^constraints/i, 'Your preferences and constraints'],
  [/^current state/i, 'Current state'],
  [/^important context/i, 'Decisions and context'],
  [/^open questions/i, 'Open questions'],
  [/^relevant files/i, 'Files'],
  [/^tool/i, 'Commands and results'],
];

function splitSections(source: string): Map<string, string> {
  const sections = new Map<string, string>();
  let heading = '';
  let fenced = false;
  for (const line of source.split('\n')) {
    if (/^\s*(```|~~~)/.test(line)) fenced = !fenced;
    const match = fenced ? null : /^## +(.+?)\s*$/.exec(line);
    if (match) {
      heading = match[1];
      sections.set(heading, '');
    } else if (heading) sections.set(heading, `${sections.get(heading)}${line}\n`);
  }
  return sections;
}

const isEmpty = (body: string) =>
  !body.trim() || /^[-*\s]*(none|n\/a|nothing)\b[^\n]*$/i.test(body.trim());

/**
 * Reads the headings the summary prompt asks for. Returns null when the model
 * did not follow them, so the caller can show the text as it is.
 */
export function parseCompactionSummary(source: string): CompactionSummary | null {
  const sections = splitSections(source);
  const find = (heading: RegExp) =>
    [...sections].find(([name, body]) => heading.test(name) && !isEmpty(body))?.[1].trim() || '';
  const objective = find(/^objective/i);
  const labelled = /^[-*]?\s*\**current objective:?\**:?\s*(.+)$/im.exec(objective)?.[1];
  const goal = labelled || objective;
  const next = find(/^next actions/i).replace(
    /^(\s*(?:\d+[.)]|[-*])\s+)\**(?:exact next action|then):?\**:?\s*(?=\S)/gim,
    '$1',
  );
  if (!goal && !next) return null;
  return {
    goal,
    next,
    sections: SECTIONS.map(([heading, title]) => ({ title, body: find(heading) })).filter(
      (section) => section.body,
    ),
  };
}
