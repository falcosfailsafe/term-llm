import type { statePresentation } from '../domain/session-activity';

function LifecycleIcon({ name }: { name: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="1.75"
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {name === 'running' ? (
        <path d="M19.4 8a8 8 0 1 1-4-3.5" />
      ) : name === 'error' ? (
        <>
          <path d="m10.3 4.9-7 12a2 2 0 0 0 1.7 3h14a2 2 0 0 0 1.7-3l-7-12a2 2 0 0 0-3.4 0Z" />
          <path d="M12 9v4m0 3v.1" />
        </>
      ) : (
        <>
          <circle cx="12" cy="12" r="8" />
          {name === 'queued' ? (
            <path d="M12 7v5l3 2" />
          ) : name === 'waiting' ? (
            <path d="M9.5 9v6m5-6v6" />
          ) : name === 'done' ? (
            <path d="m8.5 12 2.5 2.5 4.5-5" />
          ) : name === 'stopped' ? (
            <rect x="9" y="9" width="6" height="6" rx=".8" />
          ) : (
            <path d="M10 9a2 2 0 1 1 3 1.7c-.8.4-1 1-1 1.8m0 3.5v.1" />
          )}
        </>
      )}
    </svg>
  );
}

export function ActivityStateIcon({
  state,
  decorative,
}: {
  state: Pick<ReturnType<typeof statePresentation>, 'icon' | 'tone' | 'label'>;
  decorative?: boolean;
}) {
  return (
    <span
      class="activity-state"
      data-tone={state.tone}
      data-icon={state.icon}
      aria-hidden={decorative || undefined}
      role={decorative ? undefined : 'img'}
      aria-label={decorative ? undefined : state.label}
    >
      <LifecycleIcon name={state.icon} />
    </span>
  );
}

export function activityCount(active: number, done: number): string {
  return [active && `${active} active`, done && `${done} done`].filter(Boolean).join(' · ');
}

export function ActivitySectionTitle({
  title,
  count,
  countHint,
  nested,
}: {
  title: string;
  count?: string;
  countHint?: string;
  nested?: boolean;
}) {
  const Heading = nested ? 'h4' : 'h3';
  return (
    <Heading class="activity-section-title">
      <span>{title}</span>
      {count && (
        <span class="activity-section-count" title={countHint}>
          <span class="visually-hidden">, </span>
          {count}
        </span>
      )}
    </Heading>
  );
}
