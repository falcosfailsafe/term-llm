import '../styles/features/tool-details.css';
import type { ComponentChildren } from 'preact';
import { useStore } from '../app/context';
import type { ToolCall } from '../domain/types';
import { parseAskUserQuestions } from '../domain/transcript';
import type { SubagentTarget } from '../domain/subagent-targets';
import type { MarkdownMediaResolver } from '../domain/markdown';
import { CodeModeScript } from './CodeModeScript';
import { Icon } from './Icon';
import { Markdown } from './Markdown';
import { SubagentTargetDetails } from './SubagentLinks';
import { ToolArguments } from './ToolArguments';
import { openMediaGallery } from './transcript-media';

function AskUserArguments({ tool }: { tool: ToolCall }) {
  const questions = parseAskUserQuestions(tool.arguments || '');
  if (!questions) {
    if (tool.status === 'running' && !tool.argumentsFinalized)
      return <div class="ask-user-loading">Receiving questions…</div>;
    return <ToolArguments raw={tool.arguments || ''} />;
  }
  return (
    <>
      <div class="tool-details-label">Questions</div>
      <div class="ask-user-questions">
        {questions.map((question, index) => (
          <section
            class="ask-user-question"
            aria-label={question.header || `Question ${index + 1}`}
            key={index}
          >
            <div class="ask-user-question-heading">
              <strong>{question.header || `Question ${index + 1}`}</strong>
              {question.multiSelect && <span>Choose multiple</span>}
            </div>
            <p>{question.question}</p>
            {question.options.length > 0 && (
              <ul class="ask-user-options" role="list">
                {question.options.map((option, optionIndex) => (
                  <li key={`${option.label}-${optionIndex}`}>
                    <strong>{option.label}</strong>
                    {option.description && <span>{option.description}</span>}
                  </li>
                ))}
              </ul>
            )}
          </section>
        ))}
      </div>
    </>
  );
}

function AskUserAnswer({ answer }: { answer: string }) {
  if (!answer) return null;
  return (
    <div class="ask-user-result">
      <div class="tool-details-label">Answer</div>
      <div class="ask-user-result-value">
        <Icon class="glyph-icon" name="check" />
        <span>{answer}</span>
      </div>
    </div>
  );
}

function guardianReviewReason(message: string, outcome: string): string {
  const text = message.trim().replace(/^guardian:\s*/i, '');
  if (!text) return '';
  return outcome === 'denied' || outcome === 'error'
    ? text.replace(/^(?:denied|error)\b[:;,.\s-]*/i, '').trim()
    : text;
}

export function ToolDetails({
  tool,
  codeMode,
  cellId,
  targets,
  rowSessionId,
  resolveMedia,
  failureReason,
  textResult,
  media,
  result,
}: {
  tool: ToolCall;
  codeMode: boolean;
  cellId?: string;
  targets: SubagentTarget[];
  /** The child the row's own shortcut already opens. */
  rowSessionId?: string;
  resolveMedia?: MarkdownMediaResolver;
  failureReason: string;
  textResult?: string;
  media?: ComponentChildren;
  result?: ComponentChildren;
}) {
  const store = useStore();
  return (
    <>
      <SubagentTargetDetails targets={targets} rowSessionId={rowSessionId} />
      {cellId && <div class="tool-details-label">Cell: {cellId}</div>}
      {codeMode ? (
        <CodeModeScript raw={tool.arguments || ''} />
      ) : tool.name === 'ask_user' ? (
        <AskUserArguments tool={tool} />
      ) : (
        <ToolArguments raw={tool.arguments || ''} />
      )}
      {media}
      <AskUserAnswer answer={tool.askUserAnswer || ''} />
      {tool.guardianReviews?.map((review, index) => {
        const outcome = String(review.outcome || 'notice').toLowerCase();
        const denied = outcome === 'denied' || outcome === 'error';
        const label = outcome === 'approved' ? 'approved' : denied ? 'denied' : outcome;
        const reason =
          outcome === 'approved' ? '' : guardianReviewReason(review.message || '', outcome);
        return (
          <div
            class={`guardian-review guardian-${denied ? 'denied' : outcome}`}
            key={`${outcome}-${index}`}
          >
            <strong>{label}</strong>
            {reason && <span>{reason}</span>}
          </div>
        );
      })}
      {result && (
        <>
          <div class="tool-details-label">Result</div>
          {result}
        </>
      )}
      {textResult && (
        <pre class="tool-result">
          <code>{textResult}</code>
        </pre>
      )}
      {tool.subagent?.output && (
        <Markdown
          value={String(tool.subagent.output)}
          className="subagent-result markdown-body"
          resolveMedia={resolveMedia}
          streaming={tool.status === 'running'}
          onMedia={(source, type, name) => openMediaGallery(store, source, type, name)}
        />
      )}
      {failureReason && (
        <div class="tool-failure-reason" role="alert">
          <strong>Failure</strong>
          <pre>{failureReason}</pre>
        </div>
      )}
    </>
  );
}
